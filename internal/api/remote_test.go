package api

import (
	"context"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/internal/contract/sshgw"
	"github.com/holtdroid/holtdroid/internal/remote"
	"github.com/holtdroid/holtdroid/provider/fake"
)

type recordingProvider struct {
	*fake.Provider
	mu      sync.Mutex
	creates []contract.CreateSession
}

func (r *recordingProvider) Create(ctx context.Context, req contract.CreateSession) (contract.Session, error) {
	r.mu.Lock()
	r.creates = append(r.creates, req)
	r.mu.Unlock()
	return r.Provider.Create(ctx, req)
}

func TestRemoteProvider(t *testing.T) {
	relay := remote.NewRelay(slog.New(slog.DiscardHandler))
	mux := http.NewServeMux()
	var tokenSeen sync.Map
	srv := httptest.NewUnstartedServer(nil)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	rec := &recordingProvider{Provider: fake.New(fake.Config{Slots: 1, StepDelay: time.Hour, PublicURL: srv.URL, TunnelURL: srv.URL + "/t"})}
	contract.RegisterProvider(contract.NewAPI(mux, "remote"), rec)
	mux.Handle("/agents/", rec.AgentHandler())
	mux.Handle("/t/", http.StripPrefix("/t", rec.TunnelHandler()))
	mux.HandleFunc("GET "+remote.RelayPath, relay.Accept)
	srv.Config.Handler = remote.RequireToken("provider-token", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenSeen.Store(r.URL.Path, r.Header.Get("Cookie"))
		mux.ServeHTTP(w, r)
	}))
	agents := httptest.NewServer(relay.Handler())
	t.Cleanup(agents.Close)

	t.Setenv("HD_REMOTE_TOKEN", "provider-token")
	t.Setenv("HD_REMOTE_CA", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})))
	h := newHarnessWith(t, 1, func(c *Config) {
		c.Providers = []Endpoint{{Name: "remote", URL: srv.URL, Token: "env:HD_REMOTE_TOKEN", CA: "env:HD_REMOTE_CA", InternalURL: agents.URL + "/", Relay: true}}
	})

	resp := h.do(http.MethodPost, "/api/v1/sessions", "otter", "", map[string]string{
		"source": "local", "artifactId": encodeID("hello.apk"), "provider": "remote",
	})
	if resp.Code != http.StatusCreated {
		t.Fatalf("launch: %d %s", resp.Code, resp.Body.String())
	}
	v := decode[SessionView](t, resp)
	rec.mu.Lock()
	artifact := rec.creates[0].ArtifactURL
	rec.mu.Unlock()
	if !strings.HasPrefix(artifact, agents.URL+"/internal/artifacts/") {
		t.Fatalf("artifactUrl = %q, want it under the relay %s", artifact, agents.URL)
	}

	r := httptest.NewRequest(http.MethodGet, "/s/remote/"+v.ID+"/v1/health", nil)
	r.Header.Set("Remote-User", "otter")
	r.Header.Set("Cookie", "holtdroid_session=secret")
	w := httptest.NewRecorder()
	h.handler.ServeHTTP(w, r)
	if w.Code == http.StatusUnauthorized || w.Code == http.StatusBadGateway {
		t.Fatalf("agent through the provider = %d %s", w.Code, w.Body.String())
	}
	if c, _ := tokenSeen.Load("/agents/" + v.ID + "/v1/health"); c != "" {
		t.Fatalf("the provider got the browser's cookie %q", c)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h.srv.runRelays(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := http.Get(artifact)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			if len(body) == 0 {
				t.Fatal("empty APK through the relay")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("APK through the relay: %d %s", resp.StatusCode, body)
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, path := range []string{"/healthz", "/internal/ssh/sessions", tunnelProxyPath + "remote/" + v.ID + "/tunnel/adb"} {
		resp, err := http.Get(agents.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s through the relay = %d, want 404", path, resp.StatusCode)
		}
	}

	sessions, err := sshgw.NewSSHSessionsClient(h.cfg.InternalURL, nil).SSHUserSessions(ctx, h.srv.sshHandle("otter"))
	if err != nil || len(sessions) != 1 {
		t.Fatalf("ssh sessions %+v, %v", sessions, err)
	}
	if want := h.cfg.InternalURL + tunnelProxyPath + "remote/" + v.ID; sessions[0].TunnelURL != want {
		t.Fatalf("tunnelUrl = %q, want %q", sessions[0].TunnelURL, want)
	}
	ys, err := sshgw.NewTunnelClient(sessions[0].TunnelURL, nil).Reverse(ctx, 3000, "otter")
	if err != nil {
		t.Fatalf("reverse tunnel through the api: %v", err)
	}
	defer ys.Close()
	if _, ok := tokenSeen.Load("/t/agents/" + v.ID + "/tunnel/reverse/3000"); !ok {
		t.Fatal("the tunnel didn't go through the provider's token check")
	}
	go func() {
		stream, err := ys.Accept()
		if err != nil {
			return
		}
		_, _ = io.Copy(stream, stream)
		stream.Close()
	}()
	conn, err := rec.DialDevice(ctx, v.ID, 3000)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo through the tunnel = %q, %v", buf, err)
	}
}

func TestRebase(t *testing.T) {
	s := &Server{cfg: Config{InternalURL: "http://holtdroid-api:8081/"}, internalURLs: map[string]string{"box": "http://relay:8081"}}
	for _, tc := range []struct{ provider, in, want string }{
		{"box", "http://holtdroid-api:8081/internal/artifacts/k", "http://relay:8081/internal/artifacts/k"},
		{"emulator", "http://holtdroid-api:8081/internal/artifacts/k", "http://holtdroid-api:8081/internal/artifacts/k"},
		{"box", "https://elsewhere/internal/x", "https://elsewhere/internal/x"},
		{"box", "http://holtdroid-api:80810/internal/x", "http://holtdroid-api:80810/internal/x"},
		{"box", "", ""},
	} {
		if got := s.rebase(tc.provider, tc.in); got != tc.want {
			t.Errorf("rebase(%s, %s) = %s, want %s", tc.provider, tc.in, got, tc.want)
		}
	}
	req := s.rebaseCreate("box", contract.CreateSession{
		Scripts:   "http://holtdroid-api:8081/internal/scripts/1",
		AppData:   &contract.AppDataRestore{URL: "http://holtdroid-api:8081/internal/app-data/a"},
		WebView:   &contract.WebViewInstall{URL: "http://holtdroid-api:8081/internal/webview/w"},
		Recording: &contract.RecordingTarget{URL: "http://holtdroid-api:8081/internal/recordings/u/r/s"},
	})
	for _, u := range []string{req.Scripts, req.AppData.URL, req.WebView.URL, req.Recording.URL} {
		if !strings.HasPrefix(u, "http://relay:8081/internal/") {
			t.Errorf("not rebased: %s", u)
		}
	}
}

func TestValidateRemoteProviders(t *testing.T) {
	for _, tc := range []struct {
		e  Endpoint
		ok bool
	}{
		{Endpoint{Name: "a", URL: "https://a"}, true},
		{Endpoint{Name: "a", URL: "https://a", Token: "env:T", InternalURL: "http://relay:8081", Relay: true}, true},
		{Endpoint{Name: "a", URL: "https://a", InternalURL: "http://relay:8081", Relay: true}, false},
		{Endpoint{Name: "a", URL: "https://a", Token: "env:T", Relay: true}, false},
		{Endpoint{Name: "a", URL: "https://a", InternalURL: "relay:8081"}, false},
	} {
		c := DefaultConfig()
		c.Providers = []Endpoint{tc.e}
		if err := c.Validate(); (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc.e, err)
		}
	}
}
