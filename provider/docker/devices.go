package docker

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/holtdroid/holtdroid/contract"
)

const (
	labelDevice        = "holtdroid.device"
	labelDeviceSpec    = "holtdroid.device-spec"
	labelSnapshotOf    = "holtdroid.snapshot-of"
	labelSnapshot      = "holtdroid.snapshot"
	labelSnapshotLabel = "holtdroid.snapshot-label"
	labelSnapshotSize  = "holtdroid.snapshot-size"

	roleSnapshotHelper = "snapshot-helper"
	snapshotMarker     = ".holtdroid-snapshot"
)

func deviceVolume(id string) string { return "holtdroid-device-" + id }

func snapshotVolume(device, snapshot string) string {
	return "holtdroid-snapshot-" + device + "-" + snapshot
}

type deviceRecord struct {
	id        string
	spec      contract.DeviceSpec
	created   time.Time
	snapshots []contract.Snapshot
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
	snaps, err := p.engine.ListVolumes(ctx, map[string]string{labelManagedBy: managedByValue, labelSnapshotOf: id})
	if err != nil {
		return nil, fmt.Errorf("list snapshot volumes: %w", err)
	}
	for _, v := range snaps {
		r, ok := out[v.Labels[labelSnapshotOf]]
		if !ok || v.Labels[labelSnapshot] == "" {
			continue
		}
		size, _ := strconv.ParseInt(v.Labels[labelSnapshotSize], 10, 64)
		r.snapshots = append(r.snapshots, contract.Snapshot{
			ID:        v.Labels[labelSnapshot],
			Label:     v.Labels[labelSnapshotLabel],
			Size:      size,
			CreatedAt: parseTime(v.Labels[labelCreatedAt], p.now()),
		})
		out[r.id] = r
	}
	for id, r := range out {
		slices.SortFunc(r.snapshots, func(a, b contract.Snapshot) int { return a.CreatedAt.Compare(b.CreatedAt) })
		out[id] = r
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
		if r.Swap != "" {
			q, err := resource.ParseQuantity(r.Swap)
			if err != nil || q.Sign() < 0 {
				return run, fmt.Errorf("%w: resources.swap %q is not a quantity of zero or more", contract.ErrInvalid, r.Swap)
			}
			run.swap = new(q.Value())
		}
	}
	if run.swap != nil && cmp.Or(run.mem, p.memLimit) == 0 {
		return run, fmt.Errorf("%w: resources.swap needs a memory limit, from resources.memory or the provider's resources.limits.memory", contract.ErrInvalid)
	}
	return run, nil
}

func (p *Provider) device(ctx context.Context, r deviceRecord, runID string) contract.Device {
	d := contract.Device{ID: r.id, DeviceSpec: r.spec, State: contract.DeviceStopped, Snapshots: append([]contract.Snapshot{}, r.snapshots...), CreatedAt: r.created}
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
	l, err := p.lockDevice(id)
	if err != nil {
		return contract.Device{}, err
	}
	defer p.unlockDevice(id, l)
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
	l, err := p.lockDevice(id)
	if err != nil {
		return contract.Device{}, err
	}
	defer p.unlockDevice(id, l)
	r, err := p.deviceRecord(ctx, id)
	if err != nil {
		return contract.Device{}, err
	}
	if err := p.copyInFlight(ctx, id); err != nil {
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
	l, err := p.lockDevice(id)
	if err != nil {
		return contract.Device{}, err
	}
	defer p.unlockDevice(id, l)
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
	l, err := p.lockDevice(id)
	if err != nil {
		return err
	}
	defer p.unlockDevice(id, l)
	if err := p.copyInFlight(ctx, id); err != nil {
		return err
	}
	if _, err := p.stopDevice(ctx, id); err != nil {
		return err
	}
	r, err := p.deviceRecord(ctx, id)
	if err != nil {
		return err
	}
	for _, s := range r.snapshots {
		if err := p.engine.RemoveVolume(ctx, snapshotVolume(id, s.ID), true); err != nil {
			return fmt.Errorf("remove snapshot volume: %w", err)
		}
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

type deviceLock struct {
	mu      sync.Mutex
	refs    int
	copying bool
}

func (p *Provider) lockDevice(id string) (*deviceLock, error) {
	p.devMu.Lock()
	l := p.devLocks[id]
	if l == nil {
		l = &deviceLock{}
		p.devLocks[id] = l
	}
	if l.copying {
		p.devMu.Unlock()
		return nil, errCopying(id)
	}
	l.refs++
	p.devMu.Unlock()
	l.mu.Lock()
	p.devMu.Lock()
	copying := l.copying
	p.devMu.Unlock()
	if copying {
		p.unlockDevice(id, l)
		return nil, errCopying(id)
	}
	return l, nil
}

func (p *Provider) unlockDevice(id string, l *deviceLock) {
	l.mu.Unlock()
	p.devMu.Lock()
	defer p.devMu.Unlock()
	if l.refs--; l.refs == 0 {
		delete(p.devLocks, id)
	}
}

func (p *Provider) copyUnlocked(l *deviceLock, copyFn func() error) error {
	p.beginCopy(l)
	defer p.endCopy(l)
	return copyFn()
}

func (p *Provider) beginCopy(l *deviceLock) {
	p.devMu.Lock()
	l.copying = true
	p.devMu.Unlock()
	l.mu.Unlock()
}

func (p *Provider) endCopy(l *deviceLock) {
	l.mu.Lock()
	p.devMu.Lock()
	l.copying = false
	p.devMu.Unlock()
}

func errCopying(id string) error {
	return fmt.Errorf("%w: device %s has a snapshot copy in progress", contract.ErrBusy, id)
}

// stoppedDevice returns the device if it has no run; the device is locked.
func (p *Provider) stoppedDevice(ctx context.Context, id string) (deviceRecord, error) {
	r, err := p.deviceRecord(ctx, id)
	if err != nil {
		return r, err
	}
	runs, err := p.deviceRuns(ctx)
	if err != nil {
		return r, err
	}
	if runs[id] != "" {
		return r, fmt.Errorf("%w: device %s has a run; stop it first", contract.ErrBusy, id)
	}
	return r, p.copyInFlight(ctx, id)
}

// copyInFlight refuses a device whose helper outlived a provider restart and
// removes helpers that have finished; the device is locked.
func (p *Provider) copyInFlight(ctx context.Context, id string) error {
	helpers, err := p.engine.ListContainers(ctx, map[string]string{labelManagedBy: managedByValue, labelRole: roleSnapshotHelper, labelSnapshotOf: id})
	if err != nil {
		return fmt.Errorf("list snapshot helpers: %w", err)
	}
	for _, h := range helpers {
		if h.State == "running" {
			return errCopying(id)
		}
		if err := p.engine.RemoveContainer(ctx, h.ID, true, false); err != nil {
			return fmt.Errorf("remove snapshot helper: %w", err)
		}
	}
	return nil
}

func (p *Provider) CreateSnapshot(ctx context.Context, id string, req contract.CreateSnapshot) (contract.Snapshot, error) {
	l, err := p.lockDevice(id)
	if err != nil {
		return contract.Snapshot{}, err
	}
	defer p.unlockDevice(id, l)
	if _, err := p.stoppedDevice(ctx, id); err != nil {
		return contract.Snapshot{}, err
	}
	s := contract.Snapshot{ID: newSnapshotID(), Label: req.Label, CreatedAt: p.now().UTC()}
	err = p.copyUnlocked(l, func() error {
		pr, err := p.probe(ctx, id, deviceVolume(id), true)
		if err != nil {
			return err
		}
		release, err := p.reserveSpace(pr, pr.size)
		if err != nil {
			return err
		}
		defer release()
		s.Size = pr.size
		vol, err := p.createSnapshotVolume(ctx, id, s)
		if err != nil {
			return err
		}
		script := "cp -a /from/. /to/ && sync && " + markerScript(s.Size)
		if _, err := p.runHelper(ctx, id, script, []Mount{readOnly(deviceVolume(id), "/from"), writable(vol, "/to")}, ""); err != nil {
			p.removeVolume(ctx, vol)
			return err
		}
		return nil
	})
	if err != nil {
		return contract.Snapshot{}, fmt.Errorf("snapshot device %s: %w", id, err)
	}
	return s, nil
}

func newSnapshotID() string { return strings.ToLower(rand.Text()[:12]) }

func markerScript(size int64) string {
	return "printf %d " + strconv.FormatInt(size, 10) + " > /to/" + snapshotMarker + " && sync"
}

func readOnly(vol, target string) Mount {
	return Mount{Type: "volume", Source: vol, Target: target, ReadOnly: true}
}

func writable(vol, target string) Mount { return Mount{Type: "volume", Source: vol, Target: target} }

func (p *Provider) createSnapshotVolume(ctx context.Context, device string, s contract.Snapshot) (string, error) {
	vol := snapshotVolume(device, s.ID)
	labels := map[string]string{
		labelManagedBy:     managedByValue,
		labelSnapshotOf:    device,
		labelSnapshot:      s.ID,
		labelSnapshotLabel: s.Label,
		labelSnapshotSize:  strconv.FormatInt(s.Size, 10),
		labelCreatedAt:     s.CreatedAt.Format(time.RFC3339Nano),
	}
	if err := p.engine.CreateVolume(ctx, vol, labels); err != nil {
		return "", fmt.Errorf("create snapshot volume: %w", err)
	}
	return vol, nil
}

func (p *Provider) removeVolume(ctx context.Context, vol string) {
	if err := p.engine.RemoveVolume(context.WithoutCancel(ctx), vol, true); err != nil {
		p.log.Warn("remove failed snapshot volume", "volume", vol, "err", err)
	}
}

func (p *Provider) RestoreSnapshot(ctx context.Context, id, snapshot string) (contract.Device, error) {
	l, err := p.lockDevice(id)
	if err != nil {
		return contract.Device{}, err
	}
	defer p.unlockDevice(id, l)
	r, err := p.stoppedDevice(ctx, id)
	if err != nil {
		return contract.Device{}, err
	}
	if !slices.ContainsFunc(r.snapshots, func(s contract.Snapshot) bool { return s.ID == snapshot }) {
		return contract.Device{}, fmt.Errorf("%w: snapshot %s of device %s", contract.ErrNotFound, snapshot, id)
	}
	script := "test -f /from/" + snapshotMarker + " && find /to -mindepth 1 -delete && cp -a /from/. /to/ && rm -f /to/" + snapshotMarker + " && sync"
	mounts := []Mount{readOnly(snapshotVolume(id, snapshot), "/from"), writable(deviceVolume(id), "/to")}
	if err := p.copyUnlocked(l, func() error { _, err := p.runHelper(ctx, id, script, mounts, ""); return err }); err != nil {
		return contract.Device{}, fmt.Errorf("restore device %s from snapshot %s: %w", id, snapshot, err)
	}
	return p.device(ctx, r, ""), nil
}

func (p *Provider) DeleteSnapshot(ctx context.Context, id, snapshot string) error {
	l, err := p.lockDevice(id)
	if err != nil {
		return err
	}
	defer p.unlockDevice(id, l)
	r, err := p.deviceRecord(ctx, id)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(r.snapshots, func(s contract.Snapshot) bool { return s.ID == snapshot }) {
		return fmt.Errorf("%w: snapshot %s of device %s", contract.ErrNotFound, snapshot, id)
	}
	if err := p.copyInFlight(ctx, id); err != nil {
		return err
	}
	if err := p.engine.RemoveVolume(ctx, snapshotVolume(id, snapshot), true); err != nil {
		return fmt.Errorf("remove snapshot volume: %w", err)
	}
	return nil
}

// runHelper runs script in a throwaway container of the session image with
// mounts and returns the file readBack from the container, if given. It runs
// to the end even if the caller goes away, so a restore never stops halfway.
func (p *Provider) runHelper(ctx context.Context, device, script string, mounts []Mount, readBack string) ([]byte, error) {
	ctx = context.WithoutCancel(ctx)
	cid, err := p.createHelper(ctx, device, script, mounts)
	if err != nil {
		return nil, err
	}
	defer p.removeHelper(ctx, cid)
	if err := p.engine.StartContainer(ctx, cid); err != nil {
		return nil, fmt.Errorf("start helper container: %w", err)
	}
	code, err := p.engine.WaitContainer(ctx, cid)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, fmt.Errorf("helper container exited with code %d", code)
	}
	if readBack == "" {
		return nil, nil
	}
	return p.readFile(ctx, cid, readBack)
}

func (p *Provider) removeHelper(ctx context.Context, cid string) {
	if err := p.engine.RemoveContainer(context.WithoutCancel(ctx), cid, true, false); err != nil {
		p.log.Warn("remove helper container", "container", cid, "err", err)
	}
}

func (p *Provider) createHelper(ctx context.Context, device, script string, mounts []Mount) (string, error) {
	if p.cfg.ImagePullPolicy != pullNever {
		ok, err := p.engine.ImageExists(ctx, p.cfg.Image)
		if err != nil {
			return "", fmt.Errorf("check image %s: %w", p.cfg.Image, err)
		}
		if !ok {
			if err := p.engine.PullImage(ctx, p.cfg.Image); err != nil {
				return "", err
			}
		}
	}
	cid, err := p.engine.CreateContainer(ctx, "", ContainerCreate{
		Image:      p.cfg.Image,
		User:       "0",
		Entrypoint: []string{"/bin/sh", "-c"},
		Cmd:        []string{script},
		Labels:     map[string]string{labelManagedBy: managedByValue, labelRole: roleSnapshotHelper, labelSnapshotOf: device},
		HostConfig: HostConfig{NetworkMode: "none", Mounts: mounts},
	})
	if err != nil {
		return "", fmt.Errorf("create helper container: %w", err)
	}
	return cid, nil
}
