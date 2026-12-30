// Package emulator is the device provider that runs every session as a Pod
// with a redroid container (Android on the node's kernel) and the agent, a
// few to a node. Session state lives in the Pod's labels and annotations.
package emulator

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/session"
	"github.com/holtdroid/holtdroid/vpn"
)

type Config struct {
	Listen     string
	Kubeconfig string
	Namespace  string
	// Mode is ModeNodes (the default) or ModeElastic.
	Mode string
	// Arch is the CPU architecture of the session nodes, amd64 or arm64.
	// Empty: detected from the nodes in ModeNodes, amd64 in ModeElastic.
	Arch         string
	Elastic      Elastic
	Slots        int
	SlotsPerNode int
	NodeSelector string
	// FillOrder lists node names, one per slot: the nth occurrence of a node
	// is its slot n, and free slots are handed out in this order. Slots a
	// node has beyond its occurrences follow, ordered by node name.
	FillOrder   []string
	Tolerations []Toleration
	// Image is the session image with the agent; Android runs from Redroid.
	Image            string
	ImagePullPolicy  string
	ImagePullSecrets []string
	AgentPort        int
	TunnelPort       int
	Redroid          Redroid
	Resources        Resources
	AgentResources   Resources
	PodAnnotations   []Annotation
	Nodes            map[string]Node
	VPN              vpn.Config
	Prepull          Prepull
	SessionTelemetry SessionTelemetry
	Maintenance      string
	NodeInfo         NodeInfo
}

const (
	// ModeNodes offers slotsPerNode slots on every matching node.
	ModeNodes = "nodes"
	// ModeElastic offers slots that belong to no node: the scheduler places
	// their Pods, and a cluster autoscaler adds nodes for those that don't fit.
	ModeElastic = "elastic"
)

// Elastic configures ModeElastic.
type Elastic struct {
	// Names label the slots, in order.
	Names []string
	// StartTimeout fails a session that no node has taken for this long.
	StartTimeout time.Duration
}

// Annotation is a list entry because the config loader lower-cases map keys.
type Annotation struct {
	Name  string
	Value string
}

// NodeInfo finds the node-info Pods that describe session nodes: a label
// selector in the provider's namespace and their port.
type NodeInfo struct {
	Selector string
	Port     int
}

// SessionTelemetry is what session agents get of the telemetry settings.
type SessionTelemetry = session.Telemetry

type Toleration struct {
	Key      string
	Operator string
	Value    string
	Effect   string
}

// Node overrides the session settings on one node, by name.
type Node struct {
	Slots     int
	Names     []string
	Resources Resources
}

// Redroid is the Android container config shared with provider-docker.
type Redroid = session.Redroid

// DefaultScreens returns the built-in screen presets and device catalog.
func DefaultScreens() []contract.Display { return session.DefaultScreens() }

type Resources struct {
	Requests map[string]string
	Limits   map[string]string
}

func DefaultConfig() Config {
	return Config{
		Listen:          ":8080",
		Namespace:       "holtdroid",
		Mode:            ModeNodes,
		Elastic:         Elastic{StartTimeout: 10 * time.Minute},
		SlotsPerNode:    1,
		Image:           session.DefaultAgentImage,
		ImagePullPolicy: string(corev1.PullIfNotPresent),
		AgentPort:       session.DefaultAgentPort,
		TunnelPort:      session.DefaultTunnelPort,
		Redroid:         session.DefaultRedroid(),
		Resources: Resources{
			Requests: map[string]string{"cpu": "500m", "memory": "1536Mi"},
			Limits:   map[string]string{"memory": "3Gi"},
		},
		AgentResources: Resources{
			Requests: map[string]string{"cpu": "100m", "memory": "256Mi"},
			Limits:   map[string]string{"memory": "1Gi"},
		},
		VPN:         vpn.DefaultConfig(),
		Prepull:     Prepull{Refresh: true, Interval: 5 * time.Minute},
		Maintenance: "holtdroid-emulator-maintenance",
		NodeInfo:    NodeInfo{Port: 8090},
	}
}

func (c Config) Validate() error {
	var errs []error
	if c.Namespace == "" {
		errs = append(errs, errors.New("namespace is required"))
	}
	if c.Image == "" {
		errs = append(errs, errors.New("image is required"))
	}
	if err := c.Redroid.Validate(); err != nil {
		errs = append(errs, err)
	}
	if c.Slots < 0 || c.SlotsPerNode < 0 {
		errs = append(errs, errors.New("slots and slotsPerNode must not be negative"))
	}
	switch c.Mode {
	case ModeNodes:
	case ModeElastic:
		if c.Slots == 0 {
			errs = append(errs, errors.New("mode elastic needs slots, the most sessions at once"))
		}
		if len(c.Nodes) > 0 || len(c.FillOrder) > 0 {
			errs = append(errs, errors.New("nodes and fillOrder only apply to mode nodes"))
		}
		if c.Elastic.StartTimeout < time.Second {
			errs = append(errs, errors.New("elastic.startTimeout must be at least 1s"))
		}
		if arch := selectedArch(c.NodeSelector); arch != "" && arch != cmp.Or(c.Arch, arch) {
			errs = append(errs, fmt.Errorf("arch %q contradicts nodeSelector's %s=%s", c.Arch, corev1.LabelArchStable, arch))
		} else if c.Arch == "" && arch != "" && arch != archAMD64 && arch != archARM64 {
			errs = append(errs, fmt.Errorf("nodeSelector: %s %q must be amd64 or arm64", corev1.LabelArchStable, arch))
		}
	default:
		errs = append(errs, fmt.Errorf("mode %q must be nodes or elastic", c.Mode))
	}
	if c.Arch != "" && c.Arch != archAMD64 && c.Arch != archARM64 {
		errs = append(errs, fmt.Errorf("arch %q must be amd64 or arm64", c.Arch))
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
	switch corev1.PullPolicy(c.ImagePullPolicy) {
	case corev1.PullAlways, corev1.PullIfNotPresent, corev1.PullNever:
	default:
		errs = append(errs, fmt.Errorf("imagePullPolicy %q must be Always, IfNotPresent or Never", c.ImagePullPolicy))
	}
	if _, err := labels.Parse(c.NodeSelector); err != nil {
		errs = append(errs, fmt.Errorf("nodeSelector: %w", err))
	}
	if _, err := labels.Parse(c.NodeInfo.Selector); err != nil {
		errs = append(errs, fmt.Errorf("nodeInfo.selector: %w", err))
	}
	if c.NodeInfo.Selector != "" && (c.NodeInfo.Port <= 0 || c.NodeInfo.Port > 65535) {
		errs = append(errs, fmt.Errorf("nodeInfo.port %d is not a port", c.NodeInfo.Port))
	}
	if _, err := c.Resources.requirements(); err != nil {
		errs = append(errs, err)
	}
	if _, err := c.AgentResources.requirements(); err != nil {
		errs = append(errs, fmt.Errorf("agentResources: %w", err))
	}
	named := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(c.Nodes)) {
		for _, label := range c.Nodes[name].Names {
			if other, ok := named[label]; ok && label != "" {
				errs = append(errs, fmt.Errorf("nodes.%s: name %q is already used on %s", name, label, other))
			}
			named[label] = name
		}
	}
	for name, n := range c.Nodes {
		if n.Slots < 0 {
			errs = append(errs, fmt.Errorf("nodes.%s: slots must not be negative", name))
		}
		if _, err := n.Resources.requirements(); err != nil {
			errs = append(errs, fmt.Errorf("nodes.%s: %w", name, err))
		}
	}
	if err := c.VPN.Validate(); err != nil {
		errs = append(errs, err)
	}
	if c.Prepull.Refresh && c.Prepull.DaemonSet != "" && c.Prepull.Interval < 30*time.Second {
		errs = append(errs, fmt.Errorf("prepull.interval %s is shorter than 30s", c.Prepull.Interval))
	}
	return errors.Join(errs...)
}

func (r Resources) requirements() (corev1.ResourceRequirements, error) {
	parse := func(name string, in map[string]string) (corev1.ResourceList, error) {
		if len(in) == 0 {
			return nil, nil
		}
		out := corev1.ResourceList{}
		for k, v := range in {
			q, err := resource.ParseQuantity(v)
			if err != nil {
				return nil, fmt.Errorf("resources.%s.%s: %w", name, k, err)
			}
			out[corev1.ResourceName(k)] = q
		}
		return out, nil
	}
	requests, err := parse("requests", r.Requests)
	if err != nil {
		return corev1.ResourceRequirements{}, err
	}
	limits, err := parse("limits", r.Limits)
	return corev1.ResourceRequirements{Requests: requests, Limits: limits}, err
}

// Client builds a Kubernetes client from cfg.Kubeconfig, or from the Pod's
// service account when it is empty.
func Client(cfg Config) (kubernetes.Interface, error) {
	var rc *rest.Config
	var err error
	if cfg.Kubeconfig != "" {
		rc, err = clientcmd.BuildConfigFromFlags("", cfg.Kubeconfig)
	} else {
		rc, err = rest.InClusterConfig()
	}
	if err != nil {
		return nil, err
	}
	rc.QPS, rc.Burst = 50, 100
	return kubernetes.NewForConfig(rc)
}

type Provider struct {
	cfg       Config
	kube      kubernetes.Interface
	secrets   vpn.Secrets
	now       func() time.Time
	resources corev1.ResourceRequirements
	agentRes  corev1.ResourceRequirements
	nodeRes   map[string]corev1.ResourceRequirements
	selector  labels.Selector
	nodeInfo  labels.Selector
	agents    *http.Client
	registry  *registry
	log       *slog.Logger

	mu sync.Mutex

	pinMu   sync.Mutex
	pinned  map[string]string
	pending *rollout
}

type Option func(*Provider)

func WithClock(now func() time.Time) Option { return func(p *Provider) { p.now = now } }

// DefaultImage is the Android image when redroid.images is empty; config
// maps merge with defaults, so the default can't be a map entry.
const DefaultImage = session.DefaultImage

func New(cfg Config, kube kubernetes.Interface, sec vpn.Secrets, opts ...Option) (*Provider, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg.Redroid = cfg.Redroid.Normalize()
	if cfg.Mode == ModeElastic {
		cfg.Arch = cmp.Or(cfg.Arch, selectedArch(cfg.NodeSelector), archAMD64)
	}
	res, _ := cfg.Resources.requirements()
	agentRes, _ := cfg.AgentResources.requirements()
	nodeRes := map[string]corev1.ResourceRequirements{}
	for name, n := range cfg.Nodes {
		if len(n.Resources.Requests)+len(n.Resources.Limits) > 0 {
			nodeRes[name], _ = n.Resources.requirements()
		}
	}
	sel, _ := labels.Parse(cfg.NodeSelector)
	nodeInfo, _ := labels.Parse(cfg.NodeInfo.Selector)
	p := &Provider{cfg: cfg, kube: kube, secrets: sec, now: time.Now, resources: res, agentRes: agentRes, nodeRes: nodeRes, selector: sel, nodeInfo: nodeInfo, agents: &http.Client{Timeout: 2 * time.Second}, registry: newRegistry(), log: slog.Default()}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

func (p *Provider) Capabilities(ctx context.Context) (contract.Capabilities, error) {
	arch := p.cfg.Arch
	if arch == "" && p.cfg.Mode == ModeNodes {
		nodes, err := p.eligibleNodes(ctx)
		if err != nil {
			return contract.Capabilities{}, err
		}
		arch = nodesArch(nodes)
	}
	return session.CapabilitiesForArch(p.cfg.VPN, p.cfg.Redroid, cmp.Or(arch, archAMD64)), nil
}

func (p *Provider) Capacity(ctx context.Context) (contract.Capacity, error) {
	c, err := p.capacity(ctx)
	return c.Capacity, err
}

type snapshot struct {
	contract.Capacity
	pods []corev1.Pod
	// places holds where each slot's session goes, in the order of Slots.
	places []placement
	nodes  map[string]corev1.Node
}

func (p *Provider) capacity(ctx context.Context) (snapshot, error) {
	pods, err := p.pods(ctx)
	if err != nil {
		return snapshot{}, err
	}
	held, err := p.maintenance(ctx)
	if err != nil {
		return snapshot{}, err
	}
	if p.cfg.Mode == ModeElastic {
		s := p.elasticSlots(pods)
		held.Apply(&s.Capacity)
		return s, nil
	}
	eligible, err := p.eligibleNodes(ctx)
	if err != nil {
		return snapshot{}, err
	}
	arch := cmp.Or(p.cfg.Arch, nodesArch(eligible))
	eligible = slices.DeleteFunc(eligible, func(n corev1.Node) bool { return nodeArch(n) != arch })
	busy := map[string]bool{}
	for _, pod := range pods {
		busy[pod.Labels[labelSlot]] = true
	}
	c := contract.Capacity{Slots: []contract.Slot{}}
	var places []placement
	byName := map[string]corev1.Node{}
	for _, e := range p.slotOrder(eligible) {
		if p.cfg.Slots > 0 && len(c.Slots) == p.cfg.Slots {
			break
		}
		n := e.node
		id := slotID(n.Name, e.n)
		state := contract.SlotFree
		switch {
		case busy[id]:
			state = contract.SlotBusy
		case n.Spec.Unschedulable || !nodeReady(n):
			state = contract.SlotOffline
		}
		c.Slots = append(c.Slots, contract.Slot{ID: id, Label: p.slotLabel(n.Name, e.n), Group: n.Name, State: state})
		places = append(places, placement{slot: id, node: n.Name, arch: arch})
		byName[n.Name] = n
	}
	for _, pod := range pods {
		if pod.Labels[labelNode] == "" && pod.Spec.NodeName != "" {
			occupy(c.Slots, func(s contract.Slot) bool { return s.Group == pod.Spec.NodeName })
		}
	}
	held.Apply(&c)
	return snapshot{c, pods, places, byName}, nil
}

func (p *Provider) eligibleNodes(ctx context.Context) ([]corev1.Node, error) {
	nodes, err := p.kube.CoreV1().Nodes().List(ctx, metav1.ListOptions{LabelSelector: p.selector.String()})
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	eligible := slices.DeleteFunc(nodes.Items, func(n corev1.Node) bool { return !p.tolerates(n) })
	slices.SortFunc(eligible, func(a, b corev1.Node) int { return cmp.Compare(a.Name, b.Name) })
	return eligible, nil
}

func (p *Provider) slotsOn(node string) int {
	if n := p.cfg.Nodes[node].Slots; n > 0 {
		return n
	}
	return p.cfg.SlotsPerNode
}

func slotID(node string, i int) string { return node + "-" + strconv.Itoa(i) }

func (p *Provider) slotLabelOf(node, slot string) string {
	if node == "" {
		return p.elasticLabelOf(slot)
	}
	if i, err := strconv.Atoi(strings.TrimPrefix(slot, node+"-")); err == nil && i > 0 {
		return p.slotLabel(node, i)
	}
	return slot
}

func (p *Provider) slotLabel(node string, i int) string {
	if names := p.cfg.Nodes[node].Names; i <= len(names) && names[i-1] != "" {
		return names[i-1]
	}
	return slotID(node, i)
}

type slotEntry struct {
	node corev1.Node
	n    int
}

// slotOrder lists every slot of the nodes in the order sessions fill them:
// FillOrder first, then the remaining slots by node name.
func (p *Provider) slotOrder(nodes []corev1.Node) []slotEntry {
	byName := map[string]corev1.Node{}
	have := map[string]int{}
	for _, n := range nodes {
		byName[n.Name] = n
		have[n.Name] = p.slotsOn(n.Name)
	}
	var out []slotEntry
	used := map[string]int{}
	for _, name := range p.cfg.FillOrder {
		if n, ok := byName[name]; ok && used[name] < have[name] {
			used[name]++
			out = append(out, slotEntry{n, used[name]})
		}
	}
	for _, n := range nodes {
		for i := used[n.Name] + 1; i <= have[n.Name]; i++ {
			out = append(out, slotEntry{n, i})
		}
	}
	return out
}

func (p *Provider) tolerates(n corev1.Node) bool {
	tolerations := p.tolerations()
	for _, taint := range n.Spec.Taints {
		if taint.Effect == corev1.TaintEffectPreferNoSchedule {
			continue
		}
		if !slices.ContainsFunc(tolerations, func(t corev1.Toleration) bool { return t.ToleratesTaint(logr.Discard(), &taint, false) }) {
			return false
		}
	}
	return true
}

func nodeReady(n corev1.Node) bool {
	for _, c := range n.Status.Conditions {
		if c.Type == corev1.NodeReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

func (p *Provider) pods(ctx context.Context) ([]corev1.Pod, error) {
	list, err := p.kube.CoreV1().Pods(p.cfg.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labels.SelectorFromSet(podSelector).String(),
	})
	if err != nil {
		return nil, fmt.Errorf("list session pods: %w", err)
	}
	return list.Items, nil
}

func (p *Provider) List(ctx context.Context) ([]contract.Session, error) {
	pods, err := p.pods(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Session, len(pods))
	var wg sync.WaitGroup
	for i, pod := range pods {
		wg.Go(func() { out[i] = p.session(ctx, pod) })
	}
	wg.Wait()
	slices.SortFunc(out, func(a, b contract.Session) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (p *Provider) Create(ctx context.Context, req contract.CreateSession) (contract.Session, error) {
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
	version, image, err := p.cfg.Redroid.Image(req.Android)
	if err != nil {
		return contract.Session{}, err
	}
	refresh, err := p.cfg.Redroid.RefreshRate(req.RefreshRate)
	if err != nil {
		return contract.Session{}, err
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	c, err := p.capacity(ctx)
	if err != nil {
		return contract.Session{}, err
	}
	i, err := c.Pick(req.Slot)
	if err != nil {
		return contract.Session{}, err
	}

	pod := p.renderPod(session.RandomID(), c.places[i], req, session.Device{Screen: screen, RefreshRate: refresh, Version: version, Image: image, Location: location}, p.now())
	created, err := p.kube.CoreV1().Pods(p.cfg.Namespace).Create(ctx, pod, metav1.CreateOptions{})
	if err != nil {
		return contract.Session{}, fmt.Errorf("create session pod: %w", err)
	}
	if vpnConfig != nil {
		if _, err := p.kube.CoreV1().Secrets(p.cfg.Namespace).Create(ctx, renderSecret(created, vpnConfig), metav1.CreateOptions{}); err != nil {
			_ = p.kube.CoreV1().Pods(p.cfg.Namespace).Delete(context.WithoutCancel(ctx), created.Name, metav1.DeleteOptions{})
			return contract.Session{}, fmt.Errorf("create session secret: %w", err)
		}
	}
	return p.podSession(*created), nil
}

// session asks the agent of a running but not yet ready Pod for its stage,
// so installing, instrumenting and a failure after boot show up in listings.
func (p *Provider) session(ctx context.Context, pod corev1.Pod) contract.Session {
	s := p.podSession(p.giveUp(ctx, pod))
	if s.State != contract.StateBooting || s.AgentURL == "" {
		return s
	}
	ev, err := contract.NewAgentClient(s.AgentURL, p.agents).Status(ctx)
	if err != nil || ev.State == "" {
		return s
	}
	s.State = ev.State
	if ev.State == contract.StateFailed {
		s.Reason = cmp.Or(ev.Reason, ev.Detail)
	}
	return s
}

func (p *Provider) pod(ctx context.Context, id string) (*corev1.Pod, error) {
	pod, err := p.kube.CoreV1().Pods(p.cfg.Namespace).Get(ctx, podName(id), metav1.GetOptions{})
	if apierrors.IsNotFound(err) || err == nil && pod.Labels[labelSession] != id {
		return nil, fmt.Errorf("%w: session %s", contract.ErrNotFound, id)
	}
	if err != nil {
		return nil, fmt.Errorf("get session pod: %w", err)
	}
	return pod, nil
}

func (p *Provider) Get(ctx context.Context, id string) (contract.Session, error) {
	pod, err := p.pod(ctx, id)
	if err != nil {
		return contract.Session{}, err
	}
	return p.session(ctx, *pod), nil
}

func (p *Provider) Delete(ctx context.Context, id string) error {
	pod, err := p.pod(ctx, id)
	if err != nil {
		return err
	}
	err = p.kube.CoreV1().Pods(p.cfg.Namespace).Delete(ctx, podName(id), metav1.DeleteOptions{GracePeriodSeconds: gracePeriod(*pod)})
	if apierrors.IsNotFound(err) {
		return fmt.Errorf("%w: session %s", contract.ErrNotFound, id)
	}
	return err
}

func (p *Provider) Touch(ctx context.Context, id string, at time.Time) error {
	if _, err := p.pod(ctx, id); err != nil {
		return err
	}
	patch := fmt.Appendf(nil, `{"metadata":{"annotations":{%q:%q}}}`, annotationLastActivity, at.UTC().Format(time.RFC3339Nano))
	_, err := p.kube.CoreV1().Pods(p.cfg.Namespace).Patch(ctx, podName(id), types.MergePatchType, patch, metav1.PatchOptions{})
	if apierrors.IsNotFound(err) {
		return fmt.Errorf("%w: session %s", contract.ErrNotFound, id)
	}
	return err
}

// Install hands another build to the session's agent and, once it runs,
// records it on the Pod as the session's artifact.
func (p *Provider) Install(ctx context.Context, id string, req contract.Install) (contract.Session, error) {
	pod, err := p.pod(ctx, id)
	if err != nil {
		return contract.Session{}, err
	}
	s := p.podSession(*pod)
	if s.State != contract.StateReady || s.AgentURL == "" {
		return contract.Session{}, fmt.Errorf("%w: session %s is not ready", contract.ErrInvalid, id)
	}
	if err := contract.NewAgentClient(s.AgentURL, p.agents).Install(ctx, req); err != nil {
		return contract.Session{}, err
	}
	patch := fmt.Appendf(nil, `{"metadata":{"annotations":{%q:%q}}}`, annotationArtifactRef, req.ArtifactRef)
	updated, err := p.kube.CoreV1().Pods(p.cfg.Namespace).Patch(context.WithoutCancel(ctx), podName(id), types.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return contract.Session{}, fmt.Errorf("record the installed build: %w", err)
	}
	return p.podSession(*updated), nil
}
