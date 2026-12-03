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

	"github.com/holtdroid/holtdroid/contract"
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
	return startWith(t, Config{Plain: plain})
}

func startWith(t *testing.T, cfg Config) (*Proxy, *sink, *http.Client) {
	t.Helper()
	ca, err := NewCA("Holtdroid test")
	if err != nil {
		t.Fatal(err)
	}
	s := &sink{}
	addr := freePort(t)
	cfg.Listen, cfg.Insecure = addr, true
	p, err := New(cfg, ca, s, func(a netip.Addr) string {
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

func TestCapsBodies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bin":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte{0xff, 0xfe, 0x00, 0x01})
		case "/png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("not really a png"))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(strings.Repeat("é", 100)))
		}
	}))
	defer srv.Close()
	_, s, client := startWith(t, Config{Plain: []string{port(srv.URL)}, ResponseBody: 51, RequestBody: 10})

	for _, path := range []string{"/json", "/bin", "/png"} {
		res, err := client.Post(srv.URL+path, "text/plain", strings.NewReader(strings.Repeat("a", 100)))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(res.Body)
		_ = res.Body.Close()
	}
	j := s.waitFinished(t, func(r contract.DevToolsRequest) bool { return strings.HasSuffix(r.URL, "/json") })
	if j.Body != strings.Repeat("é", 25) || !j.BodyTruncated || j.Size != 200 || j.PostData != strings.Repeat("a", 10) || !j.PostDataTruncated {
		t.Fatalf("json flow = %+v", j)
	}
	if j.WallEnd < j.Wall || j.WallEnd == 0 {
		t.Fatalf("wall times = %d..%d", j.Wall, j.WallEnd)
	}
	for _, path := range []string{"/bin", "/png"} {
		r := s.waitFinished(t, func(r contract.DevToolsRequest) bool { return strings.HasSuffix(r.URL, path) })
		if r.Body != "" || r.BodySkipped != "type" || r.Size == 0 {
			t.Fatalf("%s flow = %+v", path, r)
		}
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

func TestWebSocketSubprotocolAndLargeFrames(t *testing.T) {
	var gotHeader http.Header
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Clone()
		w.Header().Set("X-Stream-Id", "42")
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			Subprotocols: []string{"video-v1"},
		})
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		c.SetReadLimit(-1)
		typ, msg, err := c.Read(r.Context())
		if err != nil {
			return
		}
		_ = c.Write(r.Context(), typ, msg)
		_, _, _ = c.Read(r.Context())
	}))
	defer srv.Close()

	p, _, client := start(t)
	p.SetInspect(true)
	tr := client.Transport.(*http.Transport)
	tr.ForceAttemptHTTP2 = false

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, "wss"+strings.TrimPrefix(srv.URL, "https")+"/stream?table=drg-tig", &websocket.DialOptions{
		HTTPClient:   client,
		Subprotocols: []string{"video-v1", "fallback"},
		HTTPHeader:   http.Header{"X-Client": {"android"}, "Cookie": {"sid=abc"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	c.SetReadLimit(-1)

	if c.Subprotocol() != "video-v1" {
		t.Fatalf("subprotocol = %q, want video-v1", c.Subprotocol())
	}
	if resp.Header.Get("X-Stream-Id") != "42" {
		t.Fatalf("X-Stream-Id = %q", resp.Header.Get("X-Stream-Id"))
	}
	if gotHeader.Get("X-Client") != "android" || gotHeader.Get("Cookie") != "sid=abc" {
		t.Fatalf("server saw headers = %v", gotHeader)
	}

	chunk := make([]byte, 96<<10)
	for i := range chunk {
		chunk[i] = byte(i)
	}
	if err := c.Write(ctx, websocket.MessageBinary, chunk); err != nil {
		t.Fatal(err)
	}
	typ, echoed, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || len(echoed) != len(chunk) {
		t.Fatalf("echo typ=%v len=%d err=%v", typ, len(echoed), err)
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
}

func TestWebSocketRejectedAndBlocked(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Reason", "denied")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("no access"))
	}))
	defer srv.Close()

	p, _, client := start(t)
	p.SetInspect(true)
	tr := client.Transport.(*http.Transport)
	tr.ForceAttemptHTTP2 = false

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, resp, err := websocket.Dial(ctx, "wss"+strings.TrimPrefix(srv.URL, "https")+"/stream", &websocket.DialOptions{
		HTTPClient: client,
	})
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden || resp.Header.Get("X-Reason") != "denied" {
		t.Fatalf("rejected dial: err=%v resp=%+v", err, resp)
	}

	if _, err := p.SetRules([]contract.MITMRule{
		{Name: "block ws", Enabled: true, Match: contract.MITMMatch{Path: "/blocked"}, Action: contract.MITMBlock},
	}); err != nil {
		t.Fatal(err)
	}
	_, resp, err = websocket.Dial(ctx, "wss"+strings.TrimPrefix(srv.URL, "https")+"/blocked", &websocket.DialOptions{
		HTTPClient: client,
	})
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden || resp.Header.Get("X-Holtdroid-Rule") != "block ws" {
		t.Fatalf("blocked dial: err=%v resp=%+v", err, resp)
	}
}

func TestWebSocketThroughUpstreamProxy(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"stream-v1"}})
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		typ, msg, err := c.Read(r.Context())
		if err != nil {
			return
		}
		_ = c.Write(r.Context(), typ, msg)
		_, _, _ = c.Read(r.Context())
	}))
	defer srv.Close()

	var connects sync.Map
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "connect only", http.StatusMethodNotAllowed)
			return
		}
		connects.Store(r.Host, true)
		dst, err := net.Dial("tcp", r.Host)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer func() { _ = dst.Close() }()
		src, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer func() { _ = src.Close() }()
		_, _ = io.WriteString(src, "HTTP/1.1 200 Connection Established\r\n\r\n")
		go func() { _, _ = io.Copy(dst, src) }()
		_, _ = io.Copy(src, dst)
	}))
	defer upstream.Close()

	ca, err := NewCA("Holtdroid test")
	if err != nil {
		t.Fatal(err)
	}
	addr := freePort(t)
	p, err := New(Config{Listen: addr, Upstream: upstream.URL, Insecure: true}, ca, &sink{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.SetInspect(true)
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
		Proxy:             http.ProxyURL(proxyURL),
		ForceAttemptHTTP2: false,
		TLSClientConfig:   &tls.Config{RootCAs: roots, ServerName: "example.test"},
	}}

	dialCtx, dialCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer dialCancel()
	c, _, err := websocket.Dial(dialCtx, "wss"+strings.TrimPrefix(srv.URL, "https")+"/stream", &websocket.DialOptions{
		HTTPClient:   client,
		Subprotocols: []string{"stream-v1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Subprotocol() != "stream-v1" {
		t.Fatalf("subprotocol = %q", c.Subprotocol())
	}
	if err := c.Write(dialCtx, websocket.MessageText, []byte("ok")); err != nil {
		t.Fatal(err)
	}
	_, msg, err := c.Read(dialCtx)
	if err != nil || string(msg) != "ok" {
		t.Fatalf("echo = %q %v", msg, err)
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
	if _, ok := connects.Load(strings.TrimPrefix(srv.URL, "https://")); !ok {
		t.Fatal("upstream proxy did not receive CONNECT")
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
	if d := cert.NotAfter.Sub(cert.NotBefore); d != DefaultLeafTTL {
		t.Fatalf("default leaf validity = %v, want %v", d, DefaultLeafTTL)
	}
	for _, want := range []time.Duration{30 * 24 * time.Hour, 12 * time.Hour} {
		custom, err := NewCA("Holtdroid custom", want)
		if err != nil {
			t.Fatal(err)
		}
		l, err := custom.GetCert("example.com")
		if err != nil {
			t.Fatal(err)
		}
		c, _ := x509.ParseCertificate(l.Certificate[0])
		if d := c.NotAfter.Sub(c.NotBefore); d != want {
			t.Fatalf("custom leaf validity = %v, want %v", d, want)
		}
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
