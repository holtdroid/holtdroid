package mitm

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/holtdroid/holtdroid/internal/contract"
)

func get(t *testing.T, c *http.Client, method, u, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, u, strings.NewReader(body))
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	return res, string(b)
}

func TestRules(t *testing.T) {
	var seen []string
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Host+" "+r.URL.Path+" "+r.Header.Get("X-Test")+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Server", "origin")
		_, _ = fmt.Fprintf(w, `{"path":%q,"flag":false}`, r.URL.Path)
	}))
	defer origin.Close()
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "other %s", r.URL.Path)
	}))
	defer other.Close()

	p, s, client := start(t)
	p.SetInspect(true)
	_, err := p.SetRules([]contract.MITMRule{
		{Name: "no ads", Enabled: true, Match: contract.MITMMatch{Path: "/ads/*"}, Action: contract.MITMBlock},
		{Name: "config", Enabled: true, Match: contract.MITMMatch{Path: "/config.json"}, Action: contract.MITMMock, Body: `{"beta":true}`, ContentType: "application/json"},
		{Name: "staging", Enabled: true, Match: contract.MITMMatch{Path: "/game/*"}, Action: contract.MITMRedirect, To: other.URL},
		{Name: "header", Enabled: true, Action: contract.MITMHeaders, Side: contract.SideRequest, Set: map[string]string{"X-Test": "on"}},
		{Name: "drop server", Enabled: true, Action: contract.MITMHeaders, Side: contract.SideResponse, Remove: []string{"X-Server"}},
		{Name: "flag", Enabled: true, Match: contract.MITMMatch{Path: "/api/*"}, Action: contract.MITMReplace, Find: `"flag":false`, Replace: `"flag":true`},
		{Name: "post", Enabled: true, Match: contract.MITMMatch{Methods: []string{"post"}}, Action: contract.MITMReplace, Side: contract.SideRequest, Find: `a(\d)`, Replace: "b$1", Regex: true},
		{Name: "off", Enabled: false, Action: contract.MITMBlock},
	})
	if err != nil {
		t.Fatal(err)
	}

	res, body := get(t, client, http.MethodGet, origin.URL+"/ads/banner", "")
	if res.StatusCode != http.StatusForbidden || res.Header.Get("X-Holtdroid-Rule") != "no ads" {
		t.Fatalf("block: %d %v %q", res.StatusCode, res.Header, body)
	}
	if res, body = get(t, client, http.MethodGet, origin.URL+"/config.json", ""); res.StatusCode != http.StatusOK || body != `{"beta":true}` || res.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("mock: %d %q", res.StatusCode, body)
	}
	if _, body = get(t, client, http.MethodGet, origin.URL+"/game/start", ""); body != "other /game/start" {
		t.Fatalf("redirect: %q", body)
	}
	res, body = get(t, client, http.MethodGet, origin.URL+"/api/me", "")
	if body != `{"path":"/api/me","flag":true}` || res.Header.Get("X-Server") != "" {
		t.Fatalf("response rules: %q %v", body, res.Header)
	}
	if _, body = get(t, client, http.MethodPost, origin.URL+"/submit", "a1 a2"); body != `{"path":"/submit","flag":false}` {
		t.Fatalf("post: %q", body)
	}
	if !slices.Contains(seen, "/submit on b1 b2") && !slices.ContainsFunc(seen, func(s string) bool { return strings.HasSuffix(s, "/submit on b1 b2") }) {
		t.Fatalf("origin saw %q", seen)
	}
	if slices.ContainsFunc(seen, func(s string) bool { return strings.Contains(s, "/ads/") || strings.Contains(s, "/config.json") }) {
		t.Fatalf("blocked or mocked requests reached the server: %q", seen)
	}
	r := s.waitFinished(t, func(r contract.DevToolsRequest) bool { return strings.HasSuffix(r.URL, "/api/me") })
	if !slices.Contains(r.Rules, "flag") || !slices.Contains(r.Rules, "header") || !slices.Contains(r.Rules, "drop server") {
		t.Fatalf("rules on the flow = %v", r.Rules)
	}
	if got := p.Rules(); len(got) != 8 || got[0].ID == "" {
		t.Fatalf("rules = %+v", got)
	}
}

func TestSSERewrite(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		for i := range 3 {
			_, _ = fmt.Fprintf(w, "event: tick\ndata: {\"n\":%d,\"price\":10}\n\n", i)
			fl.Flush()
		}
	}))
	defer origin.Close()
	p, s, client := start(t)
	p.SetInspect(true)
	if _, err := p.SetRules([]contract.MITMRule{
		{Name: "price", Enabled: true, Action: contract.MITMReplace, Side: contract.SideSSE, Find: `"price":10`, Replace: `"price":99`},
	}); err != nil {
		t.Fatal(err)
	}
	_, body := get(t, client, http.MethodGet, origin.URL+"/stream", "")
	if strings.Count(body, `"price":99`) != 3 || strings.Contains(body, `"price":10`) || strings.Count(body, "\n\n") != 3 {
		t.Fatalf("stream = %q", body)
	}
	r := s.waitFinished(t, func(r contract.DevToolsRequest) bool { return strings.HasSuffix(r.URL, "/stream") })
	if !slices.Contains(r.Rules, "price") {
		t.Fatalf("rules = %v", r.Rules)
	}
}

func TestBlockedTunnel(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("secret"))
	}))
	defer srv.Close()
	p, s, client := start(t)
	if _, err := p.SetRules([]contract.MITMRule{
		{Name: "tracker", Enabled: true, Match: contract.MITMMatch{Host: "*.test"}, Action: contract.MITMBlock},
	}); err != nil {
		t.Fatal(err)
	}
	tr := client.Transport.(*http.Transport)
	tr.TLSClientConfig = &tls.Config{RootCAs: x509.NewCertPool(), ServerName: "example.com"}
	tr.TLSClientConfig.RootCAs.AddCert(srv.Certificate())
	if _, err := client.Get(srv.URL); err == nil {
		t.Fatal("a blocked host went through without the CA")
	}
	tr.TLSClientConfig.RootCAs.AddCert(p.CA().GetRootCA())
	tr.TLSClientConfig.ServerName = "example.test"
	res, err := client.Get(srv.URL + "/x")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("with the CA: %d", res.StatusCode)
	}
	r := s.waitFinished(t, func(r contract.DevToolsRequest) bool { return strings.HasSuffix(r.URL, "/x") })
	if !slices.Contains(r.Rules, "tracker") {
		t.Fatalf("flow = %+v", r)
	}
}

func TestRuleErrors(t *testing.T) {
	for name, r := range map[string]contract.MITMRule{
		"bad regex":            {Action: contract.MITMReplace, Find: "(", Regex: true},
		"replace with no find": {Action: contract.MITMReplace},
		"redirect nowhere":     {Action: contract.MITMRedirect, To: "staging"},
		"unknown action":       {Action: "explode"},
		"sse headers":          {Action: contract.MITMHeaders, Side: contract.SideSSE},
	} {
		if _, _, err := Compile([]contract.MITMRule{r}); !errors.Is(err, contract.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
