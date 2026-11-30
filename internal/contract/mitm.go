package contract

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/sse"
)

// MITMAgent is the agent's traffic proxy (decision #199).
type MITMAgent interface {
	MITM(ctx context.Context) MITMState
	SetMITM(ctx context.Context, in SetMITM) (MITMState, error)
	MITMCA(ctx context.Context) ([]byte, error)
	MITMFlows(ctx context.Context) (MITMFlows, error)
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
	Flows []DevToolsRequest `json:"flows" doc:"the newest finished flows, oldest first, without bodies"`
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
		Description: "The newest finished flows (the last 2000), without bodies.",
	}, func(ctx context.Context, _ *struct{}) (*body[MITMFlows], error) {
		f, err := a.MITMFlows(ctx)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[MITMFlows]{f}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getMITMFlow", Method: http.MethodGet, Path: "/v1/mitm/flows/{id}", Tags: tags,
		Description: "One finished flow with its bodies, each cut at 1 MiB; none for images, media and fonts.",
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
