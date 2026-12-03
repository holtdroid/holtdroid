package contract

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/sse"
)

// MITMAgent is the agent's traffic proxy (decision #199).
type MITMAgent interface {
	MITM(ctx context.Context) MITMState
	SetMITM(ctx context.Context, in SetMITM) (MITMState, error)
	MITMCA(ctx context.Context) ([]byte, error)
	MITMFlows(ctx context.Context, q MITMQuery) (MITMFlows, error)
	MITMFlow(ctx context.Context, id string) (DevToolsRequest, error)
	WatchMITM(ctx context.Context, send func(DevToolsEntry) error) error
	MITMHAR(ctx context.Context) ([]byte, error)
}

// MITMTarget is the DevTools target of the traffic proxy's lines, live and
// in recordings.
const MITMTarget = "mitm"

type MITMState struct {
	Available    bool   `json:"available" doc:"the device's TCP 80 and 443 go through the agent's proxy; false without a VPN sidecar or with vpn.mitm off"`
	InspectHTTPS bool   `json:"inspectHttps" doc:"HTTPS is decrypted; otherwise only plain HTTP is read and HTTPS is passed through as tunnels"`
	CAInstalled  bool   `json:"caInstalled" doc:"the session's CA is in Android's system store"`
	CAError      string `json:"caError,omitempty" doc:"why installing the CA failed"`
	Flows        int    `json:"flows" doc:"finished flows kept for /v1/mitm/flows and the HAR"`
}

type SetMITM struct {
	InspectHTTPS bool `json:"inspectHttps" doc:"true installs the session's CA (once) and decrypts new HTTPS connections; false passes new ones through"`
}

type MITMFlows struct {
	Flows []DevToolsRequest `json:"flows" doc:"the matching finished flows, oldest first, without bodies"`
	Last  int64             `json:"last" doc:"pass as since to continue: the seq of the last flow returned while more matches remain, otherwise the newest seq the proxy has handed out"`
	More  bool              `json:"more,omitempty" doc:"limit cut the matches after since short; ask again with since=last"`
}

// MaxMITMWait caps MITMQuery.Wait.
const MaxMITMWait = 60000

// MITMQuery selects flows from the traffic proxy's ring (decision #235).
// With Since or SinceTime the oldest matches come first, so a client pages
// forward with since=last; without them Limit keeps the newest.
type MITMQuery struct {
	Since       int64  `query:"since" minimum:"0" doc:"only flows with a larger seq"`
	SinceTime   int64  `query:"sinceTime" minimum:"0" doc:"only flows that finished at or after this wall time, milliseconds since the epoch"`
	Host        string `query:"host" doc:"the URL's host or a subdomain of it"`
	Path        string `query:"path" doc:"the URL's path starts with this"`
	Contains    string `query:"contains" doc:"the URL contains this, ignoring case"`
	Method      string `query:"method" doc:"the request method, ignoring case"`
	Status      string `query:"status" pattern:"^([1-5][0-9][0-9]|[1-5][xX][xX])?$" doc:"a status code or a class such as 4xx"`
	ContentType string `query:"contentType" doc:"the response's media type contains this, e.g. json"`
	Limit       int    `query:"limit" minimum:"0" doc:"at most this many flows; 0 for all"`
	Wait        int    `query:"wait" minimum:"0" maximum:"60000" doc:"milliseconds to wait for a first match when none has finished yet; combine with since to wait for a flow after an action"`
}

func (q MITMQuery) Windowed() bool { return q.Since > 0 || q.SinceTime > 0 }

// Matcher reports whether a flow passes every filter of q.
func (q MITMQuery) Matcher() (func(DevToolsRequest) bool, error) {
	status, class := 0, 0
	switch s := strings.ToLower(q.Status); {
	case s == "":
	case len(s) == 3 && strings.HasSuffix(s, "xx") && s[0] >= '1' && s[0] <= '5':
		class = int(s[0] - '0')
	default:
		n, err := strconv.Atoi(s)
		if err != nil || n < 100 || n > 599 {
			return nil, fmt.Errorf("%w: status %q is neither a code nor a class like 4xx", ErrInvalid, q.Status)
		}
		status = n
	}
	host := strings.ToLower(strings.TrimSuffix(q.Host, "."))
	contains := strings.ToLower(q.Contains)
	contentType := strings.ToLower(q.ContentType)
	return func(r DevToolsRequest) bool {
		if r.Seq <= q.Since || (q.SinceTime > 0 && r.WallEnd < q.SinceTime) {
			return false
		}
		if q.Method != "" && !strings.EqualFold(r.Method, q.Method) {
			return false
		}
		if status != 0 && r.Status != status || class != 0 && r.Status/100 != class {
			return false
		}
		if contentType != "" && !strings.Contains(strings.ToLower(r.MimeType), contentType) {
			return false
		}
		if contains != "" && !strings.Contains(strings.ToLower(r.URL), contains) {
			return false
		}
		if host == "" && q.Path == "" {
			return true
		}
		u, err := url.Parse(r.URL)
		if err != nil {
			return false
		}
		if h := strings.ToLower(u.Hostname()); host != "" && h != host && !strings.HasSuffix(h, "."+host) {
			return false
		}
		return strings.HasPrefix(u.EscapedPath(), q.Path) || strings.HasPrefix(u.Path, q.Path)
	}, nil
}

func (q MITMQuery) values() url.Values {
	v := url.Values{}
	set := func(k, s string) {
		if s != "" {
			v.Set(k, s)
		}
	}
	num := func(k string, n int64) {
		if n > 0 {
			v.Set(k, strconv.FormatInt(n, 10))
		}
	}
	num("since", q.Since)
	num("sinceTime", q.SinceTime)
	set("host", q.Host)
	set("path", q.Path)
	set("contains", q.Contains)
	set("method", q.Method)
	set("status", q.Status)
	set("contentType", q.ContentType)
	num("limit", int64(q.Limit))
	num("wait", int64(q.Wait))
	return v
}

type setMITMInput struct {
	Body SetMITM
}

type fileOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	CacheControl       string `header:"Cache-Control"`
	Body               []byte
}

func registerMITM(api huma.API, a MITMAgent, tags []string) {
	huma.Register(api, huma.Operation{
		OperationID: "getMITM", Method: http.MethodGet, Path: "/v1/mitm", Tags: tags,
		Description: "Whether the device's traffic goes through the agent's proxy and whether HTTPS is decrypted.",
	}, func(ctx context.Context, _ *struct{}) (*body[MITMState], error) {
		return &body[MITMState]{a.MITM(ctx)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setMITM", Method: http.MethodPut, Path: "/v1/mitm", Tags: tags,
		Description: "Turns HTTPS decryption on or off for new connections. Turning it on installs the session's CA into Android's system store first.",
	}, func(ctx context.Context, in *setMITMInput) (*body[MITMState], error) {
		s, err := a.SetMITM(ctx, in.Body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[MITMState]{s}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getMITMCA", Method: http.MethodGet, Path: "/v1/mitm/ca.pem", Tags: tags,
		Description: "The session's CA certificate, PEM.",
		Responses: map[string]*huma.Response{"200": {
			Description: "PEM certificate",
			Content:     map[string]*huma.MediaType{"application/x-pem-file": {Schema: &huma.Schema{Type: "string"}}},
		}},
	}, func(ctx context.Context, _ *struct{}) (*fileOutput, error) {
		pem, err := a.MITMCA(ctx)
		if err != nil {
			return nil, toHuma(err)
		}
		return &fileOutput{ContentType: "application/x-pem-file", ContentDisposition: `attachment; filename="holtdroid-session-ca.pem"`, CacheControl: "no-store", Body: pem}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getMITMFlows", Method: http.MethodGet, Path: "/v1/mitm/flows", Tags: tags,
		Description: "Finished flows from the proxy's ring, without bodies, filtered by the query. Each flow has a seq in the order flows finished; poll or page with since=last. wait long-polls for the first match.",
	}, func(ctx context.Context, in *MITMQuery) (*body[MITMFlows], error) {
		f, err := a.MITMFlows(ctx, *in)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[MITMFlows]{f}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getMITMFlow", Method: http.MethodGet, Path: "/v1/mitm/flows/{id}", Tags: tags,
		Description: "One finished flow with its bodies, cut at the agent's per-flow caps (256 KiB response, 64 KiB request by default); none for images, media, fonts and other binary content.",
	}, func(ctx context.Context, in *idInput) (*body[DevToolsRequest], error) {
		f, err := a.MITMFlow(ctx, in.ID)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[DevToolsRequest]{f}, nil
	})

	sse.Register(api, huma.Operation{
		OperationID: "watchMITM", Method: http.MethodGet, Path: "/v1/mitm/live", Tags: tags,
		Description: "The proxy's lines live, like /v1/devtools/live for the target mitm: the kept lines, the sockets open now, then each finished flow (without bodies), socket change and frame.",
	}, map[string]any{"line": DevToolsEntry{}},
		func(ctx context.Context, _ *struct{}, send sse.Sender) {
			_ = a.WatchMITM(ctx, func(e DevToolsEntry) error { return send.Data(e) })
		})

	huma.Register(api, huma.Operation{
		OperationID: "getMITMHAR", Method: http.MethodGet, Path: "/v1/mitm/har", Tags: tags,
		Description: "The kept flows as HAR 1.2, with their bodies.",
		Responses: map[string]*huma.Response{"200": {
			Description: "HAR",
			Content:     map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{Type: "object"}}},
		}},
	}, func(ctx context.Context, _ *struct{}) (*fileOutput, error) {
		har, err := a.MITMHAR(ctx)
		if err != nil {
			return nil, toHuma(err)
		}
		return &fileOutput{ContentType: "application/json", ContentDisposition: `attachment; filename="holtdroid-traffic.har"`, CacheControl: "no-store", Body: har}, nil
	})
}
