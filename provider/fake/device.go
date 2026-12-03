package fake

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/internal/agent"
	"github.com/holtdroid/holtdroid/internal/agent/conns"
	"github.com/holtdroid/holtdroid/internal/agent/dns"
)

var progression = []contract.SessionState{
	contract.StateBooting,
	contract.StateInstalling,
	contract.StateRestoring,
	contract.StateInstrumenting,
	contract.StateReady,
}

type device struct {
	handler   http.Handler
	tunnels   *agent.Tunnels
	resolver  *dns.Server
	fconns    fakeConns
	conns     *conns.Tracker
	ports     *fakePorts
	mu        sync.Mutex
	s         contract.Session
	clip      string
	targetGen int
	appClosed bool
	screen    contract.Screen
	settings  contract.DeviceState
	unmuteTo  int
	now       func() time.Time
	route     *contract.Motion
	routeFrom time.Time
	netFrom   time.Time
	subs      map[chan struct{}]struct{}
	done      chan struct{}
	offers    func(location string) bool
	appData   *contract.AppDataRestore
	files     map[string][]byte
	restored  int
	fs        *fakeFS
	log       fakeLog
	adb       adbState
	rec       recorder
	recTarget *contract.RecordingTarget
	recID     string
	wd        webDriver
	scripts   string
	fs2       fakeScripts
	recAt     time.Time
	mic       contract.Microphone
	cam       contract.Camera
	mitm      fakeMITM
	uiStage   string
	uiGen     int64
	uiEmail   string
	webURL    string
	webInput  string
	// persistent is the persistent device this session is a run of.
	persistent string
	deviceMode bool
}

func newDevice(s contract.Session, step time.Duration, offers func(string) bool, req contract.CreateSession) *device {
	d := &device{
		s: s, settings: defaultSettings(), screen: contract.Screen{On: true}, subs: map[chan struct{}]struct{}{}, done: make(chan struct{}),
		offers: offers, appData: req.AppData, recTarget: req.Recording, scripts: req.Scripts,
	}
	if req.DarkMode != nil {
		d.settings.DarkMode = *req.DarkMode
	}
	d.mitm.inspect, d.mitm.installed = req.InspectHTTPS, req.InspectHTTPS
	d.deviceMode, d.appClosed = req.DeviceMode(), req.DeviceMode()
	if c := s.Capabilities; c != nil && c.Screen != nil {
		d.settings.ScreenWidth, d.settings.ScreenHeight = c.Screen.Width, c.Screen.Height
		d.settings.Density, d.settings.DefaultDensity = c.Screen.DPI, c.Screen.DPI
	}
	if c := s.Capabilities; c != nil && c.RefreshRate > 0 {
		d.settings.RefreshRate = c.RefreshRate
	}
	d.settings.VPNTimeZone = timeZones[s.Location]
	d.settings.TimeZone = cmp.Or(d.settings.VPNTimeZone, d.settings.TimeZone)
	d.ports = &fakePorts{adbd: d.serveADB}
	d.tunnels = agent.NewTunnels(d.ports, contract.ShellFull, slog.Default().With("component", "fake-agent", "session", s.ID))
	d.resolver = dns.New(fakeUpstream{}, nil, slog.Default().With("component", "fake-agent", "session", s.ID))
	d.conns = conns.New(slog.Default().With("component", "fake-agent", "session", s.ID))
	d.handler = d.buildHandler()
	go d.run(step)
	go d.simulateDNS()
	go d.generateLogs()
	return d
}

func (d *device) run(step time.Duration) {
	for _, state := range progression {
		if state == contract.StateRestoring && d.appData == nil {
			continue
		}
		if d.deviceMode && state != contract.StateBooting && state != contract.StateReady {
			continue
		}
		select {
		case <-d.done:
			return
		case <-time.After(step):
		}
		d.update(func() { d.s.State = state })
		if state == contract.StateRestoring {
			if err := d.restore(context.Background(), *d.appData); err != nil {
				d.update(func() { d.s.State, d.s.Reason = contract.StateFailed, "restore app data: "+err.Error() })
				return
			}
		}
	}
	if d.recTarget != nil {
		if err := d.startRecording(*d.recTarget); err != nil {
			slog.Warn("fake: start the recording", "err", err)
		}
	}
}

func (d *device) stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	_, _ = d.StopRecording(ctx)
	cancel()
	d.update(func() { d.s.State = contract.StateStopping })
	close(d.done)
	d.tunnels.Close()
}

func (d *device) session() contract.Session {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.s
}

func (d *device) touch(at time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if at.After(d.s.LastActivity) {
		d.s.LastActivity = at.UTC()
	}
}

func (d *device) update(fn func()) {
	d.mu.Lock()
	fn()
	subs := make([]chan struct{}, 0, len(d.subs))
	for ch := range d.subs {
		subs = append(subs, ch)
	}
	d.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (d *device) subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	d.mu.Lock()
	d.subs[ch] = struct{}{}
	d.mu.Unlock()
	return ch, func() {
		d.mu.Lock()
		delete(d.subs, ch)
		d.mu.Unlock()
	}
}

func (d *device) snapshot() (contract.Session, string, int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.s, d.clip, d.targetGen
}

func (d *device) recordingNow() (string, time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.recID, d.recAt
}
