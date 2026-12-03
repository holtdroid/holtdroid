// Package agentproxy is the reverse proxy from a portal to a session's
// device agent: HTTP, server-sent events and WebSockets under a path prefix,
// with header hygiene and an allowlist hook.
package agentproxy

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
)

// Proxy forwards requests under Prefix to the agent at Target, with the
// prefix stripped and sent along as X-Forwarded-Prefix.
type Proxy struct {
	Target *url.URL
	Prefix string
	// Transport reaches the agent; nil uses http.DefaultTransport.
	Transport http.RoundTripper
	// Strip names request headers that never reach the agent from the
	// client, such as headers the agent trusts from its portal only.
	Strip []string
	// Allow decides on a request by its path below Prefix; a non-nil error
	// answers 403 with its message. Nil allows everything.
	Allow func(r *http.Request, rel string) error
	// Rewrite changes the outgoing request after the path and headers are set.
	Rewrite        func(out *http.Request)
	ModifyResponse func(*http.Response) error
	// ErrorHandler answers when the agent can't be reached; nil answers 502.
	ErrorHandler func(http.ResponseWriter, *http.Request, error)
}

// Rel is the cleaned path of urlPath below prefix, always starting with /.
func Rel(urlPath, prefix string) string {
	return path.Clean("/" + strings.TrimPrefix(urlPath, prefix))
}

// Join joins two URL paths with exactly one slash between them.
func Join(a, b string) string {
	return strings.TrimRight(a, "/") + "/" + strings.TrimLeft(b, "/")
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if p.Allow != nil {
		if err := p.Allow(r, Rel(r.URL.Path, p.Prefix)); err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
	}
	errorHandler := p.ErrorHandler
	if errorHandler == nil {
		errorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "device agent unavailable", http.StatusBadGateway)
		}
	}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(p.Target)
			pr.Out.URL.Path = Join(p.Target.Path, strings.TrimPrefix(pr.In.URL.Path, p.Prefix))
			pr.Out.URL.RawPath = ""
			pr.Out.Header.Set("X-Forwarded-Prefix", p.Prefix)
			for _, h := range p.Strip {
				pr.Out.Header.Del(h)
			}
			if p.Rewrite != nil {
				p.Rewrite(pr.Out)
			}
			pr.SetXForwarded()
		},
		FlushInterval:  -1,
		Transport:      p.Transport,
		ModifyResponse: p.ModifyResponse,
		ErrorHandler:   errorHandler,
	}
	rp.ServeHTTP(w, r)
}
