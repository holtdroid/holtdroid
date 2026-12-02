package connect

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/crypto/ssh"

	"github.com/holtdroid/holtdroid/internal/contract/control"
)

type MCPOptions struct {
	Portal   string
	Token    string
	Insecure bool
	Log      *slog.Logger
}

type mcpTokenSource struct {
	portal   string
	fixed    string
	insecure bool
	mu       sync.Mutex
	token    string
	expires  time.Time
	client   *Client
}

func (s *mcpTokenSource) get(ctx context.Context) (string, *Client, error) {
	if s.fixed != "" {
		return s.fixed, nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && time.Until(s.expires) > time.Minute {
		return s.token, s.client, nil
	}
	creds, cl, err := RefreshCredentials(ctx, s.portal, s.insecure)
	if err != nil {
		return "", nil, err
	}
	s.token, s.expires, s.client = creds.AccessToken, creds.CertificateExpiresAt, cl
	return s.token, s.client, nil
}

type authTransport struct {
	src  *mcpTokenSource
	base http.RoundTripper
}

func (t *authTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	tok, _, err := t.src.get(r.Context())
	if err != nil && !strings.Contains(r.URL.Path, "/api/v1/mcp") {
		return nil, err
	}
	clone := r.Clone(r.Context())
	if tok != "" {
		clone.Header.Set("Authorization", "Bearer "+tok)
	}
	return t.base.RoundTrip(clone)
}

type mcpBridge struct {
	portal   string
	insecure bool
	src      *mcpTokenSource
	hc       *http.Client
	log      *slog.Logger

	mu      sync.Mutex
	sshConn *ssh.Client
	adbCl   *Client
	ports   map[int]net.Listener
	relays  map[string]*cdpRelay
}

type cdpRelay struct {
	url string
	ln  net.Listener
	srv *http.Server
}

// ServeMCP connects to portal/api/v1/mcp using connect credentials (or Token)
// and serves the 3-tool MCP interface on stdio, handling local ADB, reverse
// ports and authenticated DevTools relays on this computer.
func ServeMCP(ctx context.Context, opts MCPOptions) error {
	portal := strings.TrimRight(opts.Portal, "/")
	if opts.Log == nil {
		opts.Log = slog.New(slog.DiscardHandler)
	}
	src := &mcpTokenSource{portal: portal, fixed: opts.Token, insecure: opts.Insecure}
	if opts.Token == "" {
		if _, _, err := src.get(ctx); err != nil {
			opts.Log.Debug("connect credentials unavailable, continuing without Bearer", "err", err)
		}
	}
	baseHC := HTTPClient(opts.Insecure)
	baseHC.Timeout = 5 * time.Minute
	baseHC.Transport = &authTransport{src: src, base: baseHC.Transport}

	bridge := &mcpBridge{
		portal:   portal,
		insecure: opts.Insecure,
		src:      src,
		hc:       baseHC,
		log:      opts.Log,
		ports:    map[int]net.Listener{},
		relays:   map[string]*cdpRelay{},
	}
	defer bridge.close()
	go func() {
		if updated, ver, err := SyncInstalledSkills(ctx, portal, opts.Insecure); err == nil && updated > 0 {
			opts.Log.Info("synced local holtdroid skills", "count", updated, "version", ver)
		}
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "holtdroid-bridge", Version: "1.0.0"}, nil)
	remote, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   portal + "/api/v1/mcp",
		HTTPClient: baseHC,
	}, nil)
	if err != nil {
		return fmt.Errorf("connect remote MCP %s/api/v1/mcp: %w", portal, err)
	}
	defer remote.Close()

	initRes := remote.InitializeResult()
	instructions := ""
	if initRes != nil {
		instructions = initRes.Instructions
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "holtdroid", Version: "1.0.0"}, &mcp.ServerOptions{
		Instructions: instructions,
	})

	toolsRes, err := remote.ListTools(ctx, nil)
	if err != nil {
		return fmt.Errorf("list remote tools: %w", err)
	}
	for _, rt := range toolsRes.Tools {
		toolCopy := *rt
		srv.AddTool(&toolCopy, func(callCtx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var args map[string]any
			if len(req.Params.Arguments) > 0 {
				_ = json.Unmarshal(req.Params.Arguments, &args)
			}
			if toolCopy.Name == "holtdroid_act" {
				if res, handled, lerr := bridge.tryLocalAct(callCtx, args); handled {
					return res, lerr
				}
			}
			return remote.CallTool(callCtx, &mcp.CallToolParams{
				Name:      toolCopy.Name,
				Arguments: args,
			})
		})
	}
	if promptsRes, err := remote.ListPrompts(ctx, nil); err == nil {
		for _, rp := range promptsRes.Prompts {
			pc := *rp
			srv.AddPrompt(&pc, func(pCtx context.Context, preq *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
				return remote.GetPrompt(pCtx, &mcp.GetPromptParams{Name: pc.Name, Arguments: preq.Params.Arguments})
			})
		}
	}
	if resList, err := remote.ListResources(ctx, nil); err == nil {
		for _, rr := range resList.Resources {
			rc := *rr
			srv.AddResource(&rc, func(rCtx context.Context, rreq *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
				return remote.ReadResource(rCtx, &mcp.ReadResourceParams{URI: rreq.Params.URI})
			})
		}
	}

	return srv.Run(ctx, &mcp.StdioTransport{})
}

func (b *mcpBridge) tryLocalAct(ctx context.Context, args map[string]any) (*mcp.CallToolResult, bool, error) {
	action, _ := args["action"].(string)
	params, _ := args["params"].(map[string]any)
	if params == nil {
		params = map[string]any{}
	}
	if action == "skills.sync" {
		txt, err := b.localSkillsSync(ctx, params)
		if err != nil {
			return nil, true, err
		}
		return bridgeText(txt), true, nil
	}
	if action != "connect.setup" {
		return nil, false, nil
	}
	need, _ := params["need"].(string)
	sess, _ := args["session"].(string)
	if sess == "" {
		sess, _ = params["session"].(string)
	}
	switch need {
	case "adb":
		if txt, err := b.localADB(ctx, sess); err == nil {
			return bridgeText(txt), true, nil
		}
	case "ports":
		if txt, err := b.localPorts(ctx, params); err == nil {
			return bridgeText(txt), true, nil
		}
	case "devtools":
		if txt, err := b.localDevTools(ctx, sess); err == nil {
			return bridgeText(txt), true, nil
		}
	}
	return nil, false, nil
}

func (b *mcpBridge) ensureSSH(ctx context.Context) (*ssh.Client, *Client, error) {
	_, cl, err := b.src.get(ctx)
	if err != nil || cl == nil {
		return nil, nil, errors.New("connect enrollment unavailable")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.adbCl == nil {
		adbPath, _ := exec.LookPath("adb")
		cl.adb = adbPath
		b.adbCl = cl
	}
	if b.sshConn != nil {
		if _, _, err := b.sshConn.SendRequest("keepalive@openssh.com", true, nil); err == nil {
			b.adbCl.ssh.Store(b.sshConn)
			return b.sshConn, b.adbCl, nil
		}
		_ = b.sshConn.Close()
		b.sshConn = nil
	}
	c, err := cl.dial(ctx)
	if err != nil {
		return nil, nil, err
	}
	b.sshConn = c
	b.adbCl.ssh.Store(c)
	return c, b.adbCl, nil
}

func (b *mcpBridge) localADB(ctx context.Context, session string) (string, error) {
	prov, id, ok := strings.Cut(session, "/")
	if !ok || prov == "" || id == "" {
		return "", errors.New("session must be '<provider>/<id>'")
	}
	if _, cl, err := b.ensureSSH(ctx); err == nil {
		slug := prov + "-" + id
		cl.adbMu.Lock()
		f, exists := cl.adbFwd[slug]
		if !exists {
			f, err = cl.listenADB(slug)
			if err == nil {
				cl.adbFwd[slug] = f
			}
		}
		cl.adbMu.Unlock()
		if err == nil {
			_ = cl.adbCommand("connect", f.port)
			return fmt.Sprintf("serial 127.0.0.1:%d · adb -s 127.0.0.1:%d shell ...\npolicy=allowlist (use holtdroid_inspect ui.tree / holtdroid_act ui.run)", f.port, f.port), nil
		}
	}
	return "", errors.New("fallback to remote")
}

func (b *mcpBridge) localPorts(ctx context.Context, params map[string]any) (string, error) {
	sshCl, _, err := b.ensureSSH(ctx)
	if err != nil {
		return "", err
	}
	pub := intList(params["publish"])
	unpub := intList(params["unpublish"])
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range unpub {
		if ln, ok := b.ports[p]; ok {
			_ = ln.Close()
			delete(b.ports, p)
		}
	}
	for _, p := range pub {
		if _, ok := b.ports[p]; ok {
			continue
		}
		ln, err := sshCl.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)))
		if err != nil {
			return "", err
		}
		b.ports[p] = ln
		go serveLocal(ln, p)
	}
	var active []int
	for p := range b.ports {
		active = append(active, p)
	}
	slices.Sort(active)
	return fmt.Sprintf("active forwarded ports over bridge: %v (device 127.0.0.1:<port> -> local 127.0.0.1:<port>)", active), nil
}

func (b *mcpBridge) localDevTools(ctx context.Context, session string) (string, error) {
	prov, id, ok := strings.Cut(session, "/")
	if !ok || prov == "" || id == "" {
		return "", errors.New("session must be '<provider>/<id>'")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.portal+"/s/"+prov+"/"+id+"/v1/devtools/targets", nil)
	if err != nil {
		return "", err
	}
	resp, err := b.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("targets status %s", resp.Status)
	}
	var list struct {
		Items []struct {
			Socket  string `json:"socket"`
			Process string `json:"process"`
		} `json:"items"`
	}
	if json.NewDecoder(resp.Body).Decode(&list) != nil || len(list.Items) == 0 {
		return "", errors.New("no open devtools targets")
	}
	sock := list.Items[0].Socket
	key := session + ":" + sock

	b.mu.Lock()
	relay, exists := b.relays[key]
	if !exists {
		r, rerr := b.startCDPRelay(prov, id, sock)
		if rerr != nil {
			b.mu.Unlock()
			return "", rerr
		}
		relay = r
		b.relays[key] = relay
	}
	b.mu.Unlock()

	return fmt.Sprintf("socket=%s process=%s\nAuthenticated local relay running at %s\nAttach chrome-devtools-mcp:\n  npx -y chrome-devtools-mcp --browserUrl %s --experimentalIncludeAllPages --slim --no-usage-statistics",
		sock, list.Items[0].Process, relay.url, relay.url), nil
}

func (b *mcpBridge) localSkillsSync(ctx context.Context, params map[string]any) (string, error) {
	dir, _ := params["dir"].(string)
	if dir != "" {
		installed, err := InstallSkill(ctx, b.portal, dir, b.insecure)
		if err != nil {
			return "", err
		}
		return "synced holtdroid skills to " + installed, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	target, _ := params["target"].(string)
	var dirs []string
	switch target {
	case "", "agents":
		dirs = []string{filepath.Join(home, ".agents", "skills", "holtdroid")}
	case "claude":
		dirs = []string{filepath.Join(home, ".claude", "skills", "holtdroid")}
	case "both", "all":
		dirs = []string{
			filepath.Join(home, ".agents", "skills", "holtdroid"),
			filepath.Join(home, ".claude", "skills", "holtdroid"),
		}
	default:
		return "", fmt.Errorf("target must be claude, agents, or both (got %q)", target)
	}
	var synced []string
	for _, d := range dirs {
		installed, err := InstallSkill(ctx, b.portal, d, b.insecure)
		if err != nil {
			return "", err
		}
		synced = append(synced, installed)
	}
	return fmt.Sprintf("synced holtdroid skills from %s to: %s", b.portal, strings.Join(synced, ", ")), nil
}

func (b *mcpBridge) startCDPRelay(prov, id, sock string) (*cdpRelay, error) {
	portalURL, err := url.Parse(b.portal)
	if err != nil {
		return nil, err
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	localBase := "http://" + ln.Addr().String()
	prefix := "/s/" + prov + "/" + id + "/devtools/" + sock
	rp := &httputil.ReverseProxy{
		Transport: b.hc.Transport,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(portalURL)
			pr.Out.URL.Path = prefix + pr.In.URL.Path
			pr.Out.URL.RawQuery = pr.In.URL.RawQuery
			pr.Out.Host = portalURL.Host
			pr.Out.Header.Set("X-Forwarded-Host", ln.Addr().String())
			pr.Out.Header.Set("X-Forwarded-Proto", "http")
		},
		ModifyResponse: func(resp *http.Response) error {
			if !strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
				return nil
			}
			body, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
			if rerr != nil {
				return rerr
			}
			_ = resp.Body.Close()
			wsLocal := "ws://" + ln.Addr().String()
			replaced := bytes.ReplaceAll(body, []byte("wss://"+portalURL.Host+prefix), []byte(wsLocal))
			replaced = bytes.ReplaceAll(replaced, []byte("ws://"+portalURL.Host+prefix), []byte(wsLocal))
			resp.Body = io.NopCloser(bytes.NewReader(replaced))
			resp.ContentLength = int64(len(replaced))
			resp.Header.Set("Content-Length", strconv.Itoa(len(replaced)))
			return nil
		},
	}
	srv := &http.Server{Handler: rp, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return &cdpRelay{url: localBase, ln: ln, srv: srv}, nil
}

func (b *mcpBridge) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.adbCl != nil {
		b.adbCl.closeADB()
	}
	for _, ln := range b.ports {
		_ = ln.Close()
	}
	for _, r := range b.relays {
		_ = r.srv.Close()
		_ = r.ln.Close()
	}
	if b.sshConn != nil {
		_ = b.sshConn.Close()
	}
}

func bridgeText(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func intList(v any) []int {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []int
	for _, x := range arr {
		if f, ok := x.(float64); ok && f > 0 && f <= 65535 {
			out = append(out, int(f))
		}
	}
	return out
}

var (
	_ = control.Credentials{}
	_ = cmp.Or[string]
)
