package docker_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/provider/docker"
	"github.com/holtdroid/holtdroid/session"
)

func TestPublicURLProxiesAgents(t *testing.T) {
	fd := newFakeDocker()
	var seen *http.Request
	agentHC := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		if r.URL.Path == "/v1/state" {
			_, _ = io.WriteString(rec, `{"state":"ready"}`)
			return rec.Result(), nil
		}
		seen = r
		_, _ = io.WriteString(rec, "agent "+r.URL.Host+r.URL.Path)
		return rec.Result(), nil
	})}
	p := newTestProvider(t, fd, func(c *docker.Config) {
		c.PublicURL = "https://box.example:8443/"
	}, docker.WithHTTPClient(agentHC))

	s, err := p.Create(t.Context(), contract.CreateSession{
		ArtifactURL: "http://api:8081/internal/artifacts/abc", ArtifactRef: "local/app.apk@1", Package: "com.example.app", Owner: "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.AgentURL != "https://box.example:8443/agents/"+s.ID || s.TunnelURL != "https://box.example:8443/tunnels/"+s.ID {
		t.Fatalf("session urls = %q %q", s.AgentURL, s.TunnelURL)
	}
	if got, err := p.Get(t.Context(), s.ID); err != nil || got.State != contract.StateReady {
		t.Fatalf("get = %+v, %v (the provider must still reach the agent directly)", got, err)
	}

	req := httptest.NewRequest(http.MethodGet, "/agents/"+s.ID+"/display/", nil)
	req.Header.Set("Authorization", "Bearer provider-token")
	req.Header.Set("Cookie", "holtdroid_session=x")
	req.Header.Set("X-Forwarded-Prefix", "/s/box/"+s.ID)
	rec := httptest.NewRecorder()
	p.AgentHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "agent 172.30.0.") || !strings.HasSuffix(rec.Body.String(), "/display/") {
		t.Fatalf("proxy = %d %q", rec.Code, rec.Body.String())
	}
	if seen.Header.Get("Authorization") != "" || seen.Header.Get("Cookie") != "" || seen.Header.Get("X-Forwarded-Prefix") != "/s/box/"+s.ID {
		t.Fatalf("agent got headers %v", seen.Header)
	}

	req = httptest.NewRequest(http.MethodGet, "/tunnels/"+s.ID+"/tunnel/adb", nil)
	req.Header.Set("Authorization", "Bearer provider-token")
	req.Header.Set("X-Holtdroid-User", "user-otter")
	rec = httptest.NewRecorder()
	p.AgentHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "agent 172.30.0.") || !strings.HasSuffix(rec.Body.String(), ":"+strconv.Itoa(session.DefaultTunnelPort)+"/tunnel/adb") {
		t.Fatalf("tunnel proxy = %d %q", rec.Code, rec.Body.String())
	}
	if seen.Header.Get("Authorization") != "" || seen.Header.Get("X-Holtdroid-User") != "user-otter" {
		t.Fatalf("tunnel got headers %v", seen.Header)
	}

	for _, path := range []string{"/agents/nope/v1/state", "/tunnels/nope/tunnel/adb"} {
		rec = httptest.NewRecorder()
		p.AgentHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s = %d", path, rec.Code)
		}
	}
}
