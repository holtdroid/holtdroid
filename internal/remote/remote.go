// Package remote lets an api use a provider on another network: a bearer
// token and TLS on the provider's listener, and a relay that carries the
// session agents' requests for the api's internal endpoints over a
// connection the api opens, so the provider's network never connects to the
// api's.
package remote

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/internal/contract/sshgw"
)

const RelayPath = "/v1/relay"

// RequireToken answers 401 to every request but GET /v1/health without
// Authorization: Bearer token. An empty token lets everything through.
func RequireToken(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v1/health" {
			next.ServeHTTP(w, r)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ServerTLS loads a certificate and key; empty paths mean plain HTTP.
func ServerTLS(certFile, keyFile string) (*tls.Config, error) {
	if certFile == "" && keyFile == "" {
		return nil, nil
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("tls: %w", err)
	}
	return &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}, nil
}

// Transport reaches a provider over HTTP/1.1, so WebSockets work through TLS
// too. It trusts caPEM instead of the system roots when given, sends the
// token and never forwards a browser's cookies or credentials, which belong
// to the api.
func Transport(token, caPEM string) (http.RoundTripper, error) {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ForceAttemptHTTP2 = false
	t.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS13}
	if caPEM != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(caPEM)) {
			return nil, errors.New("ca holds no PEM certificate")
		}
		t.TLSClientConfig.RootCAs = pool
	}
	return roundTripper(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.Header.Del("Cookie")
		r.Header.Del("Authorization")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		return t.RoundTrip(r)
	}), nil
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// ByHost sends requests for a host in routes through its transport and the
// rest through fallback.
func ByHost(fallback http.RoundTripper, routes map[string]http.RoundTripper) http.RoundTripper {
	if len(routes) == 0 {
		return fallback
	}
	return roundTripper(func(r *http.Request) (*http.Response, error) {
		if rt, ok := routes[r.URL.Scheme+"://"+r.URL.Host]; ok {
			return rt.RoundTrip(r)
		}
		return fallback.RoundTrip(r)
	})
}

// Origin is scheme://host of a URL, the key of ByHost.
func Origin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("%q is not an absolute URL", raw)
	}
	return u.Scheme + "://" + u.Host, nil
}

// Relay is the provider's end: the api connects to RelayPath and Handler
// forwards each agent request over the newest of those connections.
type Relay struct {
	log      *slog.Logger
	mu       sync.Mutex
	sessions []*yamux.Session
}

func NewRelay(log *slog.Logger) *Relay { return &Relay{log: log} }

func (r *Relay) Accept(w http.ResponseWriter, req *http.Request) {
	ws, err := websocket.Accept(w, req, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(sshgw.TunnelReadLimit)
	conn := websocket.NetConn(context.WithoutCancel(req.Context()), ws, websocket.MessageBinary)
	sess, err := yamux.Client(conn, sshgw.YamuxConfig())
	if err != nil {
		conn.Close()
		return
	}
	r.mu.Lock()
	r.sessions = append(r.sessions, sess)
	r.mu.Unlock()
	r.log.Info("api connected to the relay", "remote", req.RemoteAddr)
	select {
	case <-sess.CloseChan():
	case <-req.Context().Done():
		sess.Close()
	}
	r.mu.Lock()
	r.sessions = slices.DeleteFunc(r.sessions, func(s *yamux.Session) bool { return s == sess })
	r.mu.Unlock()
	r.log.Info("api left the relay", "remote", req.RemoteAddr)
}

var errNoAPI = errors.New("no api is connected to the relay")

func (r *Relay) dial(context.Context, string, string) (net.Conn, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range slices.Backward(r.sessions) {
		if !s.IsClosed() {
			if c, err := s.Open(); err == nil {
				return c, nil
			}
		}
	}
	return nil, errNoAPI
}

// Handler serves the agents: every request goes to the api as it is.
func (r *Relay) Handler() http.Handler {
	target := &url.URL{Scheme: "http", Host: "api"}
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Header.Del("Authorization")
			pr.Out.Header.Del("Cookie")
		},
		Transport:     &http.Transport{DialContext: r.dial, MaxIdleConnsPerHost: 16, IdleConnTimeout: time.Minute},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			http.Error(w, err.Error(), http.StatusBadGateway)
		},
	}
}

// DialRelay is the api's end: it connects to the provider at baseURL and
// serves handler to it until the connection ends or ctx is done.
func DialRelay(ctx context.Context, baseURL string, hc *http.Client, handler http.Handler) error {
	ws, resp, err := websocket.Dial(ctx, strings.TrimRight(baseURL, "/")+RelayPath, &websocket.DialOptions{HTTPClient: hc})
	if err != nil {
		if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols {
			defer resp.Body.Close()
			msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
			return &contract.StatusError{Status: resp.StatusCode, Detail: strings.TrimSpace(string(msg))}
		}
		return err
	}
	ws.SetReadLimit(sshgw.TunnelReadLimit)
	conn := websocket.NetConn(context.WithoutCancel(ctx), ws, websocket.MessageBinary)
	sess, err := yamux.Server(conn, sshgw.YamuxConfig())
	if err != nil {
		conn.Close()
		return fmt.Errorf("yamux: %w", err)
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		select {
		case <-ctx.Done():
		case <-sess.CloseChan():
		}
		_ = srv.Close()
		_ = sess.Close()
	}()
	if err := srv.Serve(sess); err != nil && !errors.Is(err, http.ErrServerClosed) && !sess.IsClosed() {
		return err
	}
	return nil
}

// KeepRelay redials after every disconnect with a backoff up to 30 seconds.
func KeepRelay(ctx context.Context, log *slog.Logger, baseURL string, hc *http.Client, handler http.Handler) {
	wait := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := DialRelay(ctx, baseURL, hc, handler)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > time.Minute {
			wait = time.Second
		}
		log.Warn("relay to the provider ended", "url", baseURL, "err", err, "retryIn", wait)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, 30*time.Second)
	}
}
