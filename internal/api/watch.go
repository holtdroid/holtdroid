package api

import (
	"context"
	"errors"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/internal/contract/sshgw"
)

type SessionShare struct {
	Token     string    `json:"token"`
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type WatchSessionView struct {
	Provider     string                     `json:"provider"`
	ID           string                     `json:"id"`
	SlotLabel    string                     `json:"slotLabel,omitempty"`
	Package      string                     `json:"package"`
	Label        string                     `json:"label,omitempty"`
	VersionName  string                     `json:"versionName,omitempty"`
	IconURL      string                     `json:"iconUrl,omitempty"`
	Location     string                     `json:"location,omitempty"`
	Locations    []contract.Location        `json:"locations,omitempty"`
	Clipboard    bool                       `json:"clipboard,omitempty"`
	WebView      string                     `json:"webview,omitempty"`
	State        contract.SessionState      `json:"state" enum:"provisioning,booting,installing,restoring,instrumenting,ready,stopping,failed"`
	Reason       string                     `json:"reason,omitempty"`
	Detail       string                     `json:"detail,omitempty"`
	CreatedAt    time.Time                  `json:"createdAt"`
	IdleDeadline time.Time                  `json:"idleDeadline"`
	TTLDeadline  time.Time                  `json:"ttlDeadline"`
	Capabilities *contract.SlotCapabilities `json:"capabilities,omitempty"`
}

type watchTokenPath struct {
	Token string `path:"token"`
}

type watchIPInfoInput struct {
	Token string `path:"token"`
	Body  ipInfoBody
}

type watchHeartbeatInput struct {
	Token string `path:"token"`
	Body  struct {
		Active bool `json:"active"`
	}
}

func watchPathBlocked(rel string) bool {
	return rel == "/v1/tunnels" || strings.HasPrefix(rel, "/v1/tunnels/")
}

func (s *Server) sessionWatchShare(ctx context.Context, prov, id string) (SessionShare, error) {
	p, err := s.provider(prov)
	if err != nil {
		return SessionShare{}, err
	}
	sess, err := p.Get(ctx, id)
	if err != nil {
		return SessionShare{}, err
	}
	v := s.view(ctx, prov, sess)
	ttl := max(v.TTLDeadline.Sub(s.now()), 5*time.Minute)
	tok, exp, err := s.auth.SignSessionShare(prov, id, ttl)
	if err != nil {
		return SessionShare{}, err
	}
	u := "/watch/" + tok
	if base := strings.TrimRight(s.cfg.PublicURL, "/"); base != "" {
		u = base + u
	}
	return SessionShare{Token: tok, URL: u, ExpiresAt: exp}, nil
}

func (s *Server) registerWatch(api huma.API) {
	tags := []string{"sessions"}

	huma.Register(api, huma.Operation{
		OperationID: "shareSession", Method: http.MethodPost, Path: "/api/v1/sessions/{provider}/{id}/share", Tags: tags,
		Description: "Creates a stateless read-only live view link (/watch/<token>) for the running session without requiring portal login.",
	}, func(ctx context.Context, in *sessionPath) (*out[SessionShare], error) {
		if _, _, err := s.ownedSession(ctx, in.Provider, in.ID); err != nil {
			return nil, httpError(err)
		}
		share, err := s.sessionWatchShare(ctx, in.Provider, in.ID)
		if err != nil {
			return nil, httpError(err)
		}
		return &out[SessionShare]{share}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getWatchSession", Method: http.MethodGet, Path: "/api/v1/watch/{token}", Tags: tags,
		Description: "Public read-only metadata for a shared live session.",
	}, func(ctx context.Context, in *watchTokenPath) (*out[WatchSessionView], error) {
		prov, id, err := s.auth.VerifySessionShare(in.Token)
		if err != nil {
			return nil, huma.Error404NotFound("share link is invalid or expired")
		}
		p, err := s.provider(prov)
		if err != nil {
			return nil, httpError(err)
		}
		sess, err := p.Get(ctx, id)
		if err != nil {
			return nil, httpError(err)
		}
		v := s.view(ctx, prov, sess)
		var caps *contract.SlotCapabilities
		if v.Capabilities != nil {
			cp := *v.Capabilities
			cp.ADB = cp.ADB && s.cfg.ADB.Browser && !s.cfg.ADB.OwnerOnly
			cp.Shell = false
			caps = &cp
		}
		icon := ""
		if v.IconURL != "" {
			icon = "/api/v1/watch/" + in.Token + "/icon"
		}
		var locs []contract.Location
		var clip bool
		if pc, err := p.Capabilities(ctx); err == nil {
			locs = pc.Locations
			clip = pc.Clipboard
		}
		return &out[WatchSessionView]{WatchSessionView{
			Provider:     v.Provider,
			ID:           v.ID,
			SlotLabel:    v.SlotLabel,
			Package:      v.Package,
			Label:        v.Label,
			VersionName:  v.VersionName,
			IconURL:      icon,
			Location:     v.Location,
			Locations:    locs,
			Clipboard:    clip,
			WebView:      v.WebView,
			State:        v.State,
			Reason:       v.Reason,
			Detail:       v.Detail,
			CreatedAt:    v.CreatedAt,
			IdleDeadline: v.IdleDeadline,
			TTLDeadline:  v.TTLDeadline,
			Capabilities: caps,
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "lookupWatchIPInfo", Method: http.MethodPost, Path: "/api/v1/watch/{token}/ip-info", Tags: tags,
		Description: "GeoIP lookup for a session opened through a live watch link; needs no sign-in.",
	}, func(ctx context.Context, in *watchIPInfoInput) (*out[IPInfoList], error) {
		prov, id, err := s.auth.VerifySessionShare(in.Token)
		if err != nil {
			return nil, huma.Error404NotFound("share link is invalid or expired")
		}
		p, err := s.provider(prov)
		if err != nil {
			return nil, httpError(err)
		}
		if _, err := p.Get(ctx, id); err != nil {
			return nil, httpError(err)
		}
		return &out[IPInfoList]{s.ipInfo(in.Body.Addresses)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "heartbeatWatchSession", Method: http.MethodPost, Path: "/api/v1/watch/{token}/heartbeat", Tags: tags, DefaultStatus: http.StatusNoContent,
		Description: "Marks a shared session active while a viewer interacts with it; needs no sign-in.",
	}, func(ctx context.Context, in *watchHeartbeatInput) (*struct{}, error) {
		prov, id, err := s.auth.VerifySessionShare(in.Token)
		if err != nil {
			return nil, huma.Error404NotFound("share link is invalid or expired")
		}
		if _, err := s.provider(prov); err != nil {
			return nil, httpError(err)
		}
		if in.Body.Active {
			s.activity.Mark(sessionKey{prov, id})
		}
		return nil, nil
	})
}

func (s *Server) serveWatchIcon(w http.ResponseWriter, r *http.Request) {
	prov, id, err := s.auth.VerifySessionShare(r.PathValue("token"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	p, err := s.provider(prov)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	sess, err := p.Get(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	srcName, key, rev := splitRef(sess.ArtifactRef)
	entry, ok := s.cache.Lookup(r.Context(), srcName, key, rev)
	if !ok || !entry.HasIcon {
		http.NotFound(w, r)
		return
	}
	raw, err := s.cache.Icon(r.Context(), entry.Key)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(raw)
}

func (s *Server) serveWatchAgent(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	prov, id, err := s.auth.VerifySessionShare(token)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	p, err := s.provider(prov)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	prefix := "/api/v1/watch/" + token + "/agent"
	rel := path.Clean(strings.TrimPrefix(r.URL.Path, prefix))
	if watchPathBlocked(rel) {
		http.Error(w, "not available in watch view", http.StatusForbidden)
		return
	}
	adb := rel == sshgw.AgentADBPath
	if adb && (!s.cfg.ADB.Browser || s.cfg.ADB.OwnerOnly) {
		http.Error(w, "browser ADB is restricted on watch links", http.StatusForbidden)
		return
	}
	key := sessionKey{prov, id}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		s.activity.Mark(key)
	}
	target, err := s.agents.get(r.Context(), key, p)
	switch {
	case errors.Is(err, contract.ErrNotFound):
		http.NotFound(w, r)
		return
	case errors.Is(err, errNoAgent):
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	case err != nil:
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	ev := s.proxyAudit(r, rel)
	if ev != nil {
		ev.Provider, ev.Session = prov, id
	}
	s.reverseProxyAgent(w, r, prov, id, target, prefix, adb, "watch:"+id, ev, nil)
}
