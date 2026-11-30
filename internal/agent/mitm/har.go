package mitm

import (
	"encoding/json"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/internal/contract"
)

// HAR renders flows as HAR 1.2.
func HAR(flows []contract.DevToolsRequest, version string) ([]byte, error) {
	return json.Marshal(harOf(flows, version))
}

type harLog struct {
	Log struct {
		Version string     `json:"version"`
		Creator harCreator `json:"creator"`
		Entries []harEntry `json:"entries"`
	} `json:"log"`
}

type harCreator struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type harNV struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type harEntry struct {
	Started  string      `json:"startedDateTime"`
	Time     float64     `json:"time"`
	Request  harRequest  `json:"request"`
	Response harResponse `json:"response"`
	Cache    struct{}    `json:"cache"`
	Timings  harTimings  `json:"timings"`
	ServerIP string      `json:"serverIPAddress,omitempty"`
	Comment  string      `json:"comment,omitempty"`
}

type harRequest struct {
	Method      string       `json:"method"`
	URL         string       `json:"url"`
	HTTPVersion string       `json:"httpVersion"`
	Cookies     []harNV      `json:"cookies"`
	Headers     []harNV      `json:"headers"`
	QueryString []harNV      `json:"queryString"`
	PostData    *harPostData `json:"postData,omitempty"`
	HeadersSize int          `json:"headersSize"`
	BodySize    int          `json:"bodySize"`
}

type harPostData struct {
	MimeType string `json:"mimeType"`
	Text     string `json:"text"`
}

type harResponse struct {
	Status      int        `json:"status"`
	StatusText  string     `json:"statusText"`
	HTTPVersion string     `json:"httpVersion"`
	Cookies     []harNV    `json:"cookies"`
	Headers     []harNV    `json:"headers"`
	Content     harContent `json:"content"`
	RedirectURL string     `json:"redirectURL"`
	HeadersSize int        `json:"headersSize"`
	BodySize    int64      `json:"bodySize"`
}

type harContent struct {
	Size     int64  `json:"size"`
	MimeType string `json:"mimeType"`
	Text     string `json:"text,omitempty"`
	Encoding string `json:"encoding,omitempty"`
}

type harTimings struct {
	Blocked float64 `json:"blocked"`
	DNS     float64 `json:"dns"`
	Connect float64 `json:"connect"`
	SSL     float64 `json:"ssl"`
	Send    float64 `json:"send"`
	Wait    float64 `json:"wait"`
	Receive float64 `json:"receive"`
}

func harNVs(m map[string]string) []harNV {
	out := make([]harNV, 0, len(m))
	for k, v := range m {
		for line := range strings.SplitSeq(v, "\n") {
			out = append(out, harNV{Name: k, Value: line})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func harOf(flows []contract.DevToolsRequest, version string) harLog {
	var h harLog
	h.Log.Version = "1.2"
	h.Log.Creator = harCreator{Name: "Holtdroid", Version: version}
	h.Log.Entries = make([]harEntry, 0, len(flows))
	for _, f := range flows {
		proto := map[string]string{"h2": "HTTP/2.0", "http/1.0": "HTTP/1.0"}[f.Protocol]
		if proto == "" {
			proto = "HTTP/1.1"
		}
		e := harEntry{
			Started: time.UnixMilli(f.Wall).UTC().Format(time.RFC3339Nano),
			Time:    float64(max(0, f.End-f.Start)),
			Request: harRequest{
				Method: f.Method, URL: f.URL, HTTPVersion: proto, Cookies: []harNV{}, Headers: harNVs(f.RequestHeaders),
				QueryString: []harNV{}, HeadersSize: -1, BodySize: len(f.PostData),
			},
			Response: harResponse{
				Status: f.Status, StatusText: f.StatusText, HTTPVersion: proto, Cookies: []harNV{}, Headers: harNVs(f.ResponseHeaders),
				Content:     harContent{Size: f.Size, MimeType: f.MimeType, Text: f.Body},
				RedirectURL: f.Redirect, HeadersSize: -1, BodySize: f.Size,
			},
			Timings:  harTimings{Blocked: -1, DNS: -1, Connect: -1, SSL: -1, Send: 0, Wait: max(0, float64(f.Response-f.Start)), Receive: max(0, float64(f.End-f.Response))},
			ServerIP: strings.Trim(hostOf(f.RemoteAddress), "[]"),
			Comment:  f.Error,
		}
		if f.BodyBase64 {
			e.Response.Content.Encoding = "base64"
		}
		if f.Tunnel {
			e.Comment = "HTTPS passed through without decrypting"
		}
		if u, err := url.Parse(f.URL); err == nil {
			for k, vs := range u.Query() {
				for _, v := range vs {
					e.Request.QueryString = append(e.Request.QueryString, harNV{Name: k, Value: v})
				}
			}
		}
		if f.PostData != "" {
			e.Request.PostData = &harPostData{MimeType: f.RequestHeaders["Content-Type"], Text: f.PostData}
		}
		h.Log.Entries = append(h.Log.Entries, e)
	}
	return h
}

func hostOf(hostport string) string {
	if ap, err := netip.ParseAddrPort(hostport); err == nil {
		return ap.Addr().String()
	}
	return hostport
}
