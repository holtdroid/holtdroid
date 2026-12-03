package fake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/holtdroid/holtdroid/contract"
)

// persistent is a fake persistent device; its settings stand in for /data
// and carry over from one run to the next.
type persistent struct {
	spec      contract.DeviceSpec
	created   time.Time
	run       string
	settings  *contract.DeviceState
	snapshots []snapshot
	seq       int
}

type snapshot struct {
	contract.Snapshot
	settings *contract.DeviceState
}

func (p *Provider) persistent(id string) (*persistent, error) {
	r, ok := p.devices[id]
	if !ok {
		return nil, fmt.Errorf("%w: device %s", contract.ErrNotFound, id)
	}
	return r, nil
}

func (p *Provider) deviceLocked(id string, r *persistent) contract.Device {
	d := contract.Device{ID: id, DeviceSpec: r.spec, State: contract.DeviceStopped, Snapshots: []contract.Snapshot{}, CreatedAt: r.created}
	for _, s := range r.snapshots {
		d.Snapshots = append(d.Snapshots, s.Snapshot)
	}
	if run, ok := p.sessions[r.run]; ok {
		s := run.session()
		d.State, d.RunID, d.Run = contract.RunState(s.State), s.ID, &s
		if d.State == contract.DeviceFailed {
			d.Reason = s.Reason
		}
	}
	return d
}

func (p *Provider) checkSpec(spec contract.DeviceSpec) error {
	switch {
	case spec.Owner == "":
		return fmt.Errorf("%w: a device needs an owner", contract.ErrInvalid)
	case !slices.Contains([]contract.DeviceMode{"", contract.DeviceAlwaysOn, contract.DeviceOnDemand, contract.DeviceScheduled}, spec.Mode):
		return fmt.Errorf("%w: unknown mode %q", contract.ErrInvalid, spec.Mode)
	case spec.Location != "" && !p.offers(spec.Location):
		return fmt.Errorf("%w: unknown location %q", contract.ErrInvalid, spec.Location)
	}
	_, _, _, err := pickDevice(contract.CreateSession{Screen: spec.Screen, Android: spec.Android, RefreshRate: spec.RefreshRate})
	return err
}

func (p *Provider) PutDevice(_ context.Context, id string, spec contract.DeviceSpec) (contract.Device, error) {
	if err := contract.ValidDeviceID(id); err != nil {
		return contract.Device{}, err
	}
	if err := p.checkSpec(spec); err != nil {
		return contract.Device{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	r, ok := p.devices[id]
	if !ok {
		r = &persistent{created: p.now().UTC()}
		p.devices[id] = r
	}
	r.spec = spec
	return p.deviceLocked(id, r), nil
}

func (p *Provider) ListDevices(context.Context) ([]contract.Device, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]contract.Device, 0, len(p.devices))
	for id, r := range p.devices {
		out = append(out, p.deviceLocked(id, r))
	}
	slices.SortFunc(out, func(a, b contract.Device) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (p *Provider) GetDevice(_ context.Context, id string) (contract.Device, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.persistent(id)
	if err != nil {
		return contract.Device{}, err
	}
	return p.deviceLocked(id, r), nil
}

func (p *Provider) StartDevice(ctx context.Context, id string) (contract.Device, error) {
	p.devMu.Lock()
	defer p.devMu.Unlock()
	p.mu.Lock()
	r, err := p.persistent(id)
	if err != nil {
		p.mu.Unlock()
		return contract.Device{}, err
	}
	cur, spec := p.deviceLocked(id, r), r.spec
	p.mu.Unlock()
	switch cur.State {
	case contract.DeviceStopped:
	case contract.DeviceFailed:
		if err := p.Delete(ctx, cur.RunID); err != nil && !errors.Is(err, contract.ErrNotFound) {
			return contract.Device{}, err
		}
	default:
		return cur, nil
	}
	s, err := p.Create(ctx, contract.CreateSession{
		Owner: spec.Owner, Location: spec.Location, Screen: spec.Screen, Android: spec.Android, RefreshRate: spec.RefreshRate,
	})
	if err != nil {
		return contract.Device{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if run, ok := p.sessions[s.ID]; ok {
		run.persistent = id
		if r.settings != nil {
			run.update(func() { run.settings = *r.settings })
		}
		r.run = s.ID
	}
	return p.deviceLocked(id, r), nil
}

func (p *Provider) StopDevice(ctx context.Context, id string) (contract.Device, error) {
	p.devMu.Lock()
	defer p.devMu.Unlock()
	return p.stopDevice(ctx, id)
}

func (p *Provider) stopDevice(ctx context.Context, id string) (contract.Device, error) {
	p.mu.Lock()
	r, err := p.persistent(id)
	if err != nil {
		p.mu.Unlock()
		return contract.Device{}, err
	}
	run := r.run
	p.mu.Unlock()
	if run != "" {
		if err := p.Delete(ctx, run); err != nil && !errors.Is(err, contract.ErrNotFound) {
			return contract.Device{}, err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.deviceLocked(id, r), nil
}

func (p *Provider) DeleteDevice(ctx context.Context, id string) error {
	p.devMu.Lock()
	defer p.devMu.Unlock()
	if _, err := p.stopDevice(ctx, id); err != nil {
		return err
	}
	p.mu.Lock()
	delete(p.devices, id)
	p.mu.Unlock()
	return nil
}

// keep saves a run's settings into its persistent device; p.mu is held.
func (p *Provider) keep(d *device) {
	r, ok := p.devices[d.persistent]
	if !ok {
		return
	}
	d.mu.Lock()
	settings := d.settings
	d.mu.Unlock()
	r.settings, r.run = &settings, ""
}

// stopped returns the device if it has no run; p.mu is held.
func (p *Provider) stopped(id string) (*persistent, error) {
	r, err := p.persistent(id)
	if err != nil {
		return nil, err
	}
	if _, ok := p.sessions[r.run]; ok {
		return nil, fmt.Errorf("%w: device %s has a run; stop it first", contract.ErrBusy, id)
	}
	return r, nil
}

func cloneSettings(s *contract.DeviceState) *contract.DeviceState {
	if s == nil {
		return nil
	}
	var c contract.DeviceState
	raw, _ := json.Marshal(s)
	_ = json.Unmarshal(raw, &c)
	return &c
}

func (p *Provider) CreateSnapshot(_ context.Context, id string, req contract.CreateSnapshot) (contract.Snapshot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.stopped(id)
	if err != nil {
		return contract.Snapshot{}, err
	}
	r.seq++
	s := snapshot{
		ID:        "s" + strconv.Itoa(r.seq),
		Label:     req.Label,
		CreatedAt: p.now().UTC(),
		settings:  cloneSettings(r.settings),
	}
	r.snapshots = append(r.snapshots, s)
	return s.Snapshot, nil
}

func (r *persistent) snapshot(device, id string) (int, error) {
	i := slices.IndexFunc(r.snapshots, func(s snapshot) bool { return s.ID == id })
	if i < 0 {
		return 0, fmt.Errorf("%w: snapshot %s of device %s", contract.ErrNotFound, id, device)
	}
	return i, nil
}

func (p *Provider) RestoreSnapshot(_ context.Context, id, snapshot string) (contract.Device, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.stopped(id)
	if err != nil {
		return contract.Device{}, err
	}
	i, err := r.snapshot(id, snapshot)
	if err != nil {
		return contract.Device{}, err
	}
	r.settings = cloneSettings(r.snapshots[i].settings)
	return p.deviceLocked(id, r), nil
}

func (p *Provider) DeleteSnapshot(_ context.Context, id, snapshot string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.persistent(id)
	if err != nil {
		return err
	}
	i, err := r.snapshot(id, snapshot)
	if err != nil {
		return err
	}
	r.snapshots = slices.Delete(r.snapshots, i, i+1)
	return nil
}
