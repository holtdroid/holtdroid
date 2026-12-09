package docker

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/holtdroid/holtdroid/agentproxy"
	"github.com/holtdroid/holtdroid/contract"
)

type directAddr struct{ agent, tunnel string }

// agentAddr is where the provider itself reaches a session's agent.
func (p *Provider) agentAddr(s contract.Session) string {
	if p.cfg.PublicURL == "" {
		return s.AgentURL
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.direct[s.ID].agent
}

// AgentHandler serves every session's agent under /agents/{id}/ and its
// tunnel endpoints under /tunnels/{id}/ for an api that can't reach
// container addresses (Config.PublicURL). The api's X-Forwarded-Prefix
// passes through; Authorization and cookies don't.
func (p *Provider) AgentHandler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/agents/{id}/", p.proxyDirect("/agents/", func(d directAddr) string { return d.agent }))
	mux.Handle("/tunnels/{id}/", p.proxyDirect("/tunnels/", func(d directAddr) string { return d.tunnel }))
	return mux
}

func (p *Provider) proxyDirect(root string, pick func(directAddr) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		p.mu.Lock()
		addr := pick(p.direct[id])
		p.mu.Unlock()
		if addr == "" {
			if _, err := p.Get(r.Context(), id); err != nil {
				http.NotFound(w, r)
				return
			}
			p.mu.Lock()
			addr = pick(p.direct[id])
			p.mu.Unlock()
		}
		target, err := url.Parse(addr)
		if addr == "" || err != nil {
			http.Error(w, "device agent unavailable", http.StatusBadGateway)
			return
		}
		prefix := root + id
		(&httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(target)
				pr.Out.URL.Path = agentproxy.Join(target.Path, strings.TrimPrefix(pr.In.URL.Path, prefix))
				pr.Out.URL.RawPath = ""
				pr.Out.Header.Del("Authorization")
				pr.Out.Header.Del("Cookie")
			},
			Transport:     p.agents.Transport,
			FlushInterval: -1,
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
				http.Error(w, "device agent unavailable", http.StatusBadGateway)
			},
		}).ServeHTTP(w, r)
	})
}
