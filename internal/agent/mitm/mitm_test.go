package mitm

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/lqqyt2423/go-mitmproxy/proxy"

	"github.com/holtdroid/holtdroid/internal/contract"
)

type sink struct {
	mu       sync.Mutex
	started  []contract.DevToolsRequest
	finished []contract.DevToolsRequest
	sockets  []contract.DevToolsSocket
	frames   []string
}

func (s *sink) Clock() int64 { return time.Now().UnixMilli() }
func (s *sink) Started(r contract.DevToolsRequest) {
	s.mu.Lock()
	s.started = append(s.started, r)
	s.mu.Unlock()
}

func (s *sink) Finished(r contract.DevToolsRequest) {
	s.mu.Lock()
	s.finished = append(s.finished, r)
	s.mu.Unlock()
}

func (s *sink) Socket(st contract.DevToolsSocket) {
	s.mu.Lock()
	s.sockets = append(s.sockets, st)
	s.mu.Unlock()
}

func (s *sink) Frame(_ string, sent bool, _ int, payload []byte) {
	dir := "<"
	if sent {
		dir = ">"
	}
	s.mu.Lock()
	s.frames = append(s.frames, dir+string(payload))
	s.mu.Unlock()
}

func (s *sink) waitFinished(t *testing.T, match func(contract.DevToolsRequest) bool) contract.DevToolsRequest {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		for _, r := range s.finished {
			if match(r) {
				s.mu.Unlock()
				return r
			}
		}
		s.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no finished flow matched; got %+v", s.finished)
	return contract.DevToolsRequest{}
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return addr
}

func start(t *testing.T, plain ...string) (*Proxy, *sink, *http.Client) {
	t.Helper()
	ca, err := NewCA("Holtdroid test")
	if err != nil {
		t.Fatal(err)
	}
	s := &sink{}
	addr := freePort(t)
	p, err := New(Config{Listen: addr, Plain: plain, Insecure: true}, ca, s, func(a netip.Addr) string {
		if a == netip.MustParseAddr("127.0.0.1") {
			return "example.test"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = p.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	for range 100 {
		if c, err := net.Dial("tcp", addr); err == nil {
			_ = c.Close()
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca.GetRootCA())
	proxyURL, _ := url.Parse("http://" + addr)
	client := &http.Client{Transport: &http.Transport{
		Proxy:           http.ProxyURL(proxyURL),
		TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "example.test"},
	}}
	return p, s, client
}

func port(u string) string {
	parsed, _ := url.Parse(u)
	return parsed.Port()
}

func TestDecryptsHTTPSWithInspection(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "max-age=60")
		_, _ = w.Write([]byte(`{"echo":"` + string(body) + `"}`))
	}))
	defer srv.Close()
	p, s, client := start(t)
	p.SetInspect(true)

	res, err := client.Post(srv.URL+"/api?x=1", "text/plain", strings.NewReader("hi"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if string(body) != `{"echo":"hi"}` {
		t.Fatalf("body = %q", body)
	}
	r := s.waitFinished(t, func(r contract.DevToolsRequest) bool { return r.Method == http.MethodPost })
	if r.Tunnel || r.Status != 200 || r.Body != `{"echo":"hi"}` || r.PostData != "hi" || r.ResourceType != "Fetch" {
		t.Fatalf("flow = %+v", r)
	}
	if !strings.HasPrefix(r.URL, "https://127.0.0.1:") || !strings.HasSuffix(r.URL, "/api?x=1") {
		t.Fatalf("url = %s", r.URL)
	}
	if r.ResponseHeaders["Cache-Control"] != "max-age=60" || r.End < r.Start || r.Timing == nil {
		t.Fatalf("flow = %+v", r)
	}
}

func TestPassesHTTPSThroughWithoutInspection(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("secret"))
	}))
	defer srv.Close()
	_, s, client := start(t)
	tr := client.Transport.(*http.Transport)
	tr.TLSClientConfig = &tls.Config{RootCAs: x509.NewCertPool()}
	tr.TLSClientConfig.RootCAs.AddCert(srv.Certificate())
	tr.TLSClientConfig.ServerName = "example.com"

	res, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if string(body) != "secret" {
		t.Fatalf("body = %q", body)
	}
	tr.CloseIdleConnections()
	r := s.waitFinished(t, func(r contract.DevToolsRequest) bool { return r.Tunnel })
	if r.Method != http.MethodConnect || r.Body != "" || r.URL != "https://example.test:"+port(srv.URL)+"/" || r.Status != 200 {
		t.Fatalf("tunnel = %+v", r)
	}
	if r.RemoteAddress != "127.0.0.1:"+port(srv.URL) {
		t.Fatalf("address = %s", r.RemoteAddress)
	}
}

func TestReadsPlainHTTPWithoutInspection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<p>hello</p>"))
	}))
	defer srv.Close()
	_, s, client := start(t, port(srv.URL))

	res, err := client.Get(srv.URL + "/page")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	r := s.waitFinished(t, func(r contract.DevToolsRequest) bool { return r.Method == http.MethodGet })
	if r.Body != "<p>hello</p>" || r.MimeType != "text/html" || !strings.HasSuffix(r.URL, "/page") {
		t.Fatalf("flow = %+v", r)
	}
}

func TestWebSocketFrames(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		typ, msg, err := c.Read(r.Context())
		if err != nil {
			return
		}
		_ = c.Write(r.Context(), typ, append([]byte("re:"), msg...))
		_, _, _ = c.Read(r.Context())
	}))
	defer srv.Close()
	p, s, client := start(t)
	p.SetInspect(true)
	tr := client.Transport.(*http.Transport)
	tr.ForceAttemptHTTP2 = false

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "wss"+strings.TrimPrefix(srv.URL, "https")+"/ws", &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Write(ctx, websocket.MessageText, []byte("ping")); err != nil {
		t.Fatal(err)
	}
	_, msg, err := c.Read(ctx)
	if err != nil || string(msg) != "re:ping" {
		t.Fatalf("read %q %v", msg, err)
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		n := len(s.sockets)
		closed := n > 1 && s.sockets[n-1].State == "closed"
		s.mu.Unlock()
		if closed {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sockets) < 2 || s.sockets[0].State != "open" || !strings.HasSuffix(s.sockets[0].URL, "/ws") {
		t.Fatalf("sockets = %+v", s.sockets)
	}
	if strings.Join(s.frames, ",") != ">ping,<re:ping" {
		t.Fatalf("frames = %v", s.frames)
	}
}

func TestAndroidName(t *testing.T) {
	ca, err := NewCA("Holtdroid test")
	if err != nil {
		t.Fatal(err)
	}
	if n := ca.AndroidName(); len(n) != 10 || !strings.HasSuffix(n, ".0") {
		t.Fatalf("name = %s", n)
	}
	leaf, err := ca.GetCert("example.com")
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(leaf.Certificate[0])
	roots := x509.NewCertPool()
	roots.AddCert(ca.GetRootCA())
	if _, err := cert.Verify(x509.VerifyOptions{DNSName: "example.com", Roots: roots}); err != nil {
		t.Fatal(err)
	}
}

func TestMessageListsAreEmptied(t *testing.T) {
	if mutexOf(&proxy.WebSocketData{}) == nil || mutexOf(&proxy.SSEData{}) == nil {
		t.Fatal("go-mitmproxy's message lists have no mu field any more; WebSockets would keep every message")
	}
	s := &sink{}
	a := &addon{p: &Proxy{sink: s}}
	f := &proxy.Flow{WebSocket: &proxy.WebSocketData{}, SSE: &proxy.SSEData{}}
	for i := range 3 {
		f.WebSocket.Messages = append(f.WebSocket.Messages, &proxy.WebSocketMessage{Type: 1, Content: []byte{'a' + byte(i)}, FromClient: i == 0})
	}
	a.WebSocketMessage(f)
	f.SSE.Events = append(f.SSE.Events, &proxy.SSEEvent{Data: "x"})
	a.SSEMessage(f)
	if len(f.WebSocket.Messages) != 0 || len(f.SSE.Events) != 0 {
		t.Fatalf("kept %d messages, %d events", len(f.WebSocket.Messages), len(f.SSE.Events))
	}
	if strings.Join(s.frames, ",") != ">a,<b,<c" {
		t.Fatalf("frames = %v", s.frames)
	}
}
