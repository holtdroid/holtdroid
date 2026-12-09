package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/agentproxy"
	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/internal/remote"
	"github.com/holtdroid/holtdroid/secrets"
	"github.com/holtdroid/holtdroid/telemetry"
)

type relayTarget struct {
	name, url string
	hc        *http.Client
}

func (s *Server) connectProviders(ctx context.Context) error {
	routes := map[string]http.RoundTripper{}
	s.internalURLs = map[string]string{}
	s.tunnelProxied = map[string]bool{}
	for _, e := range s.cfg.Providers {
		if _, ok := s.providers[e.Name]; ok {
			continue
		}
		var rt http.RoundTripper
		if !e.Token.IsZero() || !e.CA.IsZero() {
			token, ca, err := s.resolvePair(ctx, e.Token, e.CA)
			if err != nil {
				return fmt.Errorf("provider %q: %w", e.Name, err)
			}
			inner, err := remote.Transport(token, ca)
			if err != nil {
				return fmt.Errorf("provider %q: %w", e.Name, err)
			}
			origin, err := remote.Origin(e.URL)
			if err != nil {
				return fmt.Errorf("provider %q: %w", e.Name, err)
			}
			rt = telemetry.Transport(inner)
			routes[origin] = rt
			s.tunnelProxied[e.Name] = true
		}
		var hc *http.Client
		if rt != nil {
			hc = &http.Client{Timeout: 30 * time.Second, Transport: rt}
		}
		WithProvider(e.Name, contract.NewProviderClient(e.URL, hc))(s)
		if e.InternalURL != "" {
			s.internalURLs[e.Name] = strings.TrimRight(e.InternalURL, "/")
		}
		if e.Relay {
			s.relays = append(s.relays, relayTarget{name: e.Name, url: e.URL, hc: &http.Client{Transport: rt}})
		}
	}
	s.agentTransport = remote.ByHost(s.agentTransport, routes)
	return nil
}

func (s *Server) resolvePair(ctx context.Context, refs ...secrets.Ref) (string, string, error) {
	var out [2]string
	for i, ref := range refs {
		if ref.IsZero() {
			continue
		}
		v, err := s.secrets.Resolve(ctx, ref)
		if err != nil {
			return "", "", err
		}
		out[i] = v
	}
	return out[0], out[1], nil
}

// rebase points an api-internal URL at the way a provider's agents reach
// the api; URLs of providers without internalURL stay as they are.
func (s *Server) rebase(provider, u string) string {
	base, ok := s.internalURLs[provider]
	own := strings.TrimRight(s.cfg.InternalURL, "/")
	if !ok || u == "" || !strings.HasPrefix(u, own+"/") {
		return u
	}
	return base + strings.TrimPrefix(u, own)
}

func (s *Server) rebaseCreate(provider string, req contract.CreateSession) contract.CreateSession {
	req.ArtifactURL = s.rebase(provider, req.ArtifactURL)
	req.Scripts = s.rebase(provider, req.Scripts)
	if req.AppData != nil {
		a := *req.AppData
		a.URL = s.rebase(provider, a.URL)
		req.AppData = &a
	}
	if req.WebView != nil {
		w := *req.WebView
		w.URL = s.rebase(provider, w.URL)
		req.WebView = &w
	}
	if req.Recording != nil {
		r := *req.Recording
		r.URL = s.rebase(provider, r.URL)
		req.Recording = &r
	}
	return req
}

func (s *Server) runRelays(ctx context.Context) {
	if len(s.relays) == 0 {
		return
	}
	h := s.AgentInternalHandler()
	for _, r := range s.relays {
		go remote.KeepRelay(ctx, s.log.With("provider", r.name), r.url, r.hc, h)
	}
}

const tunnelProxyPath = "/internal/tunnels/"

// tunnelURL is where the ssh-gateway opens a session's tunnels. A provider
// that wants a token or its own CA is reached through the api, which holds
// them.
func (s *Server) tunnelURL(provider string, sess contract.Session) string {
	if sess.TunnelURL == "" || !s.tunnelProxied[provider] {
		return sess.TunnelURL
	}
	return strings.TrimRight(s.cfg.InternalURL, "/") + tunnelProxyPath + url.PathEscape(provider) + "/" + url.PathEscape(sess.ID)
}

func (s *Server) serveTunnelProxy(w http.ResponseWriter, r *http.Request) {
	name, id := r.PathValue("provider"), r.PathValue("id")
	p, ok := s.providers[name]
	if !ok || !s.tunnelProxied[name] {
		http.NotFound(w, r)
		return
	}
	sess, err := p.Get(r.Context(), id)
	if err != nil || sess.TunnelURL == "" {
		http.NotFound(w, r)
		return
	}
	target, err := url.Parse(sess.TunnelURL)
	if err != nil {
		http.Error(w, "device tunnel unavailable", http.StatusBadGateway)
		return
	}
	prefix := tunnelProxyPath + name + "/" + id
	(&httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path = agentproxy.Join(target.Path, strings.TrimPrefix(pr.In.URL.Path, prefix))
			pr.Out.URL.RawPath = ""
			pr.Out.Header.Del("Authorization")
			pr.Out.Header.Del("Cookie")
		},
		Transport:     s.agentTransport,
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			s.log.Debug("tunnel proxy", "provider", name, "id", id, "err", err)
			http.Error(w, "device tunnel unavailable", http.StatusBadGateway)
		},
	}).ServeHTTP(w, r)
}
