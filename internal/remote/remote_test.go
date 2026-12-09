package remote_test

import (
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/internal/remote"
)

func TestRequireToken(t *testing.T) {
	h := remote.RequireToken("s3cret", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	for _, tc := range []struct {
		method, path, auth string
		want               int
	}{
		{http.MethodGet, "/v1/sessions", "", http.StatusUnauthorized},
		{http.MethodGet, "/v1/sessions", "Bearer wrong", http.StatusUnauthorized},
		{http.MethodGet, "/v1/sessions", "s3cret", http.StatusUnauthorized},
		{http.MethodGet, "/v1/sessions", "Bearer s3cret", http.StatusTeapot},
		{http.MethodGet, "/v1/health", "", http.StatusTeapot},
		{http.MethodPost, "/v1/health", "", http.StatusUnauthorized},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		if tc.auth != "" {
			r.Header.Set("Authorization", tc.auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != tc.want {
			t.Errorf("%s %s %q = %d, want %d", tc.method, tc.path, tc.auth, rec.Code, tc.want)
		}
	}
}

func TestTransportSendsTokenNotBrowserCredentials(t *testing.T) {
	var got http.Header
	srv := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Header.Clone() }))
	defer srv.Close()
	if _, err := remote.Transport("tok", "not pem"); err == nil {
		t.Fatal("a CA without PEM must be refused")
	}
	rt, err := remote.Transport("tok", certPEM(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/agents/x/", nil)
	req.Header.Set("Cookie", "session=1")
	req.Header.Set("Authorization", "Bearer hd_user")
	resp, err := (&http.Client{Transport: rt}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got.Get("Authorization") != "Bearer tok" || got.Get("Cookie") != "" {
		t.Fatalf("provider got %v", got)
	}
	if req.Header.Get("Cookie") == "" {
		t.Fatal("the caller's request must stay untouched")
	}
	if _, err := (&http.Client{Transport: mustTransport(t, "tok", "")}).Get(srv.URL); err == nil {
		t.Fatal("a self-signed provider without its CA must be refused")
	}
}

func TestRelayCarriesAgentRequestsOverTheAPIConnection(t *testing.T) {
	relay := remote.NewRelay(slog.New(slog.DiscardHandler))
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+remote.RelayPath, relay.Accept)
	provider := httptest.NewTLSServer(remote.RequireToken("tok", mux))
	defer provider.Close()
	agents := httptest.NewServer(relay.Handler())
	defer agents.Close()

	resp, err := http.Get(agents.URL + "/internal/artifacts/k")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("without an api = %d, want 502", resp.StatusCode)
	}

	if err := remote.DialRelay(t.Context(), provider.URL, &http.Client{Transport: mustTransport(t, "", certPEM(t, provider))}, http.NotFoundHandler()); err == nil {
		t.Fatal("a relay without the token must be refused")
	}

	var apiGot *http.Request
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiGot = r
		body, _ := io.ReadAll(r.Body)
		_, _ = io.WriteString(w, r.Method+" "+r.URL.Path+" "+string(body))
	})
	hc := &http.Client{Transport: mustTransport(t, "tok", certPEM(t, provider))}
	go remote.KeepRelay(t.Context(), slog.New(slog.DiscardHandler), provider.URL, hc, api)

	deadline := time.Now().Add(5 * time.Second)
	for {
		req, _ := http.NewRequest(http.MethodPut, agents.URL+"/internal/recordings/u/r/s/seg-1.m4s", strings.NewReader("video"))
		req.Header.Set("Cookie", "x=1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			if string(body) != "PUT /internal/recordings/u/r/s/seg-1.m4s video" || apiGot.Header.Get("Cookie") != "" {
				t.Fatalf("relayed = %q, headers %v", body, apiGot.Header)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("relay never came up: %d %s", resp.StatusCode, body)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestByHost(t *testing.T) {
	hit := ""
	tag := func(name string) http.RoundTripper {
		return roundTrip(func(*http.Request) (*http.Response, error) {
			hit = name
			return httptest.NewRecorder().Result(), nil
		})
	}
	origin, err := remote.Origin("https://box.example:8443/base")
	if err != nil {
		t.Fatal(err)
	}
	rt := remote.ByHost(tag("default"), map[string]http.RoundTripper{origin: tag("box")})
	for url, want := range map[string]string{
		"https://box.example:8443/agents/1/": "box",
		"http://box.example:8443/agents/1/":  "default",
		"http://10.0.0.5:9000/":              "default",
	} {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		_, _ = rt.RoundTrip(req)
		if hit != want {
			t.Errorf("%s went to %s, want %s", url, hit, want)
		}
	}
	if _, err := remote.Origin("/relative"); err == nil {
		t.Error("a relative URL has no origin")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mustTransport(t *testing.T, token, ca string) http.RoundTripper {
	t.Helper()
	rt, err := remote.Transport(token, ca)
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

func certPEM(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	return string(pemEncode(srv.Certificate().Raw))
}

func pemEncode(der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}
