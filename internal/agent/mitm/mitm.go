// Package mitm is the agent's traffic proxy (decision #199): go-mitmproxy
// behind the VPN sidecar, which hands it the device's TCP 80 and 443 as
// CONNECT requests. Plain HTTP is always read; HTTPS is decrypted only while
// inspection is on and passed through as a tunnel otherwise.
package mitm

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/lqqyt2423/go-mitmproxy/cert"
	"github.com/lqqyt2423/go-mitmproxy/proxy"
	"github.com/sirupsen/logrus"

	"github.com/holtdroid/holtdroid/contract"
)

const (
	ResponseBody = 256 << 10
	RequestBody  = 64 << 10
	TextFrame    = 128 << 10
	BinaryFrame  = 16 << 10
	streamAbove  = 4 << 20
)

// Sink receives what the proxy sees, with times from its Clock.
type Sink interface {
	Clock() int64
	Started(r contract.DevToolsRequest)
	Finished(r contract.DevToolsRequest)
	Socket(s contract.DevToolsSocket)
	Frame(socket string, sent bool, opcode int, payload []byte)
}

type Config struct {
	Listen   string
	Upstream string
	// Plain lists the ports read even without inspection; empty means 80.
	Plain []string
	// Insecure skips verifying servers' certificates, for tests only.
	Insecure bool
	// ResponseBody and RequestBody cut the bodies a flow keeps; 0 means
	// the package defaults.
	ResponseBody int
	RequestBody  int
}

type Proxy struct {
	cfg            Config
	ca             *CA
	sink           Sink
	names          func(netip.Addr) string
	inspect        atomic.Bool
	p              *proxy.Proxy
	upstreamClient *http.Client
	wsClient       *http.Client
	wsSeq          atomic.Uint64
	ctx            context.Context
	cancel         context.CancelFunc

	certsMu     sync.RWMutex
	clientCerts []tls.Certificate
	hasCerts    atomic.Bool

	compiled atomic.Pointer[[]rule]
	ruleList atomic.Pointer[[]contract.MITMRule]
}

// New makes the proxy; names returns the host name the device last
// resolved to an address, for HTTPS that isn't decrypted.
func New(cfg Config, ca *CA, sink Sink, names func(netip.Addr) string) (*Proxy, error) {
	logrus.SetOutput(io.Discard)
	if cfg.ResponseBody <= 0 {
		cfg.ResponseBody = ResponseBody
	}
	if cfg.RequestBody <= 0 {
		cfg.RequestBody = RequestBody
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &Proxy{cfg: cfg, ca: ca, sink: sink, names: names, ctx: ctx, cancel: cancel}
	wsClient, err := newWSClient(cfg, p.getClientCertificate)
	if err != nil {
		cancel()
		return nil, err
	}
	p.wsClient = wsClient
	pp, err := proxy.NewProxy(&proxy.Options{
		Addr:              cfg.Listen,
		Upstream:          cfg.Upstream,
		SslInsecure:       cfg.Insecure,
		StreamLargeBodies: streamAbove,
		NewCaFunc:         func() (cert.CA, error) { return ca, nil },
	})
	if err != nil {
		cancel()
		return nil, err
	}
	if err := hookWebSockets(p, pp); err != nil {
		cancel()
		return nil, err
	}
	if err := hookClientCerts(p, pp); err != nil {
		cancel()
		return nil, err
	}
	plain := cfg.Plain
	if len(plain) == 0 {
		plain = []string{"80"}
	}
	pp.SetShouldInterceptRule(func(req *http.Request) bool {
		_, port, _ := net.SplitHostPort(req.Host)
		if slices.Contains(plain, port) || p.inspect.Load() {
			return true
		}
		_, blocked := p.tunnelBlocked(p.name(req.Host))
		return blocked
	})
	pp.AddAddon(&addon{p: p})
	p.p = pp
	return p, nil
}

func (p *Proxy) Inspect() bool      { return p.inspect.Load() }
func (p *Proxy) SetInspect(on bool) { p.inspect.Store(on) }
func (p *Proxy) CA() *CA            { return p.ca }
func (p *Proxy) Close() error {
	p.cancel()
	if p.wsClient != nil {
		p.wsClient.CloseIdleConnections()
	}
	return p.p.Close()
}
func (p *Proxy) Listen() string { return p.cfg.Listen }
func (p *Proxy) name(hostport string) string {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	if a, err := netip.ParseAddr(host); err == nil && p.names != nil {
		if n := p.names(a.Unmap()); n != "" {
			return n
		}
	}
	return host
}

// Run serves until ctx ends.
func (p *Proxy) Run(ctx context.Context) error {
	errc := make(chan error, 1)
	go func() { errc <- p.p.Start() }()
	select {
	case <-ctx.Done():
		_ = p.Close()
		return nil
	case err := <-errc:
		p.cancel()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

type flow struct {
	mu       sync.Mutex
	req      contract.DevToolsRequest
	received atomic.Int64
	streamed bool
}

func (fl *flow) used(names ...string) {
	if len(names) == 0 {
		return
	}
	fl.mu.Lock()
	for _, n := range names {
		if !slices.Contains(fl.req.Rules, n) {
			fl.req.Rules = append(fl.req.Rules, n)
		}
	}
	fl.mu.Unlock()
}

type addon struct {
	proxy.BaseAddon
	p     *Proxy
	flows sync.Map
}

func upgrade(h http.Header) bool {
	return strings.EqualFold(h.Get("Upgrade"), "websocket")
}

func (a *addon) Requestheaders(f *proxy.Flow) {
	if f.Request.Method == http.MethodConnect {
		if !f.ConnContext.Intercept {
			a.tunnel(f)
		}
		return
	}
	if upgrade(f.Request.Header) {
		a.p.beforeRequest(f)
		return
	}
	if a.p.hasCerts.Load() {
		f.UseSeparateClient = true
	}
	now := a.p.sink.Clock()
	r := contract.DevToolsRequest{
		ID:             f.Id.String(),
		Start:          now,
		Wall:           f.StartTime.UnixMilli(),
		Method:         f.Request.Method,
		URL:            f.Request.URL.String(),
		RequestHeaders: headers(f.Request.Header),
		Protocol:       protocol(f.Request.Proto),
	}
	if sc := f.ConnContext.ServerConn; sc != nil {
		r.RemoteAddress = sc.Address
	}
	fl := &flow{req: r}
	a.flows.Store(f.Id, fl)
	a.p.sink.Started(r)
	fl.used(a.p.beforeRequest(f)...)
	go func() {
		<-f.Done()
		a.flows.Delete(f.Id)
		a.finish(f, fl)
	}()
}

func (a *addon) flow(f *proxy.Flow) *flow {
	v, _ := a.flows.Load(f.Id)
	fl, _ := v.(*flow)
	return fl
}

func (a *addon) Request(f *proxy.Flow) {
	fl := a.flow(f)
	if fl == nil {
		return
	}
	fl.mu.Lock()
	if len(f.Request.Body) > 0 {
		body, err := f.Request.DecodedBody()
		if err != nil {
			body = f.Request.Body
		}
		fl.req.PostData, fl.req.PostDataTruncated = text(body, a.p.cfg.RequestBody)
	}
	fl.mu.Unlock()
	fl.used(a.p.requestBody(f)...)
}

func (a *addon) Response(f *proxy.Flow) {
	if fl := a.flow(f); fl != nil {
		fl.used(a.p.responseBody(f)...)
	}
}

func (a *addon) Responseheaders(f *proxy.Flow) {
	if fl := a.flow(f); fl != nil {
		fl.mu.Lock()
		fl.req.Response = a.p.sink.Clock()
		fl.mu.Unlock()
		fl.used(a.p.responseHeaders(f)...)
	}
}

func (a *addon) StreamResponseModifier(f *proxy.Flow, in io.Reader) io.Reader {
	fl := a.flow(f)
	if fl == nil || f.Response == nil || f.Response.Body != nil {
		return in
	}
	if strings.Contains(f.Response.Header.Get("Content-Type"), "text/event-stream") && f.Response.Header.Get("Content-Encoding") == "" {
		if rules := a.p.matching(f, contract.SideSSE, contract.MITMReplace); len(rules) > 0 {
			in = newSSERewriter(in, rules, func(name string) { fl.used(name) })
		}
	}
	fl.mu.Lock()
	fl.streamed = true
	fl.mu.Unlock()
	return &counter{r: in, n: &fl.received}
}

func (a *addon) RequestError(f *proxy.Flow, err error) {
	if fl := a.flow(f); fl != nil {
		fl.mu.Lock()
		fl.req.Error = err.Error()
		fl.mu.Unlock()
	}
}

type counter struct {
	r io.Reader
	n *atomic.Int64
}

func (c *counter) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n.Add(int64(n))
	return n, err
}

func (a *addon) finish(f *proxy.Flow, fl *flow) {
	now := a.p.sink.Clock()
	fl.mu.Lock()
	r := fl.req
	streamed := fl.streamed
	fl.mu.Unlock()
	r.End, r.WallEnd = now, time.Now().UnixMilli()
	if res := f.Response; res != nil && r.Error == "" {
		r.Status = res.StatusCode
		r.StatusText = http.StatusText(res.StatusCode)
		r.ResponseHeaders = headers(res.Header)
		r.MimeType, _, _ = mime.ParseMediaType(res.Header.Get("Content-Type"))
		r.ResourceType = resourceType(r.MimeType, f.Request.Header)
		if loc := res.Header.Get("Location"); loc != "" && res.StatusCode >= 300 && res.StatusCode < 400 {
			if u, err := f.Request.URL.Parse(loc); err == nil {
				r.Redirect = u.String()
			}
		}
		switch {
		case streamed:
			r.Size = fl.received.Load()
			r.BodySkipped = "size"
		default:
			r.Size = int64(len(res.Body))
			body, err := res.DecodedBody()
			if err != nil {
				body = res.Body
			}
			switch {
			case len(body) == 0:
			case r.ResourceType == "Image" || r.ResourceType == "Media" || r.ResourceType == "Font" || !utf8.Valid(body):
				r.BodySkipped = "type"
			default:
				r.Body, r.BodyTruncated = text(body, a.p.cfg.ResponseBody)
			}
		}
	} else if r.Error == "" {
		r.Canceled = true
	}
	if r.Response == 0 {
		r.Response = r.End
	}
	r.Timing = &contract.DevToolsTiming{
		Blocked: -1, DNS: -1, Connect: -1, SSL: -1,
		Wait:    float64(r.Response - r.Start),
		Receive: float64(r.End - r.Response),
	}
	a.p.sink.Finished(r)
}

func (a *addon) tunnel(f *proxy.Flow) {
	host := f.Request.URL.Host
	if host == "" {
		host = f.Request.Raw().Host
	}
	name := a.p.name(host)
	_, port, _ := net.SplitHostPort(host)
	u := "https://" + name
	if port != "" && port != "443" {
		u += ":" + port
	}
	r := contract.DevToolsRequest{
		ID:            f.Id.String(),
		Start:         a.p.sink.Clock(),
		Wall:          f.StartTime.UnixMilli(),
		Method:        http.MethodConnect,
		URL:           u + "/",
		RemoteAddress: host,
		Tunnel:        true,
	}
	a.p.sink.Started(r)
	var failed atomic.Pointer[string]
	a.flows.Store(f.Id, &failed)
	go func() {
		<-f.Done()
		a.flows.Delete(f.Id)
		r.End, r.WallEnd = a.p.sink.Clock(), time.Now().UnixMilli()
		if msg := failed.Load(); msg != nil {
			r.Error = *msg
		} else {
			r.Status = http.StatusOK
			r.StatusText = "Connection Established"
		}
		a.p.sink.Finished(r)
	}()
}

func (a *addon) HTTPConnectError(f *proxy.Flow, err error) {
	if v, ok := a.flows.Load(f.Id); ok {
		if p, ok := v.(*atomic.Pointer[string]); ok {
			msg := err.Error()
			p.Store(&msg)
		}
	}
}

func (a *addon) WebSocketStart(f *proxy.Flow) {
	u := *f.Request.URL
	if f.Request.Method == http.MethodConnect {
		u.Scheme, u.Host, u.Path = "ws", a.p.name(f.Request.Raw().Host), "/"
	}
	a.p.sink.Socket(contract.DevToolsSocket{ID: f.Id.String(), URL: u.String(), State: "open", Status: http.StatusSwitchingProtocols})
}

// WebSocketMessage hands on the flow's new messages and empties its list,
// which go-mitmproxy would otherwise keep until the socket closes. The list
// is guarded by an unexported mutex, reached through reflection.
func (a *addon) WebSocketMessage(f *proxy.Flow) {
	ws := f.WebSocket
	mu := mutexOf(ws)
	if mu == nil {
		return
	}
	mu.Lock()
	ms := slices.Clone(ws.Messages)
	clear(ws.Messages)
	ws.Messages = ws.Messages[:0]
	mu.Unlock()
	for _, m := range ms {
		a.p.sink.Frame(f.Id.String(), m.FromClient, m.Type, m.Content)
	}
}

// SSEMessage drops the events go-mitmproxy collects for a streamed
// response; the proxy doesn't keep them.
func (a *addon) SSEMessage(f *proxy.Flow) {
	sse := f.SSE
	if mu := mutexOf(sse); mu != nil {
		mu.Lock()
		clear(sse.Events)
		sse.Events = sse.Events[:0]
		mu.Unlock()
	}
}

// mutexOf returns the unexported mu field of *WebSocketData or *SSEData.
func mutexOf[T any](v *T) *sync.Mutex {
	if v == nil {
		return nil
	}
	f := reflect.ValueOf(v).Elem().FieldByName("mu")
	if !f.IsValid() || f.Type() != reflect.TypeFor[sync.Mutex]() {
		return nil
	}
	return (*sync.Mutex)(unsafe.Pointer(f.UnsafeAddr())) //nolint:gosec // the library's own lock over its message list
}

func (a *addon) WebSocketEnd(f *proxy.Flow) {
	a.p.sink.Socket(contract.DevToolsSocket{ID: f.Id.String(), State: "closed"})
}

func headers(h http.Header) map[string]string {
	if len(h) == 0 {
		return nil
	}
	out := make(map[string]string, len(h))
	for k, v := range h {
		out[http.CanonicalHeaderKey(k)] = strings.Join(v, "\n")
	}
	return out
}

func protocol(proto string) string {
	switch proto {
	case "HTTP/2.0":
		return "h2"
	case "HTTP/1.1":
		return "http/1.1"
	case "HTTP/1.0":
		return "http/1.0"
	}
	return strings.ToLower(proto)
}

func resourceType(mimeType string, req http.Header) string {
	switch {
	case mimeType == "text/html" || mimeType == "application/xhtml+xml":
		if strings.Contains(req.Get("Accept"), "text/html") {
			return "Document"
		}
		return "Fetch"
	case strings.Contains(mimeType, "javascript") || mimeType == "application/wasm":
		return "Script"
	case mimeType == "text/css":
		return "Stylesheet"
	case strings.HasPrefix(mimeType, "image/"):
		return "Image"
	case strings.HasPrefix(mimeType, "audio/") || strings.HasPrefix(mimeType, "video/") || strings.Contains(mimeType, "mpegurl") || mimeType == "application/dash+xml":
		return "Media"
	case strings.HasPrefix(mimeType, "font/") || strings.Contains(mimeType, "font"):
		return "Font"
	case mimeType == "text/event-stream":
		return "EventSource"
	case strings.Contains(mimeType, "json") || strings.Contains(mimeType, "xml") || strings.HasPrefix(mimeType, "text/"):
		return "Fetch"
	}
	return "Other"
}

func text(b []byte, limit int) (string, bool) {
	if !utf8.Valid(b) {
		s := base64.StdEncoding.EncodeToString(b)
		if len(s) > limit {
			return s[:limit/4*4], true
		}
		return s, false
	}
	if len(b) <= limit {
		return string(b), false
	}
	for limit > 0 && !utf8.RuneStart(b[limit]) {
		limit--
	}
	return string(b[:limit]), true
}
