// Package docker is the device provider that runs every session as Docker
// containers (redroid, the device agent and an optional sing-box VPN sidecar)
// on one Docker host. Session state lives in container labels; mutable fields
// (last activity, swapped artifact ref, changed device specs and maintenance
// holds) are kept in an optional state file. Persistent devices keep their
// /data in a named volume that outlives their runs.
package docker

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/hostinfo"
	"github.com/holtdroid/holtdroid/secrets"
	"github.com/holtdroid/holtdroid/session"
	"github.com/holtdroid/holtdroid/vpn"
)

const (
	managedByValue = "holtdroid-provider-docker"

	labelManagedBy   = "holtdroid.managed-by"
	labelSession     = "holtdroid.session"
	labelRole        = "holtdroid.role"
	labelSlot        = "holtdroid.slot"
	labelOwner       = "holtdroid.owner"
	labelPackage     = "holtdroid.package"
	labelArtifactRef = "holtdroid.artifact-ref"
	labelLocation    = "holtdroid.location"
	labelScreen      = "holtdroid.screen"
	labelRefreshRate = "holtdroid.refresh-rate"
	labelAndroid     = "holtdroid.android"
	labelAppData     = "holtdroid.app-data"
	labelWebView     = "holtdroid.webview"
	labelSaveAppData = "holtdroid.save-app-data"
	labelCreatedAt   = "holtdroid.created-at"
	labelAgentPort   = "holtdroid.agent-port"
	labelTunnelPort  = "holtdroid.tunnel-port"

	pullIfNotPresent = "IfNotPresent"
	pullAlways       = "Always"
	pullNever        = "Never"
)

type Resources struct {
	Limits map[string]string
}

type Config struct {
	Listen string
	// Host is the Docker Engine endpoint (unix:///var/run/docker.sock,
	// tcp://..., http://...). Empty uses DOCKER_HOST or the default socket.
	Host string
	// Network is the Docker bridge network shared with the api and
	// ssh-gateway. Empty auto-detects the provider container's own network.
	Network string
	// HostName names this Docker host on the Inventory page and prefixes its
	// slot IDs. Empty uses Docker's daemon name.
	HostName string
	Slots    int
	// Names are optional labels shown for slots 1..N instead of their IDs.
	Names            []string
	Image            string
	ImagePullPolicy  string
	AgentPort        int
	TunnelPort       int
	Redroid          session.Redroid
	Resources        Resources
	AgentResources   Resources
	VPN              vpn.Config
	SessionTelemetry session.Telemetry
	// StateFile persists maintenance holds, lastActivity and swapped
	// artifactRefs across restarts. Empty keeps them in memory.
	StateFile string
	// HostCgroup is the host's cgroup v2 mount passed read-only into agent
	// containers so device load metrics work; empty disables it.
	HostCgroup string
	Snapshots  SnapshotLimits
	// PublicURL is the provider's own URL as the api reaches it. When set,
	// sessions report their agents under PublicURL/agents/{id} and their
	// tunnel endpoints under PublicURL/tunnels/{id}, served by AgentHandler,
	// instead of container addresses.
	PublicURL string
	// Token, when set, is the bearer token every request to Listen needs.
	Token secrets.Ref
	TLS   TLSConfig
	// Relay serves the session agents the api's internal endpoints over a
	// connection the api opens to /v1/relay.
	Relay RelayConfig
}

// TLSConfig turns HTTPS on for Listen.
type TLSConfig struct {
	CertFile string
	KeyFile  string
}

type RelayConfig struct {
	// Listen is where agents reach the relay, on the shared network; the
	// api's providers[].internalURL names it.
	Listen string
}

// SnapshotLimits guard the Docker host's disk. A snapshot or an import that
// would leave its volume's filesystem with less than the larger of MinFree
// and MinFreePercent free is refused with contract.ErrNoSpace; MaxImport
// caps an imported snapshot's size (contract.ErrTooLarge). Sizes are
// quantities such as 5Gi; empty or zero turns a check off.
type SnapshotLimits struct {
	MinFree        string
	MinFreePercent int
	MaxImport      string
}

func (l SnapshotLimits) parse() (minFree, maxImport int64, err error) {
	q := func(field, v string) (int64, error) {
		if v == "" {
			return 0, nil
		}
		n, err := resource.ParseQuantity(v)
		if err != nil || n.Sign() < 0 {
			return 0, fmt.Errorf("snapshots.%s %q is not a size", field, v)
		}
		return n.Value(), nil
	}
	if minFree, err = q("minFree", l.MinFree); err != nil {
		return 0, 0, err
	}
	if maxImport, err = q("maxImport", l.MaxImport); err != nil {
		return 0, 0, err
	}
	if l.MinFreePercent < 0 || l.MinFreePercent > 100 {
		return 0, 0, fmt.Errorf("snapshots.minFreePercent %d is not a percentage", l.MinFreePercent)
	}
	return minFree, maxImport, nil
}

func DefaultConfig() Config {
	return Config{
		Listen:          ":8080",
		Slots:           2,
		Image:           session.DefaultAgentImage,
		ImagePullPolicy: pullIfNotPresent,
		AgentPort:       session.DefaultAgentPort,
		TunnelPort:      session.DefaultTunnelPort,
		Redroid:         session.DefaultRedroid(),
		Resources:       Resources{Limits: map[string]string{"memory": "3Gi"}},
		AgentResources:  Resources{Limits: map[string]string{"memory": "1Gi"}},
		VPN:             vpn.DefaultConfig(),
		HostCgroup:      "/sys/fs/cgroup",
		Snapshots:       SnapshotLimits{MinFree: "5Gi", MinFreePercent: 10, MaxImport: "64Gi"},
	}
}

func (c Config) Validate() error {
	var errs []error
	if c.Slots <= 0 {
		errs = append(errs, errors.New("slots must be positive"))
	}
	if c.Image == "" {
		errs = append(errs, errors.New("image is required"))
	}
	if err := c.Redroid.Validate(); err != nil {
		errs = append(errs, err)
	}
	if c.AgentPort <= 0 || c.AgentPort > 65535 {
		errs = append(errs, fmt.Errorf("agentPort %d is not a port", c.AgentPort))
	}
	if c.TunnelPort <= 0 || c.TunnelPort > 65535 || c.TunnelPort == c.AgentPort {
		errs = append(errs, fmt.Errorf("tunnelPort %d is not a port other than agentPort", c.TunnelPort))
	}
	if p := c.SessionTelemetry.MetricsPort; p < 0 || p > 65535 || (p != 0 && (p == c.AgentPort || p == c.TunnelPort)) {
		errs = append(errs, fmt.Errorf("sessionTelemetry.metricsPort %d is not a free port", p))
	}
	switch c.ImagePullPolicy {
	case pullAlways, pullIfNotPresent, pullNever:
	default:
		errs = append(errs, fmt.Errorf("imagePullPolicy %q must be Always, IfNotPresent or Never", c.ImagePullPolicy))
	}
	if mem, _, swap, err := c.Resources.parse(); err != nil {
		errs = append(errs, fmt.Errorf("resources: %w", err))
	} else if swap > 0 && mem == 0 {
		errs = append(errs, errors.New("resources: limits.swap needs limits.memory, since Docker limits swap only together with memory"))
	}
	if _, _, swap, err := c.AgentResources.parse(); err != nil {
		errs = append(errs, fmt.Errorf("agentResources: %w", err))
	} else if swap > 0 {
		errs = append(errs, errors.New("agentResources: limits.swap applies to the Android container only; set it under resources"))
	}
	seen := map[string]bool{}
	for _, n := range c.Names {
		if n != "" && seen[n] {
			errs = append(errs, fmt.Errorf("names: duplicate name %q", n))
		}
		seen[n] = true
	}
	if err := c.VPN.Validate(); err != nil {
		errs = append(errs, err)
	}
	if _, _, err := c.Snapshots.parse(); err != nil {
		errs = append(errs, err)
	}
	if c.PublicURL != "" {
		if u, err := url.Parse(c.PublicURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, errors.New("publicURL must be an absolute http(s) URL"))
		}
	}
	if (c.TLS.CertFile == "") != (c.TLS.KeyFile == "") {
		errs = append(errs, errors.New("tls.certFile and tls.keyFile go together"))
	}
	if c.Relay.Listen != "" && c.Token.IsZero() {
		errs = append(errs, errors.New("relay needs a token"))
	}
	return errors.Join(errs...)
}

func memorySwap(mem, swap int64) int64 {
	if mem == 0 {
		return 0
	}
	return mem + swap
}

func (r Resources) parse() (memBytes, nanoCPUs, swapBytes int64, err error) {
	for k, v := range r.Limits {
		q, err := resource.ParseQuantity(v)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("limits.%s: %w", k, err)
		}
		switch k {
		case "memory":
			memBytes = q.Value()
		case "cpu":
			nanoCPUs = q.MilliValue() * 1_000_000
		case "swap":
			if q.Sign() < 0 {
				return 0, 0, 0, fmt.Errorf("limits.swap %q is negative", v)
			}
			swapBytes = q.Value()
		default:
			return 0, 0, 0, fmt.Errorf("limits.%s: unsupported resource (use memory, cpu or swap)", k)
		}
	}
	return memBytes, nanoCPUs, swapBytes, nil
}

type pendingSession struct {
	session contract.Session
	device  string
	cancel  context.CancelFunc
}

// launch is what a run of a persistent device changes about a session.
type launch struct {
	device    string
	volume    string
	mem, cpu  int64
	swap      *int64
	dataLimit int64
}

type Provider struct {
	cfg         Config
	engine      Engine
	secrets     vpn.Secrets
	now         func() time.Time
	agents      *http.Client
	root        fs.FS
	log         *slog.Logger
	binderMajor func() (int64, error)
	seccompOpt  func() (string, error)

	network  string
	hostName string
	arch     string
	memLimit int64
	swap     int64
	cpuLimit int64
	agMem    int64
	agCPU    int64

	mu      sync.Mutex
	state   persistedState
	pending map[string]*pendingSession
	direct  map[string]directAddr

	devMu    sync.Mutex
	devLocks map[string]*deviceLock
	reserved int64
}

type Option func(*Provider)

func WithClock(now func() time.Time) Option { return func(p *Provider) { p.now = now } }
func WithRoot(root fs.FS) Option            { return func(p *Provider) { p.root = root } }
func WithHTTPClient(hc *http.Client) Option { return func(p *Provider) { p.agents = hc } }
func WithLogger(log *slog.Logger) Option    { return func(p *Provider) { p.log = log } }
func WithBinderMajor(fn func() (int64, error)) Option {
	return func(p *Provider) { p.binderMajor = fn }
}

func defaultBinderMajor() (int64, error) {
	f, err := os.Open("/proc/devices")
	if err != nil {
		return 0, fmt.Errorf("open /proc/devices: %w", err)
	}
	defer f.Close()
	return session.CharMajor(f, "binder")
}

func defaultSeccompOpt() (string, error) {
	sp, err := session.AndroidSeccomp("MKNOD")
	if err != nil || sp == nil {
		return "", err
	}
	b, err := json.Marshal(sp)
	if err != nil {
		return "", err
	}
	return "seccomp=" + string(b), nil
}

// New constructs a Docker provider after verifying its config and discovering
// the host name and bridge network when left empty.
func New(ctx context.Context, cfg Config, engine Engine, sec vpn.Secrets, opts ...Option) (*Provider, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg.Redroid = cfg.Redroid.Normalize()
	mem, cpu, swap, _ := cfg.Resources.parse()
	agMem, agCPU, _, _ := cfg.AgentResources.parse()
	st, err := loadState(cfg.StateFile)
	if err != nil {
		return nil, err
	}

	p := &Provider{
		cfg:         cfg,
		engine:      engine,
		secrets:     sec,
		now:         time.Now,
		agents:      &http.Client{Timeout: 2 * time.Second},
		root:        os.DirFS("/"),
		log:         slog.Default(),
		binderMajor: defaultBinderMajor,
		seccompOpt:  defaultSeccompOpt,
		network:     cfg.Network,
		hostName:    cfg.HostName,
		memLimit:    mem,
		swap:        swap,
		cpuLimit:    cpu,
		agMem:       agMem,
		agCPU:       agCPU,
		state:       st,
		pending:     map[string]*pendingSession{},
		direct:      map[string]directAddr{},
		devLocks:    map[string]*deviceLock{},
	}
	for _, opt := range opts {
		opt(p)
	}

	info, err := engine.Info(ctx)
	if err != nil {
		return nil, fmt.Errorf("docker info: %w", err)
	}
	p.arch = info.Architecture
	p.warnSwap(info)
	if p.hostName == "" {
		if info.Name != "" {
			p.hostName = info.Name
		} else if h, err := os.Hostname(); err == nil && h != "" {
			p.hostName = h
		} else {
			p.hostName = "docker"
		}
	}
	if p.network == "" {
		p.network = p.detectNetwork(ctx)
	}
	if _, err := engine.InspectNetwork(ctx, p.network); err != nil {
		return nil, fmt.Errorf("docker network %q: %w", p.network, err)
	}
	return p, nil
}

func (p *Provider) warnSwap(info DaemonInfo) {
	if !info.SwapLimit {
		p.log.Warn("the Docker daemon can't limit swap on this kernel, so Docker ignores resources.limits.swap and devices' resources.swap, and Android containers may use the host's swap without a limit; use cgroup v2 or boot with swapaccount=1", "swap", p.swap)
	}
	if p.swap <= 0 {
		return
	}
	if h := hostinfo.Read(p.root); h.MemoryTotal > 0 && h.SwapTotal == 0 {
		p.log.Warn("resources.limits.swap is set but the host has no swap, so the Android container can't swap; add swap, best zram", "swap", p.swap)
	}
}

// detectNetwork inspects the provider's own container (when running inside
// Docker Compose) so sessions join the same bridge network as the api.
func (p *Provider) detectNetwork(ctx context.Context) string {
	host, err := os.Hostname()
	if err == nil && host != "" {
		if ci, err := p.engine.InspectContainer(ctx, host); err == nil {
			names := slices.Sorted(maps.Keys(ci.NetworkSettings.Networks))
			for _, name := range names {
				if name != "" && name != "bridge" && name != "host" && name != "none" {
					return name
				}
			}
		}
	}
	return "bridge"
}

func (p *Provider) Capabilities(context.Context) (contract.Capabilities, error) {
	c := session.CapabilitiesForArch(p.cfg.VPN, p.cfg.Redroid, p.arch)
	c.Devices = true
	return c, nil
}

func (p *Provider) slotID(i int) string { return p.hostName + "-" + strconv.Itoa(i) }

func (p *Provider) slotLabel(i int) string {
	if i >= 1 && i <= len(p.cfg.Names) && p.cfg.Names[i-1] != "" {
		return p.cfg.Names[i-1]
	}
	return p.slotID(i)
}

func (p *Provider) slotLabelOf(slot string) string {
	if i, err := strconv.Atoi(strings.TrimPrefix(slot, p.hostName+"-")); err == nil && i >= 1 && i <= p.cfg.Slots {
		return p.slotLabel(i)
	}
	return slot
}

func (p *Provider) validSlot(slot string) bool {
	i, err := strconv.Atoi(strings.TrimPrefix(slot, p.hostName+"-"))
	return err == nil && i >= 1 && i <= p.cfg.Slots && p.slotID(i) == slot
}

type containerGroup struct {
	id      string
	android *ContainerSummary
	agent   *ContainerSummary
	vpn     *ContainerSummary
}

func (p *Provider) listGroups(ctx context.Context) (map[string]*containerGroup, error) {
	containers, err := p.engine.ListContainers(ctx, map[string]string{labelManagedBy: managedByValue})
	if err != nil {
		return nil, fmt.Errorf("list session containers: %w", err)
	}
	groups := map[string]*containerGroup{}
	for i := range containers {
		c := containers[i]
		id := c.Labels[labelSession]
		if id == "" {
			continue
		}
		g := groups[id]
		if g == nil {
			g = &containerGroup{id: id}
			groups[id] = g
		}
		switch c.Labels[labelRole] {
		case session.ContainerAndroid:
			g.android = &c
		case session.ContainerAgent:
			g.agent = &c
		case session.ContainerVPN:
			g.vpn = &c
		}
	}
	return groups, nil
}

func (g *containerGroup) labels() map[string]string {
	if g.agent != nil {
		return g.agent.Labels
	}
	if g.android != nil {
		return g.android.Labels
	}
	if g.vpn != nil {
		return g.vpn.Labels
	}
	return nil
}

func (g *containerGroup) ip(network string) string {
	for _, c := range []*ContainerSummary{g.vpn, g.android, g.agent} {
		if c == nil {
			continue
		}
		if ep, ok := c.NetworkSettings.Networks[network]; ok && ep.IPAddress != "" {
			return ep.IPAddress
		}
		for _, ep := range c.NetworkSettings.Networks {
			if ep.IPAddress != "" {
				return ep.IPAddress
			}
		}
	}
	return ""
}

func (p *Provider) capacityLocked(ctx context.Context) (contract.Capacity, map[string]*containerGroup, error) {
	groups, err := p.listGroups(ctx)
	if err != nil {
		return contract.Capacity{}, nil, err
	}
	busy := map[string]bool{}
	for _, g := range groups {
		if slot := g.labels()[labelSlot]; slot != "" {
			busy[slot] = true
		}
	}
	for _, ps := range p.pending {
		busy[ps.session.Slot] = true
	}
	c := contract.Capacity{Slots: make([]contract.Slot, 0, p.cfg.Slots)}
	for i := 1; i <= p.cfg.Slots; i++ {
		id := p.slotID(i)
		state := contract.SlotFree
		if busy[id] {
			state = contract.SlotBusy
		}
		c.Slots = append(c.Slots, contract.Slot{ID: id, Label: p.slotLabel(i), Group: p.hostName, State: state})
	}
	p.state.Maintenance.Apply(&c)
	return c, groups, nil
}

func (p *Provider) Capacity(ctx context.Context) (contract.Capacity, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c, _, err := p.capacityLocked(ctx)
	return c, err
}

func (p *Provider) List(ctx context.Context) ([]contract.Session, error) {
	groups, err := p.listGroups(ctx)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	raw := make([]contract.Session, 0, len(groups)+len(p.pending))
	seen := map[string]bool{}
	for id, ps := range p.pending {
		s := ps.session
		if meta, ok := p.state.Sessions[id]; ok {
			if !meta.LastActivity.IsZero() {
				s.LastActivity = meta.LastActivity
			}
			if meta.ArtifactRef != "" {
				s.ArtifactRef = meta.ArtifactRef
			}
		}
		raw = append(raw, s)
		seen[id] = true
	}
	for id, g := range groups {
		if seen[id] {
			continue
		}
		raw = append(raw, p.groupSessionLocked(g))
		seen[id] = true
	}
	for id := range p.direct {
		if !seen[id] {
			delete(p.direct, id)
		}
	}
	pruned := false
	for id := range p.state.Sessions {
		if !seen[id] {
			delete(p.state.Sessions, id)
			pruned = true
		}
	}
	if pruned {
		_ = saveState(p.cfg.StateFile, p.state)
	}
	p.mu.Unlock()

	out := make([]contract.Session, len(raw))
	var wg sync.WaitGroup
	for i, s := range raw {
		wg.Go(func() { out[i] = p.enrich(ctx, s) })
	}
	wg.Wait()
	slices.SortFunc(out, func(a, b contract.Session) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (p *Provider) Get(ctx context.Context, id string) (contract.Session, error) {
	p.mu.Lock()
	if ps, ok := p.pending[id]; ok {
		s := ps.session
		if meta, ok := p.state.Sessions[id]; ok {
			if !meta.LastActivity.IsZero() {
				s.LastActivity = meta.LastActivity
			}
			if meta.ArtifactRef != "" {
				s.ArtifactRef = meta.ArtifactRef
			}
		}
		p.mu.Unlock()
		return s, nil
	}
	p.mu.Unlock()

	g, err := p.sessionGroup(ctx, id)
	if err != nil {
		return contract.Session{}, err
	}
	p.mu.Lock()
	s := p.groupSessionLocked(g)
	p.mu.Unlock()
	return p.enrich(ctx, s), nil
}

func (p *Provider) sessionGroup(ctx context.Context, id string) (*containerGroup, error) {
	containers, err := p.engine.ListContainers(ctx, map[string]string{
		labelManagedBy: managedByValue,
		labelSession:   id,
	})
	if err != nil {
		return nil, fmt.Errorf("list session %s: %w", id, err)
	}
	if len(containers) == 0 {
		return nil, fmt.Errorf("%w: session %s", contract.ErrNotFound, id)
	}
	g := &containerGroup{id: id}
	for i := range containers {
		c := containers[i]
		switch c.Labels[labelRole] {
		case session.ContainerAndroid:
			g.android = &c
		case session.ContainerAgent:
			g.agent = &c
		case session.ContainerVPN:
			g.vpn = &c
		}
	}
	return g, nil
}

func (p *Provider) groupSessionLocked(g *containerGroup) contract.Session {
	l := g.labels()
	created := parseTime(l[labelCreatedAt], p.now())
	state, reason, detail := groupState(g)

	agentPort := parsePort(l[labelAgentPort], p.cfg.AgentPort)
	tunnelPort := parsePort(l[labelTunnelPort], p.cfg.TunnelPort)
	agentURL, tunnelURL := "", ""
	if ip := g.ip(p.network); ip != "" {
		agentURL = "http://" + net.JoinHostPort(ip, strconv.Itoa(agentPort))
		tunnelURL = "http://" + net.JoinHostPort(ip, strconv.Itoa(tunnelPort))
		if p.cfg.PublicURL != "" {
			p.direct[g.id] = directAddr{agent: agentURL, tunnel: tunnelURL}
			base := strings.TrimRight(p.cfg.PublicURL, "/")
			agentURL, tunnelURL = base+"/agents/"+g.id, base+"/tunnels/"+g.id
		}
	}

	s := contract.Session{
		ID:           g.id,
		Slot:         l[labelSlot],
		SlotLabel:    p.slotLabelOf(l[labelSlot]),
		Owner:        l[labelOwner],
		Package:      l[labelPackage],
		ArtifactRef:  l[labelArtifactRef],
		Location:     l[labelLocation],
		AppData:      contract.AppDataKind(l[labelAppData]),
		WebView:      l[labelWebView],
		SaveAppData:  l[labelSaveAppData] == "true",
		State:        state,
		Reason:       reason,
		Detail:       detail,
		Capabilities: session.SlotCapabilitiesForArch(p.cfg.Redroid, l[labelScreen], l[labelRefreshRate], l[labelAndroid], p.arch),
		AgentURL:     agentURL,
		TunnelURL:    tunnelURL,
		CreatedAt:    created,
		LastActivity: created,
	}
	if meta, ok := p.state.Sessions[g.id]; ok {
		if !meta.LastActivity.IsZero() {
			s.LastActivity = meta.LastActivity
		}
		if meta.ArtifactRef != "" {
			s.ArtifactRef = meta.ArtifactRef
		}
	}
	return s
}

func groupState(g *containerGroup) (contract.SessionState, string, string) {
	for _, entry := range []struct {
		role string
		c    *ContainerSummary
	}{
		{session.ContainerAndroid, g.android},
		{session.ContainerAgent, g.agent},
	} {
		if entry.c == nil {
			continue
		}
		if entry.c.State == "exited" || entry.c.State == "dead" {
			return contract.StateFailed, fmt.Sprintf("%s %s", entry.role, cmp.Or(entry.c.Status, entry.c.State)), ""
		}
	}
	if g.android != nil && g.agent != nil && g.android.State == "running" && g.agent.State == "running" {
		return contract.StateBooting, "", ""
	}
	return contract.StateProvisioning, "", "Starting the device containers"
}

// enrich polls the agent's /v1/state while containers are running so booting,
// installing, restoring, instrumenting, ready and post-boot failures show up.
func (p *Provider) enrich(ctx context.Context, s contract.Session) contract.Session {
	if s.State != contract.StateBooting || s.AgentURL == "" {
		return s
	}
	ev, err := contract.NewAgentClient(p.agentAddr(s), p.agents).Status(ctx)
	if err != nil || ev.State == "" {
		return s
	}
	s.State = ev.State
	if ev.State == contract.StateFailed {
		s.Reason = cmp.Or(ev.Reason, ev.Detail)
	}
	if ev.Detail != "" && ev.State != contract.StateReady {
		s.Detail = ev.Detail
	}
	return s
}

func (p *Provider) Create(ctx context.Context, req contract.CreateSession) (contract.Session, error) {
	return p.create(ctx, req, launch{})
}

func (p *Provider) create(ctx context.Context, req contract.CreateSession, run launch) (contract.Session, error) {
	var location string
	var vpnConfig []byte
	switch {
	case p.cfg.VPN.Enabled():
		location = cmp.Or(req.Location, p.cfg.VPN.DefaultFor(req.Package, req.Label))
		var err error
		if vpnConfig, err = p.cfg.VPN.Render(ctx, p.secrets, location); err != nil {
			return contract.Session{}, err
		}
	case req.Location != "":
		return contract.Session{}, fmt.Errorf("%w: unknown location %q", contract.ErrInvalid, req.Location)
	}
	screen, err := p.cfg.Redroid.Screen(req.Screen)
	if err != nil {
		return contract.Session{}, err
	}
	version, androidImage, err := p.cfg.Redroid.Image(req.Android)
	if err != nil {
		return contract.Session{}, err
	}
	refresh, err := p.cfg.Redroid.RefreshRate(req.RefreshRate)
	if err != nil {
		return contract.Session{}, err
	}
	dev := session.Device{Screen: screen, RefreshRate: refresh, Version: version, Image: androidImage, Location: location}

	var binderMajor int64
	if !p.cfg.Redroid.Privileged {
		binderMajor, err = p.binderMajor()
		if err != nil {
			return contract.Session{}, err
		}
	}

	p.mu.Lock()
	c, _, err := p.capacityLocked(ctx)
	if err != nil {
		p.mu.Unlock()
		return contract.Session{}, err
	}
	slotIdx, err := c.Pick(req.Slot)
	if err != nil {
		p.mu.Unlock()
		return contract.Session{}, err
	}
	slot := c.Slots[slotIdx]
	id := session.RandomID()
	now := p.now().UTC()
	base := contract.Session{
		ID:           id,
		Slot:         slot.ID,
		SlotLabel:    slot.Label,
		Owner:        req.Owner,
		Package:      req.Package,
		ArtifactRef:  req.ArtifactRef,
		Location:     location,
		WebView:      webviewVersion(req.WebView),
		SaveAppData:  req.SaveAppData,
		State:        contract.StateProvisioning,
		Detail:       "Starting the device containers",
		Capabilities: session.SlotCapabilitiesForArch(p.cfg.Redroid, screen.ID, strconv.Itoa(refresh), version, p.arch),
		CreatedAt:    now,
		LastActivity: now,
	}
	if req.AppData != nil {
		base.AppData = req.AppData.Kind()
	}

	toPull, err := p.imagesToPull(ctx, dev.Image)
	if err != nil {
		p.mu.Unlock()
		return contract.Session{}, err
	}

	if len(toPull) > 0 {
		pullCtx, cancel := context.WithCancel(context.Background())
		base.Detail = "Pulling image " + toPull[0]
		p.pending[id] = &pendingSession{session: base, device: run.device, cancel: cancel}
		p.mu.Unlock()

		go p.provisionAsync(pullCtx, id, slot.ID, req, run, dev, vpnConfig, binderMajor, now, toPull)
		return base, nil
	}

	// Reserve the slot while creating containers so concurrent Creates cannot
	// claim it.
	p.pending[id] = &pendingSession{session: base, device: run.device}
	p.mu.Unlock()

	if err := p.startContainers(ctx, id, slot.ID, req, run, dev, vpnConfig, binderMajor, now); err != nil {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
		p.removeSessionResources(context.WithoutCancel(ctx), id)
		return contract.Session{}, err
	}

	p.mu.Lock()
	_, stillReserved := p.pending[id]
	delete(p.pending, id)
	p.mu.Unlock()
	if !stillReserved {
		p.removeSessionResources(context.WithoutCancel(ctx), id)
		return contract.Session{}, fmt.Errorf("%w: session %s was deleted while starting", contract.ErrNotFound, id)
	}

	if g, err := p.sessionGroup(ctx, id); err == nil {
		p.mu.Lock()
		s := p.groupSessionLocked(g)
		p.mu.Unlock()
		return s, nil
	}
	return base, nil
}

func (p *Provider) imagesToPull(ctx context.Context, androidImage string) ([]string, error) {
	if p.cfg.ImagePullPolicy == pullNever {
		return nil, nil
	}
	refs := []string{androidImage, p.cfg.Image}
	if p.cfg.VPN.Enabled() {
		refs = append(refs, p.cfg.VPN.Image)
	}
	if p.cfg.ImagePullPolicy == pullAlways {
		return refs, nil
	}
	var missing []string
	for _, ref := range refs {
		ok, err := p.engine.ImageExists(ctx, ref)
		if err != nil {
			return nil, fmt.Errorf("check image %s: %w", ref, err)
		}
		if !ok {
			missing = append(missing, ref)
		}
	}
	return missing, nil
}

func (p *Provider) provisionAsync(ctx context.Context, id, slot string, req contract.CreateSession, run launch, dev session.Device, vpnConfig []byte, binderMajor int64, now time.Time, toPull []string) {
	for _, ref := range toPull {
		p.mu.Lock()
		ps, ok := p.pending[id]
		if !ok || ctx.Err() != nil {
			p.mu.Unlock()
			return
		}
		ps.session.Detail = "Pulling image " + ref
		p.mu.Unlock()

		if err := p.engine.PullImage(ctx, ref); err != nil {
			p.failPending(id, ctx, err)
			return
		}
	}

	p.mu.Lock()
	ps, ok := p.pending[id]
	if !ok || ctx.Err() != nil {
		p.mu.Unlock()
		return
	}
	ps.session.Detail = "Starting the device containers"
	p.mu.Unlock()

	if err := p.startContainers(ctx, id, slot, req, run, dev, vpnConfig, binderMajor, now); err != nil {
		p.removeSessionResources(context.WithoutCancel(ctx), id)
		p.failPending(id, ctx, err)
		return
	}

	p.mu.Lock()
	_, stillPresent := p.pending[id]
	delete(p.pending, id)
	p.mu.Unlock()

	if !stillPresent || ctx.Err() != nil {
		p.removeSessionResources(context.Background(), id)
	}
}

func (p *Provider) failPending(id string, ctx context.Context, err error) {
	if ctx.Err() != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if ps, ok := p.pending[id]; ok {
		ps.session.State = contract.StateFailed
		ps.session.Reason = err.Error()
		ps.session.Detail = ""
	}
}

func (p *Provider) sessionLabels(id, slot, role string, req contract.CreateSession, run launch, dev session.Device, now time.Time) map[string]string {
	l := map[string]string{
		labelManagedBy:   managedByValue,
		labelSession:     id,
		labelRole:        role,
		labelSlot:        slot,
		labelOwner:       req.Owner,
		labelPackage:     req.Package,
		labelArtifactRef: req.ArtifactRef,
		labelLocation:    dev.Location,
		labelScreen:      dev.Screen.ID,
		labelRefreshRate: strconv.Itoa(dev.RefreshRate),
		labelAndroid:     dev.Version,
		labelCreatedAt:   now.UTC().Format(time.RFC3339Nano),
		labelAgentPort:   strconv.Itoa(p.cfg.AgentPort),
		labelTunnelPort:  strconv.Itoa(p.cfg.TunnelPort),
	}
	if req.AppData != nil {
		l[labelAppData] = string(req.AppData.Kind())
	}
	if req.WebView != nil {
		l[labelWebView] = req.WebView.Version
	}
	if req.SaveAppData {
		l[labelSaveAppData] = "true"
	}
	if run.device != "" {
		l[labelDevice] = run.device
	}
	return l
}

func (p *Provider) startContainers(ctx context.Context, id, slot string, req contract.CreateSession, run launch, dev session.Device, vpnConfig []byte, binderMajor int64, now time.Time) error {
	prefix := "holtdroid-session-" + id
	if run.volume == "" {
		run.volume = "holtdroid-data-" + id
		volLabels := map[string]string{labelManagedBy: managedByValue, labelSession: id}
		if err := p.engine.CreateVolume(ctx, run.volume, volLabels); err != nil {
			return fmt.Errorf("create data volume: %w", err)
		}
	}
	if run.mem == 0 {
		run.mem = p.memLimit
	}
	if run.cpu == 0 {
		run.cpu = p.cpuLimit
	}

	netOwnerID := ""
	if p.cfg.VPN.Enabled() {
		vpnSpec := ContainerCreate{
			Image:  p.cfg.VPN.Image,
			Cmd:    []string{"run", "-c", "/etc/sing-box/" + session.VPNConfigKey},
			Labels: p.sessionLabels(id, slot, session.ContainerVPN, req, run, dev, now),
			HostConfig: HostConfig{
				NetworkMode:   p.network,
				CapAdd:        []string{"NET_ADMIN"},
				Devices:       []DeviceMapping{{PathOnHost: "/dev/net/tun", PathInContainer: "/dev/net/tun", CgroupPermissions: "rwm"}},
				RestartPolicy: RestartPolicy{Name: "no"},
			},
			NetworkingConfig: &NetworkingConfig{EndpointsConfig: map[string]EndpointConfig{p.network: {}}},
		}
		vpnID, err := p.engine.CreateContainer(ctx, prefix+"-vpn", vpnSpec)
		if err != nil {
			return fmt.Errorf("create vpn container: %w", err)
		}
		archive, err := singleFileTar("sing-box/"+session.VPNConfigKey, vpnConfig, 0o600)
		if err != nil {
			return fmt.Errorf("pack vpn config: %w", err)
		}
		if err := p.engine.PutArchive(ctx, vpnID, "/etc", archive); err != nil {
			return fmt.Errorf("copy vpn config: %w", err)
		}
		if err := p.engine.StartContainer(ctx, vpnID); err != nil {
			return fmt.Errorf("start vpn container: %w", err)
		}
		netOwnerID = vpnID
	}

	androidID, err := p.createAndStartAndroid(ctx, prefix+"-android", run, netOwnerID, binderMajor, id, slot, req, dev, now)
	if err != nil {
		return err
	}
	if netOwnerID == "" {
		netOwnerID = androidID
	}

	hostCgroupTarget := ""
	if p.cfg.HostCgroup != "" {
		hostCgroupTarget = session.HostCgroup
	}
	rawEnv := session.AgentEnv(session.Options{
		AgentPort:  p.cfg.AgentPort,
		TunnelPort: p.cfg.TunnelPort,
		Redroid:    p.cfg.Redroid,
		VPN:        p.cfg.VPN,
		Telemetry:  p.cfg.SessionTelemetry,
		HostCgroup: hostCgroupTarget,
	}, id, slot, req, dev, now)
	env := make([]string, 0, len(rawEnv)+2)
	for _, e := range rawEnv {
		if run.dataLimit > 0 && e.Name == "HOLTDROID_DATALIMIT" {
			continue
		}
		env = append(env, e.Name+"="+e.Value)
	}
	if run.dataLimit > 0 {
		env = append(env, "HOLTDROID_DATALIMIT="+strconv.FormatInt(run.dataLimit, 10))
	}
	if hostCgroupTarget != "" {
		env = append(env, "HOLTDROID_CONTAINERID="+androidID)
	}

	agentHost := HostConfig{
		NetworkMode:   "container:" + netOwnerID,
		CapDrop:       []string{"ALL"},
		SecurityOpt:   []string{"no-new-privileges:true"},
		Memory:        p.agMem,
		MemorySwap:    p.agMem,
		NanoCPUs:      p.agCPU,
		RestartPolicy: RestartPolicy{Name: "no"},
	}
	if p.cfg.VPN.Enabled() {
		agentHost.CapAdd = []string{"NET_ADMIN"}
	}
	if p.cfg.HostCgroup != "" {
		agentHost.Mounts = []Mount{{Type: "bind", Source: p.cfg.HostCgroup, Target: session.HostCgroup, ReadOnly: true}}
	}
	agentSpec := ContainerCreate{
		Image:      p.cfg.Image,
		Env:        env,
		Labels:     p.sessionLabels(id, slot, session.ContainerAgent, req, run, dev, now),
		HostConfig: agentHost,
	}
	agentID, err := p.engine.CreateContainer(ctx, prefix+"-agent", agentSpec)
	if err != nil {
		return fmt.Errorf("create agent container: %w", err)
	}
	if err := p.engine.StartContainer(ctx, agentID); err != nil {
		return fmt.Errorf("start agent container: %w", err)
	}
	return nil
}

func (p *Provider) createAndStartAndroid(ctx context.Context, name string, run launch, netOwnerID string, binderMajor int64, id, slot string, req contract.CreateSession, dev session.Device, now time.Time) (string, error) {
	redroid := p.cfg.Redroid
	start := func(r session.Redroid, heap bool) (string, error) {
		androidHost, err := p.androidHostConfig(r, run, netOwnerID, binderMajor, heap)
		if err != nil {
			return "", err
		}
		androidSpec := ContainerCreate{
			Image:      dev.Image,
			Cmd:        r.BootArgs(dev.Screen, dev.RefreshRate),
			Labels:     p.sessionLabels(id, slot, session.ContainerAndroid, req, run, dev, now),
			HostConfig: androidHost,
		}
		if netOwnerID == "" {
			androidSpec.NetworkingConfig = &NetworkingConfig{EndpointsConfig: map[string]EndpointConfig{p.network: {}}}
		}
		androidID, err := p.engine.CreateContainer(ctx, name, androidSpec)
		if err != nil {
			return "", fmt.Errorf("create android container: %w", err)
		}
		if err := p.engine.StartContainer(ctx, androidID); err != nil {
			_ = p.engine.RemoveContainer(context.WithoutCancel(ctx), androidID, true, true)
			return "", fmt.Errorf("start android container: %w", err)
		}
		return androidID, nil
	}
	androidID, err := start(redroid, redroid.GPU == "")
	if err != nil && redroid.GPU != "" && isMissingDevice(err, redroid.GPU) {
		p.log.Warn("GPU render node not found on Docker host; falling back to software rendering", "gpu", redroid.GPU)
		redroid.GPU = ""
		androidID, err = start(redroid, true)
	}
	if err != nil && redroid.GPU == "" && isMissingDevice(err, session.DMAHeap) {
		p.log.Warn("DMA-BUF heap not found on Docker host; the screen stream needs it with software rendering", "heap", session.DMAHeap)
		return start(redroid, false)
	}
	return androidID, err
}

func isMissingDevice(err error, dev string) bool {
	msg := err.Error()
	return strings.Contains(msg, dev) && strings.Contains(strings.ToLower(msg), "no such file or directory")
}

func (p *Provider) androidHostConfig(r session.Redroid, run launch, netOwnerID string, binderMajor int64, heap bool) (HostConfig, error) {
	hc := HostConfig{
		CgroupnsMode:  "private",
		Mounts:        []Mount{{Type: "volume", Source: run.volume, Target: "/data"}},
		Memory:        run.mem,
		MemorySwap:    memorySwap(run.mem, *cmp.Or(run.swap, &p.swap)),
		NanoCPUs:      run.cpu,
		RestartPolicy: RestartPolicy{Name: "no"},
	}
	if netOwnerID != "" {
		hc.NetworkMode = "container:" + netOwnerID
	} else {
		hc.NetworkMode = p.network
	}
	if r.Privileged {
		hc.Privileged = true
		return hc, nil
	}

	caps := append(slices.Clone(session.AndroidCapabilities), "MKNOD")
	secOpt := []string{"apparmor=unconfined"}
	if sc, err := p.seccompOpt(); err != nil {
		return HostConfig{}, fmt.Errorf("seccomp: %w", err)
	} else if sc != "" {
		secOpt = append(secOpt, sc)
	}
	devices := []DeviceMapping{
		{PathOnHost: "/dev/null", PathInContainer: "/dev/kmsg", CgroupPermissions: "rwm"},
		{PathOnHost: "/dev/fuse", PathInContainer: "/dev/fuse", CgroupPermissions: "rwm"},
		{PathOnHost: "/dev/net/tun", PathInContainer: "/dev/net/tun", CgroupPermissions: "rwm"},
		{PathOnHost: "/dev/loop-control", PathInContainer: "/dev/loop-control", CgroupPermissions: "rwm"},
	}
	if r.GPU != "" {
		devices = append(devices, DeviceMapping{
			PathOnHost:        r.GPU,
			PathInContainer:   r.GPU,
			CgroupPermissions: "rwm",
		})
	}
	if heap {
		devices = append(devices, DeviceMapping{PathOnHost: session.DMAHeap, PathInContainer: session.DMAHeap, CgroupPermissions: "rwm"})
	}
	hc.CapDrop = []string{"ALL"}
	hc.CapAdd = caps
	hc.SecurityOpt = secOpt
	hc.Devices = devices
	hc.DeviceCgroupRules = []string{
		"b 7:* rwm",
		fmt.Sprintf("c %d:* rwm", binderMajor),
	}
	return hc, nil
}

func (p *Provider) Delete(ctx context.Context, id string) error {
	p.mu.Lock()
	ps, isPending := p.pending[id]
	if isPending {
		delete(p.pending, id)
	}
	delete(p.state.Sessions, id)
	delete(p.direct, id)
	_ = saveState(p.cfg.StateFile, p.state)
	p.mu.Unlock()

	if isPending && ps.cancel != nil {
		ps.cancel()
	}

	containers, err := p.engine.ListContainers(ctx, map[string]string{
		labelManagedBy: managedByValue,
		labelSession:   id,
	})
	if err != nil {
		return fmt.Errorf("list session %s: %w", id, err)
	}
	if len(containers) == 0 && !isPending {
		return fmt.Errorf("%w: session %s", contract.ErrNotFound, id)
	}
	p.removeSessionResources(ctx, id)
	return nil
}

func (p *Provider) removeSessionResources(ctx context.Context, id string) {
	containers, err := p.engine.ListContainers(ctx, map[string]string{
		labelManagedBy: managedByValue,
		labelSession:   id,
	})
	if err == nil {
		// Remove agent first, then android, then vpn (network namespace owner).
		roleOrder := map[string]int{session.ContainerAgent: 0, session.ContainerAndroid: 1, session.ContainerVPN: 2}
		slices.SortFunc(containers, func(a, b ContainerSummary) int {
			return cmp.Compare(roleOrder[a.Labels[labelRole]], roleOrder[b.Labels[labelRole]])
		})
		for _, c := range containers {
			if err := p.engine.RemoveContainer(ctx, c.ID, true, true); err != nil {
				p.log.Warn("remove session container", "session", id, "container", c.ID, "err", err)
			}
		}
	}
	vols, err := p.engine.ListVolumes(ctx, map[string]string{
		labelManagedBy: managedByValue,
		labelSession:   id,
	})
	if err == nil {
		for _, v := range vols {
			if err := p.engine.RemoveVolume(ctx, v.Name, true); err != nil {
				p.log.Warn("remove session volume", "session", id, "volume", v.Name, "err", err)
			}
		}
	}
}

func (p *Provider) Touch(ctx context.Context, id string, at time.Time) error {
	p.mu.Lock()
	_, isPending := p.pending[id]
	p.mu.Unlock()
	if !isPending {
		if _, err := p.sessionGroup(ctx, id); err != nil {
			return err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	meta := p.state.Sessions[id]
	meta.LastActivity = at.UTC()
	p.state.Sessions[id] = meta
	return saveState(p.cfg.StateFile, p.state)
}

func (p *Provider) Install(ctx context.Context, id string, req contract.Install) (contract.Session, error) {
	s, err := p.Get(ctx, id)
	if err != nil {
		return contract.Session{}, err
	}
	if s.State != contract.StateReady || s.AgentURL == "" {
		return contract.Session{}, fmt.Errorf("%w: session %s is not ready", contract.ErrInvalid, id)
	}
	if err := contract.NewAgentClient(p.agentAddr(s), p.agents).Install(ctx, req); err != nil {
		return contract.Session{}, err
	}
	p.mu.Lock()
	meta := p.state.Sessions[id]
	meta.ArtifactRef = req.ArtifactRef
	p.state.Sessions[id] = meta
	err = saveState(p.cfg.StateFile, p.state)
	p.mu.Unlock()
	if err != nil {
		return contract.Session{}, fmt.Errorf("record installed build: %w", err)
	}
	s.ArtifactRef = req.ArtifactRef
	return s, nil
}

func (p *Provider) Inventory(ctx context.Context) (contract.Inventory, error) {
	p.mu.Lock()
	c, groups, err := p.capacityLocked(ctx)
	if err != nil {
		p.mu.Unlock()
		return contract.Inventory{}, err
	}
	sessions := map[string]string{}
	for id, g := range groups {
		if slot := g.labels()[labelSlot]; slot != "" {
			sessions[slot] = id
		}
	}
	for id, ps := range p.pending {
		sessions[ps.session.Slot] = id
	}
	p.mu.Unlock()

	host := hostinfo.Read(p.root)
	host.Hostname = cmp.Or(p.hostName, host.Hostname)
	if info, err := p.engine.Info(ctx); err == nil {
		host.Hostname = cmp.Or(p.hostName, info.Name, host.Hostname)
		host.OS = cmp.Or(info.OperatingSystem, host.OS)
		host.Kernel = cmp.Or(info.KernelVersion, host.Kernel)
		host.Arch = cmp.Or(info.Architecture, host.Arch)
		host.Cores = cmp.Or(host.Cores, info.NCPU)
		host.MemoryTotal = cmp.Or(host.MemoryTotal, info.MemTotal)
		if info.ServerVersion != "" {
			host.Runtime = "docker://" + info.ServerVersion
		}
	}
	if host.Conditions == nil {
		host.Conditions = []string{}
	}
	if host.Thermal == nil {
		host.Thermal = []contract.Temperature{}
	}

	inv := contract.Inventory{
		Maintenance: c.Maintenance,
		Devices:     make([]contract.InventoryDevice, len(c.Slots)),
	}
	for i, slot := range c.Slots {
		h := host
		inv.Devices[i] = contract.InventoryDevice{
			Slot:    slot,
			Session: sessions[slot.ID],
			Host:    &h,
		}
	}
	return inv, nil
}

func (p *Provider) SetMaintenance(_ context.Context, req contract.SetMaintenance) error {
	if req.Slot != "" && !p.validSlot(req.Slot) {
		return fmt.Errorf("%w: unknown slot %q", contract.ErrInvalid, req.Slot)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	prev := p.state.Maintenance
	p.state.Maintenance = contract.MaintenanceState{
		Provider: prev.Provider,
		Slots:    maps.Clone(prev.Slots),
	}
	p.state.Maintenance.Set(req, p.now())
	if err := saveState(p.cfg.StateFile, p.state); err != nil {
		p.state.Maintenance = prev
		return err
	}
	return nil
}

func parseTime(s string, fallback time.Time) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return fallback.UTC()
	}
	return t.UTC()
}

func parsePort(s string, fallback int) int {
	if n, err := strconv.Atoi(s); err == nil && n > 0 && n <= 65535 {
		return n
	}
	return fallback
}

func webviewVersion(w *contract.WebViewInstall) string {
	if w == nil {
		return ""
	}
	return w.Version
}
