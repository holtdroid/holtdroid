package agentproxy_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/holtdroid/holtdroid/agentproxy"
)

func TestJoinAndRel(t *testing.T) {
	for _, tc := range []struct{ a, b, join string }{
		{"", "/v1/state", "/v1/state"},
		{"/agents/x/", "/v1/state", "/agents/x/v1/state"},
		{"/agents/x", "v1/state", "/agents/x/v1/state"},
	} {
		if got := agentproxy.Join(tc.a, tc.b); got != tc.join {
			t.Errorf("Join(%q, %q) = %q, want %q", tc.a, tc.b, got, tc.join)
		}
	}
	for _, tc := range []struct{ path, prefix, rel string }{
		{"/s/p/1/v1/install", "/s/p/1", "/v1/install"},
		{"/s/p/1/v1/../v1/install", "/s/p/1", "/v1/install"},
		{"/s/p/1", "/s/p/1", "/"},
	} {
		if got := agentproxy.Rel(tc.path, tc.prefix); got != tc.rel {
			t.Errorf("Rel(%q, %q) = %q, want %q", tc.path, tc.prefix, got, tc.rel)
		}
	}
}

func TestProxy(t *testing.T) {
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/agents/x/ws" {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			typ, msg, err := c.Read(r.Context())
			if err == nil {
				_ = c.Write(r.Context(), typ, append([]byte("echo "), msg...))
			}
			return
		}
		_, _ = io.WriteString(w, r.URL.Path+" "+r.Header.Get("X-Forwarded-Prefix")+" "+r.Header.Get("X-Trusted")+" "+r.Header.Get("X-Added"))
	}))
	t.Cleanup(agent.Close)
	target, _ := url.Parse(agent.URL + "/agents/x")
	p := &agentproxy.Proxy{
		Target: target,
		Prefix: "/s/p/1",
		Strip:  []string{"X-Trusted"},
		Allow: func(_ *http.Request, rel string) error {
			if rel == "/v1/install" {
				return errors.New("installs go elsewhere")
			}
			return nil
		},
		Rewrite: func(out *http.Request) { out.Header.Set("X-Added", "yes") },
	}
	portal := httptest.NewServer(p)
	t.Cleanup(portal.Close)

	for _, tc := range []struct {
		name, path string
		status     int
		body       string
	}{
		{"forwarded", "/s/p/1/v1/state", http.StatusOK, "/agents/x/v1/state /s/p/1  yes"},
		{"denied", "/s/p/1/v1/install", http.StatusForbidden, "installs go elsewhere\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodGet, portal.URL+tc.path, nil)
			req.Header.Set("X-Trusted", "forged")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != tc.status || string(body) != tc.body {
				t.Fatalf("%d %q, want %d %q", resp.StatusCode, body, tc.status, tc.body)
			}
		})
	}

	t.Run("websocket", func(t *testing.T) {
		c, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(portal.URL, "http")+"/s/p/1/ws", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.CloseNow() }()
		if err := c.Write(t.Context(), websocket.MessageText, []byte("hi")); err != nil {
			t.Fatal(err)
		}
		if _, msg, err := c.Read(t.Context()); err != nil || string(msg) != "echo hi" {
			t.Fatalf("%q, %v", msg, err)
		}
	})

	t.Run("agent down", func(t *testing.T) {
		down, _ := url.Parse("http://127.0.0.1:1")
		srv := httptest.NewServer(&agentproxy.Proxy{Target: down, Prefix: "/s/p/1"})
		t.Cleanup(srv.Close)
		resp, err := http.Get(srv.URL + "/s/p/1/v1/state")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadGateway {
			t.Fatalf("status %d", resp.StatusCode)
		}
	})
}
