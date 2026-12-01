package mitm

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"github.com/coder/websocket"
	"github.com/lqqyt2423/go-mitmproxy/proxy"

	"github.com/holtdroid/holtdroid/internal/contract"
)

type connCtxKey struct{}

// hookWebSockets intercepts decrypted WebSocket upgrades on go-mitmproxy's
// internal attacker server. go-mitmproxy 1.9.5's handleWSS drops
// Sec-WebSocket-Protocol and server handshake headers, and buffers every
// frame until the socket closes.
func hookWebSockets(p *Proxy, pp *proxy.Proxy) error {
	srv := attackerServer(pp)
	if srv == nil {
		return errors.New("go-mitmproxy attacker has no server field")
	}
	origConnCtx := srv.ConnContext
	srv.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		if origConnCtx != nil {
			ctx = origConnCtx(ctx, c)
		}
		if cc := connContextOf(c); cc != nil {
			ctx = context.WithValue(ctx, connCtxKey{}, cc)
		}
		return ctx
	}
	next := srv.Handler
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isWebSocketUpgrade(r) {
			p.serveWebSocket(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
	return nil
}

func attackerServer(pp *proxy.Proxy) *http.Server {
	if pp == nil {
		return nil
	}
	af := reflect.ValueOf(pp).Elem().FieldByName("attacker")
	if !af.IsValid() || af.Kind() != reflect.Pointer || af.IsNil() {
		return nil
	}
	sf := af.Elem().FieldByName("server")
	if !sf.IsValid() || sf.Type() != reflect.TypeFor[*http.Server]() {
		return nil
	}
	return *(**http.Server)(unsafe.Pointer(sf.UnsafeAddr())) //nolint:gosec // unexported http.Server in go-mitmproxy
}

func connContextOf(c net.Conn) *proxy.ConnContext {
	if c == nil {
		return nil
	}
	v := reflect.ValueOf(c)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return nil
	}
	f := v.Elem().FieldByName("connCtx")
	if !f.IsValid() || f.Type() != reflect.TypeFor[*proxy.ConnContext]() {
		return nil
	}
	return *(**proxy.ConnContext)(unsafe.Pointer(f.UnsafeAddr())) //nolint:gosec // unexported connCtx on go-mitmproxy's attackerConn
}

func newWSClient(cfg Config, getClientCert func(*tls.CertificateRequestInfo) (*tls.Certificate, error)) (*http.Client, error) {
	tr := &http.Transport{
		DisableCompression: true,
		ForceAttemptHTTP2:  false,
		TLSNextProto:       map[string]func(string, *tls.Conn) http.RoundTripper{},
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify:   cfg.Insecure, //nolint:gosec // test-only option matching go-mitmproxy's SslInsecure
			GetClientCertificate: getClientCert,
		},
		Proxy: http.ProxyFromEnvironment,
	}
	if cfg.Upstream != "" {
		u, err := url.Parse(cfg.Upstream)
		if err != nil {
			return nil, err
		}
		tr.Proxy = http.ProxyURL(u)
	}
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

func isWebSocketUpgrade(r *http.Request) bool {
	return r.Method == http.MethodGet &&
		headerHasToken(r.Header, "Connection", "upgrade") &&
		headerHasToken(r.Header, "Upgrade", "websocket")
}

func headerTokens(h http.Header, key string) []string {
	var out []string
	for _, v := range h.Values(key) {
		for part := range strings.SplitSeq(v, ",") {
			if t := strings.TrimSpace(part); t != "" {
				out = append(out, t)
			}
		}
	}
	return out
}

func headerHasToken(h http.Header, key, token string) bool {
	for _, t := range headerTokens(h, key) {
		if strings.EqualFold(t, token) {
			return true
		}
	}
	return false
}

func (p *Proxy) serveWebSocket(w http.ResponseWriter, r *http.Request) {
	connCtx, _ := r.Context().Value(connCtxKey{}).(*proxy.ConnContext)
	scheme := "https"
	if connCtx != nil && !connCtx.ClientConn.Tls {
		scheme = "http"
	}
	u := *r.URL
	if u.Scheme == "" {
		u.Scheme = scheme
	}
	if u.Host == "" {
		u.Host = r.Host
	}

	f := &proxy.Flow{
		ConnContext: connCtx,
		Request: &proxy.Request{
			Method: r.Method,
			URL:    &u,
			Proto:  r.Proto,
			Header: r.Header.Clone(),
		},
	}
	if connCtx != nil {
		connCtx.FlowCount.Add(1)
	}
	p.beforeRequest(f)
	if f.Response != nil {
		writeProxyResponse(w, f.Response)
		return
	}

	target := *f.Request.URL
	switch target.Scheme {
	case "https":
		target.Scheme = "wss"
	case "http":
		target.Scheme = "ws"
	}

	dialOpts := &websocket.DialOptions{
		HTTPClient:   p.wsClient,
		HTTPHeader:   stripWSRequestHeaders(f.Request.Header),
		Host:         target.Host,
		Subprotocols: headerTokens(f.Request.Header, "Sec-WebSocket-Protocol"),
	}
	if h := f.Request.Header.Get("Host"); h != "" {
		dialOpts.Host = h
	}

	serverWS, resp, err := websocket.Dial(r.Context(), target.String(), dialOpts)
	if err != nil {
		if resp != nil {
			copyResponse(w, resp)
			return
		}
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer func() { _ = serverWS.CloseNow() }()

	if resp != nil {
		f.Response = &proxy.Response{StatusCode: resp.StatusCode, Header: resp.Header}
		p.responseHeaders(f)
		copyWSResponseHeaders(w.Header(), f.Response.Header)
	}

	acceptOpts := &websocket.AcceptOptions{InsecureSkipVerify: true}
	if sp := serverWS.Subprotocol(); sp != "" {
		acceptOpts.Subprotocols = []string{sp}
	}
	clientWS, err := websocket.Accept(w, r, acceptOpts)
	if err != nil {
		return
	}
	defer func() { _ = clientWS.CloseNow() }()

	clientWS.SetReadLimit(-1)
	serverWS.SetReadLimit(-1)

	id := fmt.Sprintf("ws-%d", p.wsSeq.Add(1))
	p.sink.Socket(contract.DevToolsSocket{
		ID:     id,
		URL:    target.String(),
		State:  "open",
		Status: http.StatusSwitchingProtocols,
	})
	defer p.sink.Socket(contract.DevToolsSocket{ID: id, State: "closed"})

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		p.pumpWS(id, true, clientWS, serverWS)
	}()
	go func() {
		defer wg.Done()
		p.pumpWS(id, false, serverWS, clientWS)
	}()
	wg.Wait()
}

func (p *Proxy) pumpWS(id string, sent bool, src, dst *websocket.Conn) {
	for {
		typ, data, err := src.Read(p.ctx)
		if err != nil {
			closePeer(dst, err)
			return
		}
		p.sink.Frame(id, sent, int(typ), data)
		if err := dst.Write(p.ctx, typ, data); err != nil {
			closePeer(src, err)
			return
		}
	}
}

func closePeer(dst *websocket.Conn, err error) {
	var ce websocket.CloseError
	if errors.As(err, &ce) && sendableCloseCode(ce.Code) {
		_ = dst.Close(ce.Code, ce.Reason)
		return
	}
	_ = dst.CloseNow()
}

func sendableCloseCode(code websocket.StatusCode) bool {
	if code == websocket.StatusNoStatusRcvd {
		return true
	}
	if code == 1004 || code == websocket.StatusAbnormalClosure || code == websocket.StatusTLSHandshake {
		return false
	}
	return (code >= websocket.StatusNormalClosure && code <= websocket.StatusBadGateway) ||
		(code >= 3000 && code <= 4999)
}

func hopHeaders(h http.Header) map[string]struct{} {
	skip := map[string]struct{}{
		"Connection":               {},
		"Keep-Alive":               {},
		"Proxy-Authenticate":       {},
		"Proxy-Authorization":      {},
		"Proxy-Connection":         {},
		"Te":                       {},
		"Trailer":                  {},
		"Transfer-Encoding":        {},
		"Upgrade":                  {},
		"Sec-Websocket-Key":        {},
		"Sec-Websocket-Version":    {},
		"Sec-Websocket-Accept":     {},
		"Sec-Websocket-Extensions": {},
		"Sec-Websocket-Protocol":   {},
	}
	for _, t := range headerTokens(h, "Connection") {
		skip[http.CanonicalHeaderKey(t)] = struct{}{}
	}
	return skip
}

func stripWSRequestHeaders(h http.Header) http.Header {
	skip := hopHeaders(h)
	out := make(http.Header, len(h))
	for k, vals := range h {
		ck := http.CanonicalHeaderKey(k)
		if ck == "Host" {
			continue
		}
		if _, ok := skip[ck]; ok {
			continue
		}
		out[k] = append([]string(nil), vals...)
	}
	if _, ok := out["User-Agent"]; !ok {
		out["User-Agent"] = []string{""}
	}
	return out
}

func copyWSResponseHeaders(dst, src http.Header) {
	skip := hopHeaders(src)
	for k, vals := range src {
		if _, ok := skip[http.CanonicalHeaderKey(k)]; ok {
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func copyResponse(w http.ResponseWriter, resp *http.Response) {
	var body []byte
	if resp.Body != nil {
		body, _ = io.ReadAll(resp.Body)
		_ = resp.Body.Close()
	}
	skip := hopHeaders(resp.Header)
	for k, vals := range resp.Header {
		ck := http.CanonicalHeaderKey(k)
		if ck == "Content-Length" {
			continue
		}
		if _, ok := skip[ck]; ok {
			continue
		}
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	if len(body) > 0 {
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	}
	w.WriteHeader(resp.StatusCode)
	if len(body) > 0 {
		_, _ = w.Write(body)
	}
}

func writeProxyResponse(w http.ResponseWriter, resp *proxy.Response) {
	for k, vals := range resp.Header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if len(resp.Body) > 0 {
		_, _ = w.Write(resp.Body)
	}
}
