package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/holtdroid/holtdroid/contract"
)

const (
	labelDevice     = "holtdroid.device"
	labelDeviceSpec = "holtdroid.device-spec"
)

func deviceVolume(id string) string { return "holtdroid-device-" + id }

type deviceRecord struct {
	id      string
	spec    contract.DeviceSpec
	created time.Time
}

func (p *Provider) deviceRecords(ctx context.Context, id string) (map[string]deviceRecord, error) {
	vols, err := p.engine.ListVolumes(ctx, map[string]string{labelManagedBy: managedByValue, labelDevice: id})
	if err != nil {
		return nil, fmt.Errorf("list device volumes: %w", err)
	}
	out := map[string]deviceRecord{}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, v := range vols {
		did := v.Labels[labelDevice]
		if did == "" || (id != "" && did != id) {
			continue
		}
		r := deviceRecord{id: did, created: parseTime(v.Labels[labelCreatedAt], p.now())}
		if err := json.Unmarshal([]byte(v.Labels[labelDeviceSpec]), &r.spec); err != nil {
			p.log.Warn("device volume without a spec", "device", did, "volume", v.Name, "err", err)
		}
		if spec, ok := p.state.Devices[did]; ok {
			r.spec = spec
		}
		out[did] = r
	}
	return out, nil
}

func (p *Provider) deviceRecord(ctx context.Context, id string) (deviceRecord, error) {
	recs, err := p.deviceRecords(ctx, id)
	if err != nil {
		return deviceRecord{}, err
	}
	r, ok := recs[id]
	if !ok {
		return deviceRecord{}, fmt.Errorf("%w: device %s", contract.ErrNotFound, id)
	}
	return r, nil
}

// deviceRuns maps each device with a run to the run's session.
func (p *Provider) deviceRuns(ctx context.Context) (map[string]string, error) {
	groups, err := p.listGroups(ctx)
	if err != nil {
		return nil, err
	}
	runs := map[string]string{}
	for id, g := range groups {
		if d := g.labels()[labelDevice]; d != "" {
			runs[d] = id
		}
	}
	p.mu.Lock()
	for id, ps := range p.pending {
		if ps.device != "" {
			runs[ps.device] = id
		}
	}
	p.mu.Unlock()
	return runs, nil
}

func (p *Provider) launchOf(spec contract.DeviceSpec) (launch, error) {
	var run launch
	if spec.Owner == "" {
		return run, fmt.Errorf("%w: a device needs an owner", contract.ErrInvalid)
	}
	switch spec.Mode {
	case "", contract.DeviceAlwaysOn, contract.DeviceOnDemand, contract.DeviceScheduled:
	default:
		return run, fmt.Errorf("%w: unknown mode %q", contract.ErrInvalid, spec.Mode)
	}
	if _, err := p.cfg.Redroid.Screen(spec.Screen); err != nil {
		return run, err
	}
	if _, _, err := p.cfg.Redroid.Image(spec.Android); err != nil {
		return run, err
	}
	if _, err := p.cfg.Redroid.RefreshRate(spec.RefreshRate); err != nil {
		return run, err
	}
	if spec.Location != "" && !slices.ContainsFunc(p.cfg.VPN.Offered(), func(l contract.Location) bool { return l.ID == spec.Location }) {
		return run, fmt.Errorf("%w: unknown location %q", contract.ErrInvalid, spec.Location)
	}
	quantity := func(field, v string) (resource.Quantity, error) {
		q, err := resource.ParseQuantity(v)
		if err != nil || q.Sign() <= 0 {
			return q, fmt.Errorf("%w: %s %q is not a positive quantity", contract.ErrInvalid, field, v)
		}
		return q, nil
	}
	if spec.Quota != "" {
		q, err := quantity("quota", spec.Quota)
		if err != nil {
			return run, err
		}
		run.dataLimit = q.Value()
	}
	if r := spec.Resources; r != nil {
		if r.Memory != "" {
			q, err := quantity("resources.memory", r.Memory)
			if err != nil {
				return run, err
			}
			run.mem = q.Value()
		}
		if r.CPU != "" {
			q, err := quantity("resources.cpu", r.CPU)
			if err != nil {
				return run, err
			}
			run.cpu = q.MilliValue() * 1_000_000
		}
	}
	return run, nil
}

func (p *Provider) device(ctx context.Context, r deviceRecord, runID string) contract.Device {
	d := contract.Device{ID: r.id, DeviceSpec: r.spec, State: contract.DeviceStopped, Snapshots: []contract.Snapshot{}, CreatedAt: r.created}
	if runID == "" {
		return d
	}
	s, err := p.Get(ctx, runID)
	if err != nil {
		return d
	}
	d.State, d.RunID, d.Run = contract.RunState(s.State), s.ID, &s
	if d.State == contract.DeviceFailed {
		d.Reason = s.Reason
	}
	return d
}

func (p *Provider) PutDevice(ctx context.Context, id string, spec contract.DeviceSpec) (contract.Device, error) {
	if err := contract.ValidDeviceID(id); err != nil {
		return contract.Device{}, err
	}
	if _, err := p.launchOf(spec); err != nil {
		return contract.Device{}, err
	}
	p.devMu.Lock()
	defer p.devMu.Unlock()
	recs, err := p.deviceRecords(ctx, id)
	if err != nil {
		return contract.Device{}, err
	}
	if _, ok := recs[id]; ok {
		p.mu.Lock()
		prev, had := p.state.Devices[id]
		p.state.Devices[id] = spec
		if err := saveState(p.cfg.StateFile, p.state); err != nil {
			if had {
				p.state.Devices[id] = prev
			} else {
				delete(p.state.Devices, id)
			}
			p.mu.Unlock()
			return contract.Device{}, err
		}
		p.mu.Unlock()
	} else {
		raw, err := json.Marshal(spec)
		if err != nil {
			return contract.Device{}, err
		}
		labels := map[string]string{
			labelManagedBy:  managedByValue,
			labelDevice:     id,
			labelDeviceSpec: string(raw),
			labelCreatedAt:  p.now().UTC().Format(time.RFC3339Nano),
		}
		if err := p.engine.CreateVolume(ctx, deviceVolume(id), labels); err != nil {
			return contract.Device{}, fmt.Errorf("create device volume: %w", err)
		}
	}
	return p.getDevice(ctx, id)
}

func (p *Provider) ListDevices(ctx context.Context) ([]contract.Device, error) {
	recs, err := p.deviceRecords(ctx, "")
	if err != nil {
		return nil, err
	}
	runs, err := p.deviceRuns(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Device, 0, len(recs))
	for _, r := range recs {
		out = append(out, p.device(ctx, r, runs[r.id]))
	}
	slices.SortFunc(out, func(a, b contract.Device) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (p *Provider) GetDevice(ctx context.Context, id string) (contract.Device, error) {
	return p.getDevice(ctx, id)
}

func (p *Provider) getDevice(ctx context.Context, id string) (contract.Device, error) {
	r, err := p.deviceRecord(ctx, id)
	if err != nil {
		return contract.Device{}, err
	}
	runs, err := p.deviceRuns(ctx)
	if err != nil {
		return contract.Device{}, err
	}
	return p.device(ctx, r, runs[id]), nil
}

func (p *Provider) StartDevice(ctx context.Context, id string) (contract.Device, error) {
	p.devMu.Lock()
	defer p.devMu.Unlock()
	r, err := p.deviceRecord(ctx, id)
	if err != nil {
		return contract.Device{}, err
	}
	run, err := p.launchOf(r.spec)
	if err != nil {
		return contract.Device{}, err
	}
	runs, err := p.deviceRuns(ctx)
	if err != nil {
		return contract.Device{}, err
	}
	if cur := runs[id]; cur != "" {
		d := p.device(ctx, r, cur)
		if d.State != contract.DeviceFailed {
			return d, nil
		}
		if err := p.Delete(ctx, cur); err != nil && !errors.Is(err, contract.ErrNotFound) {
			return contract.Device{}, err
		}
	}
	run.device, run.volume = id, deviceVolume(id)
	req := contract.CreateSession{
		Owner:       r.spec.Owner,
		Location:    r.spec.Location,
		Screen:      r.spec.Screen,
		Android:     r.spec.Android,
		RefreshRate: r.spec.RefreshRate,
	}
	s, err := p.create(ctx, req, run)
	if err != nil {
		return contract.Device{}, err
	}
	d := p.device(ctx, r, s.ID)
	if d.Run == nil {
		d.State, d.RunID, d.Run = contract.RunState(s.State), s.ID, &s
	}
	return d, nil
}

func (p *Provider) StopDevice(ctx context.Context, id string) (contract.Device, error) {
	p.devMu.Lock()
	defer p.devMu.Unlock()
	return p.stopDevice(ctx, id)
}

func (p *Provider) stopDevice(ctx context.Context, id string) (contract.Device, error) {
	r, err := p.deviceRecord(ctx, id)
	if err != nil {
		return contract.Device{}, err
	}
	runs, err := p.deviceRuns(ctx)
	if err != nil {
		return contract.Device{}, err
	}
	if cur := runs[id]; cur != "" {
		if err := p.Delete(ctx, cur); err != nil && !errors.Is(err, contract.ErrNotFound) {
			return contract.Device{}, err
		}
	}
	return p.device(ctx, r, ""), nil
}

func (p *Provider) DeleteDevice(ctx context.Context, id string) error {
	p.devMu.Lock()
	defer p.devMu.Unlock()
	if _, err := p.stopDevice(ctx, id); err != nil {
		return err
	}
	if err := p.engine.RemoveVolume(ctx, deviceVolume(id), true); err != nil {
		return fmt.Errorf("remove device volume: %w", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.state.Devices[id]; ok {
		delete(p.state.Devices, id)
		return saveState(p.cfg.StateFile, p.state)
	}
	return nil
}

func (p *Provider) CreateSnapshot(ctx context.Context, id string, _ contract.CreateSnapshot) (contract.Snapshot, error) {
	if _, err := p.deviceRecord(ctx, id); err != nil {
		return contract.Snapshot{}, err
	}
	return contract.Snapshot{}, fmt.Errorf("%w: snapshots of Docker devices", contract.ErrUnsupported)
}

func (p *Provider) RestoreSnapshot(ctx context.Context, id, _ string) (contract.Device, error) {
	if _, err := p.deviceRecord(ctx, id); err != nil {
		return contract.Device{}, err
	}
	return contract.Device{}, fmt.Errorf("%w: snapshots of Docker devices", contract.ErrUnsupported)
}
