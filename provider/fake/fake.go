// Package fake is a device provider with simulated devices. It exists for
// UI development and tests; it never runs Android.
package fake

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/contract"
)

type Config struct {
	Listen          string
	TunnelListen    string
	Slots           int
	PublicURL       string
	TunnelURL       string
	StepDelay       time.Duration
	NoDirect        bool
	DefaultLocation string
}

func DefaultConfig() Config {
	return Config{Listen: ":8080", TunnelListen: ":8081", Slots: 4, PublicURL: "http://localhost:8080", StepDelay: 2 * time.Second}
}

var screens = []contract.Display{
	{ID: "classic", Label: "Classic 16:9", Like: "Galaxy S5, Nexus 5X, Moto G4", Width: 1080, Height: 1920, DPI: 480, Radius: 12, Cutout: "none"},
}

var versions = []string{"15", "14", "13"}

var refreshRates = []int{30, 60}

var abis = []string{"x86_64", "x86", "arm64-v8a"}

var Locations = []contract.Location{
	{ID: "direct", Label: "Direct"},
	{ID: "pl", Label: "Poland"},
	{ID: "de", Label: "Germany"},
	{ID: "us", Label: "United States"},
}

type Provider struct {
	cfg       Config
	now       func() time.Time
	locations []contract.Location
	location  string

	mu          sync.Mutex
	sessions    map[string]*device
	devices     map[string]*persistent
	maintenance contract.MaintenanceState
	devMu       sync.Mutex
}

type Option func(*Provider)

func WithClock(now func() time.Time) Option { return func(p *Provider) { p.now = now } }

func New(cfg Config, opts ...Option) *Provider {
	p := &Provider{cfg: cfg, now: time.Now, sessions: map[string]*device{}, devices: map[string]*persistent{}, locations: Locations}
	if cfg.NoDirect {
		p.locations = Locations[1:]
	}
	p.location = p.locations[0].ID
	if p.offers(cfg.DefaultLocation) {
		p.location = cfg.DefaultLocation
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

func (p *Provider) Capabilities(context.Context) (contract.Capabilities, error) {
	return contract.Capabilities{
		Kind:            "fake",
		WebDriver:       true,
		Scripts:         true,
		Display:         contract.DisplayScrcpy,
		DevTools:        true,
		Clipboard:       true,
		Locations:       p.locations,
		DefaultLocation: p.location,
		ABIs:            slices.Clone(abis),
		Screens:         slices.Clone(screens),
		RefreshRates:    slices.Clone(refreshRates),
		Versions:        slices.Clone(versions),
		WebView:         true,
		MITM:            true,
		Devices:         true,
	}, nil
}

func (p *Provider) offers(location string) bool {
	return slices.ContainsFunc(p.locations, func(l contract.Location) bool { return l.ID == location })
}

func (p *Provider) slotIDs() []string {
	ids := make([]string, p.cfg.Slots)
	for i := range ids {
		ids[i] = fmt.Sprintf("fake-%d", i+1)
	}
	return ids
}

func (p *Provider) Capacity(context.Context) (contract.Capacity, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.capacity(), nil
}

func (p *Provider) capacity() contract.Capacity {
	busy := map[string]bool{}
	for _, d := range p.sessions {
		busy[d.session().Slot] = true
	}
	var c contract.Capacity
	for _, id := range p.slotIDs() {
		state := contract.SlotFree
		if busy[id] {
			state = contract.SlotBusy
		}
		c.Slots = append(c.Slots, contract.Slot{ID: id, Label: "Fake device " + strings.TrimPrefix(id, "fake-"), State: state})
	}
	p.maintenance.Apply(&c)
	return c
}

func (p *Provider) List(context.Context) ([]contract.Session, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]contract.Session, 0, len(p.sessions))
	for _, d := range p.sessions {
		out = append(out, d.session())
	}
	slices.SortFunc(out, func(a, b contract.Session) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (p *Provider) Create(_ context.Context, req contract.CreateSession) (contract.Session, error) {
	if req.Location != "" && !p.offers(req.Location) {
		return contract.Session{}, fmt.Errorf("%w: unknown location %q", contract.ErrInvalid, req.Location)
	}
	screen, refresh, android, err := pickDevice(req)
	if err != nil {
		return contract.Session{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	c := p.capacity()
	i, err := c.Pick(req.Slot)
	if err != nil {
		return contract.Session{}, err
	}
	slot := c.Slots[i].ID

	id := randomID()
	location := cmp.Or(req.Location, p.location)
	tunnelURL := ""
	if p.cfg.TunnelURL != "" {
		tunnelURL = strings.TrimRight(p.cfg.TunnelURL, "/") + "/agents/" + id
	}
	d := newDevice(contract.Session{
		ID:          id,
		Slot:        slot,
		SlotLabel:   c.Slots[i].Label,
		Owner:       req.Owner,
		Package:     req.Package,
		ArtifactRef: req.ArtifactRef,
		Location:    location,
		AppData:     req.AppData.Kind(),
		WebView:     webviewVersion(req.WebView),
		SaveAppData: req.SaveAppData,
		State:       contract.StateProvisioning,
		Capabilities: &contract.SlotCapabilities{
			Model:       "Fake " + screen.Label,
			Android:     android,
			ABIs:        slices.Clone(abis),
			Root:        true,
			DevTools:    contract.DevToolsAll,
			ADB:         true,
			Screen:      &screen,
			RefreshRate: refresh,
			Shell:       true,
			AppData:     true,
		},
		AgentURL:     strings.TrimRight(p.cfg.PublicURL, "/") + "/agents/" + id,
		TunnelURL:    tunnelURL,
		CreatedAt:    p.now().UTC(),
		LastActivity: p.now().UTC(),
	}, p.cfg.StepDelay, p.offers, req)
	d.now = p.now
	d.seedRoute(req.Route)
	p.sessions[id] = d
	return d.session(), nil
}

func pickDevice(req contract.CreateSession) (contract.Display, int, string, error) {
	screen := screens[0]
	if req.Screen != "" {
		i := slices.IndexFunc(screens, func(s contract.Display) bool { return s.ID == req.Screen })
		if i < 0 {
			return contract.Display{}, 0, "", fmt.Errorf("%w: unknown screen %q", contract.ErrInvalid, req.Screen)
		}
		screen = screens[i]
	}
	if req.RefreshRate != 0 && !slices.Contains(refreshRates, req.RefreshRate) {
		return contract.Display{}, 0, "", fmt.Errorf("%w: refresh rate %d Hz isn't offered, pick one of %v", contract.ErrInvalid, req.RefreshRate, refreshRates)
	}
	if req.Android != "" && !slices.Contains(versions, req.Android) {
		return contract.Display{}, 0, "", fmt.Errorf("%w: unknown Android version %q", contract.ErrInvalid, req.Android)
	}
	return screen, cmp.Or(req.RefreshRate, refreshRates[0]), cmp.Or(req.Android, versions[0]), nil
}

func (p *Provider) device(id string) (*device, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, ok := p.sessions[id]
	if !ok {
		return nil, fmt.Errorf("%w: session %s", contract.ErrNotFound, id)
	}
	return d, nil
}

func (p *Provider) Get(_ context.Context, id string) (contract.Session, error) {
	d, err := p.device(id)
	if err != nil {
		return contract.Session{}, err
	}
	return d.session(), nil
}

func (p *Provider) Delete(_ context.Context, id string) error {
	p.mu.Lock()
	d, ok := p.sessions[id]
	delete(p.sessions, id)
	if ok && d.persistent != "" {
		p.keep(d)
	}
	p.mu.Unlock()
	if !ok {
		return fmt.Errorf("%w: session %s", contract.ErrNotFound, id)
	}
	d.stop()
	return nil
}

func (p *Provider) Touch(_ context.Context, id string, at time.Time) error {
	d, err := p.device(id)
	if err != nil {
		return err
	}
	d.touch(at)
	return nil
}

func (p *Provider) Install(ctx context.Context, id string, req contract.Install) (contract.Session, error) {
	d, err := p.device(id)
	if err != nil {
		return contract.Session{}, err
	}
	if err := d.Install(ctx, req); err != nil {
		return contract.Session{}, err
	}
	return d.session(), nil
}

func randomID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func webviewVersion(w *contract.WebViewInstall) string {
	if w == nil {
		return ""
	}
	return w.Version
}
