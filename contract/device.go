package contract

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// Version is the contract's version. Adding a field keeps it; removing one
// or changing what one means raises it (decision #229).
const Version = 1

type DeviceMode string

const (
	DeviceAlwaysOn  DeviceMode = "always-on"
	DeviceOnDemand  DeviceMode = "on-demand"
	DeviceScheduled DeviceMode = "scheduled"
)

type DeviceRunState string

const (
	DeviceStopped  DeviceRunState = "stopped"
	DeviceStarting DeviceRunState = "starting"
	DeviceRunning  DeviceRunState = "running"
	DeviceStopping DeviceRunState = "stopping"
	DeviceFailed   DeviceRunState = "failed"
)

// DeviceSpec is what a persistent device is launched with. Changes to a
// running device apply at its next start.
type DeviceSpec struct {
	Name        string           `json:"name,omitempty"`
	Owner       string           `json:"owner" minLength:"1"`
	Mode        DeviceMode       `json:"mode,omitempty" enum:"always-on,on-demand,scheduled" doc:"how the caller powers the device; the provider stores it and acts on nothing but start and stop"`
	Android     string           `json:"android,omitempty" doc:"one of the provider's Android versions, which picks its image; empty takes the newest"`
	Screen      string           `json:"screen,omitempty" doc:"one of the provider's screens; empty takes the first"`
	RefreshRate int              `json:"refreshRate,omitempty" minimum:"0" doc:"one of the provider's display refresh rates in Hz; 0 takes the first"`
	Location    string           `json:"location,omitempty"`
	Quota       string           `json:"quota,omitempty" doc:"the size Android reports for its storage, a quantity such as 16Gi; empty takes the provider's"`
	Resources   *DeviceResources `json:"resources,omitempty" doc:"limits for the Android container; empty takes the provider's"`
}

type DeviceResources struct {
	Memory string `json:"memory,omitempty" doc:"a quantity such as 4Gi"`
	CPU    string `json:"cpu,omitempty" doc:"a quantity such as 2 or 1500m"`
	Swap   string `json:"swap,omitempty" doc:"swap the Android container may use on top of its memory, a quantity such as 2Gi; 0 turns swap off; needs a memory limit from the device or the provider; empty takes the provider's"`
}

// Device is a persistent device: its data outlives every run, and each start
// is a run that the Session endpoints (agent URL, touch) apply to.
type Device struct {
	ID string `json:"id"`
	DeviceSpec
	State     DeviceRunState `json:"state" enum:"stopped,starting,running,stopping,failed"`
	Reason    string         `json:"reason,omitempty"`
	RunID     string         `json:"runId,omitempty" doc:"the session of the current run; empty while stopped"`
	Run       *Session       `json:"run,omitempty" doc:"the current run"`
	Snapshots []Snapshot     `json:"snapshots"`
	CreatedAt time.Time      `json:"createdAt"`
}

type Snapshot struct {
	ID        string    `json:"id"`
	Label     string    `json:"label,omitempty"`
	Size      int64     `json:"size,omitempty" doc:"bytes; absent when the provider doesn't know"`
	CreatedAt time.Time `json:"createdAt"`
}

type CreateSnapshot struct {
	Label string `json:"label,omitempty"`
}

type DeviceList struct {
	Items []Device `json:"items"`
}

// RunState maps a run's session state to the device's.
func RunState(s SessionState) DeviceRunState {
	switch s {
	case StateReady:
		return DeviceRunning
	case StateStopping:
		return DeviceStopping
	case StateFailed:
		return DeviceFailed
	}
	return DeviceStarting
}

// DeviceProvider is the optional Devices extension of a Provider. A provider
// that doesn't implement it answers its endpoints with 501.
type DeviceProvider interface {
	PutDevice(ctx context.Context, id string, spec DeviceSpec) (Device, error)
	ListDevices(ctx context.Context) ([]Device, error)
	GetDevice(ctx context.Context, id string) (Device, error)
	DeleteDevice(ctx context.Context, id string) error
	StartDevice(ctx context.Context, id string) (Device, error)
	StopDevice(ctx context.Context, id string) (Device, error)
	CreateSnapshot(ctx context.Context, id string, req CreateSnapshot) (Snapshot, error)
	RestoreSnapshot(ctx context.Context, id, snapshot string) (Device, error)
	DeleteSnapshot(ctx context.Context, id, snapshot string) error
	// ExportSnapshot streams the snapshot as an archive (SnapshotManifest);
	// the caller closes it.
	ExportSnapshot(ctx context.Context, id, snapshot string) (io.ReadCloser, error)
	ImportSnapshot(ctx context.Context, id string, req ImportSnapshot, archive io.Reader) (Snapshot, error)
}

const devicePattern = "^[a-z0-9][a-z0-9-]{0,62}$"

var deviceID = regexp.MustCompile(devicePattern)

type deviceIDInput struct {
	ID string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,62}$"`
}

type putDeviceInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,62}$"`
	Body DeviceSpec
}

type createSnapshotInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,62}$"`
	Body CreateSnapshot
}

type snapshotInput struct {
	ID       string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,62}$"`
	Snapshot string `path:"snapshot" minLength:"1"`
}

type importSnapshotInput struct {
	ID    string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,62}$"`
	Label string `query:"label"`
	body  io.Reader
}

func (in *importSnapshotInput) Resolve(ctx huma.Context) []error {
	in.body = ctx.BodyReader()
	return nil
}

// ValidDeviceID reports whether id can name a device.
func ValidDeviceID(id string) error {
	if !deviceID.MatchString(id) {
		return fmt.Errorf("%w: device id %q must match %s", ErrInvalid, id, devicePattern)
	}
	return nil
}

func registerDevices(api huma.API, p Provider) {
	tags := []string{"devices"}
	dp, ok := p.(DeviceProvider)
	devices := func() (DeviceProvider, error) {
		if !ok {
			return nil, fmt.Errorf("%w: this provider has no persistent devices", ErrUnsupported)
		}
		return dp, nil
	}
	device := func(d Device, err error) (*body[Device], error) {
		if err != nil {
			return nil, toHuma(err)
		}
		if d.Snapshots == nil {
			d.Snapshots = []Snapshot{}
		}
		return &body[Device]{d}, nil
	}

	huma.Register(api, huma.Operation{OperationID: "listDevices", Method: http.MethodGet, Path: "/v1/devices", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*body[DeviceList], error) {
			dp, err := devices()
			if err != nil {
				return nil, toHuma(err)
			}
			items, err := dp.ListDevices(ctx)
			if err != nil {
				return nil, toHuma(err)
			}
			if items == nil {
				items = []Device{}
			}
			for i := range items {
				if items[i].Snapshots == nil {
					items[i].Snapshots = []Snapshot{}
				}
			}
			return &body[DeviceList]{DeviceList{Items: items}}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "putDevice", Method: http.MethodPut, Path: "/v1/devices/{id}", Tags: tags,
		Description: "Creates a persistent device, stopped, or changes one; a running device takes the change at its next start.",
	}, func(ctx context.Context, in *putDeviceInput) (*body[Device], error) {
		dp, err := devices()
		if err != nil {
			return nil, toHuma(err)
		}
		return device(dp.PutDevice(ctx, in.ID, in.Body))
	})

	huma.Register(api, huma.Operation{OperationID: "getDevice", Method: http.MethodGet, Path: "/v1/devices/{id}", Tags: tags},
		func(ctx context.Context, in *deviceIDInput) (*body[Device], error) {
			dp, err := devices()
			if err != nil {
				return nil, toHuma(err)
			}
			return device(dp.GetDevice(ctx, in.ID))
		})

	huma.Register(api, huma.Operation{
		OperationID: "deleteDevice", Method: http.MethodDelete, Path: "/v1/devices/{id}", Tags: tags, DefaultStatus: http.StatusNoContent,
		Description: "Stops the device and deletes it together with its data.",
	}, func(ctx context.Context, in *deviceIDInput) (*struct{}, error) {
		dp, err := devices()
		if err != nil {
			return nil, toHuma(err)
		}
		return nil, toHuma(dp.DeleteDevice(ctx, in.ID))
	})

	huma.Register(api, huma.Operation{
		OperationID: "startDevice", Method: http.MethodPost, Path: "/v1/devices/{id}/start", Tags: tags,
		Description: "Starts a run of the device on its data; a running device is left as it is.",
	}, func(ctx context.Context, in *deviceIDInput) (*body[Device], error) {
		dp, err := devices()
		if err != nil {
			return nil, toHuma(err)
		}
		return device(dp.StartDevice(ctx, in.ID))
	})

	huma.Register(api, huma.Operation{
		OperationID: "stopDevice", Method: http.MethodPost, Path: "/v1/devices/{id}/stop", Tags: tags,
		Description: "Ends the current run and keeps the device's data.",
	}, func(ctx context.Context, in *deviceIDInput) (*body[Device], error) {
		dp, err := devices()
		if err != nil {
			return nil, toHuma(err)
		}
		return device(dp.StopDevice(ctx, in.ID))
	})

	huma.Register(api, huma.Operation{
		OperationID: "createSnapshot", Method: http.MethodPost, Path: "/v1/devices/{id}/snapshots", Tags: tags, DefaultStatus: http.StatusCreated,
		Description: "Copies the stopped device's data into a new snapshot; 423 while the device has a run, 507 when the host would run short of disk.",
	}, func(ctx context.Context, in *createSnapshotInput) (*body[Snapshot], error) {
		dp, err := devices()
		if err != nil {
			return nil, toHuma(err)
		}
		s, err := dp.CreateSnapshot(ctx, in.ID, in.Body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[Snapshot]{s}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "restoreSnapshot", Method: http.MethodPost, Path: "/v1/devices/{id}/snapshots/{snapshot}/restore", Tags: tags,
		Description: "Replaces the stopped device's data with the snapshot's; 423 while the device has a run.",
	}, func(ctx context.Context, in *snapshotInput) (*body[Device], error) {
		dp, err := devices()
		if err != nil {
			return nil, toHuma(err)
		}
		return device(dp.RestoreSnapshot(ctx, in.ID, in.Snapshot))
	})

	archive := map[string]*huma.MediaType{SnapshotArchiveType: {Schema: &huma.Schema{Type: "string", Format: "binary"}}}
	huma.Register(api, huma.Operation{
		OperationID: "exportSnapshot", Method: http.MethodGet, Path: "/v1/devices/{id}/snapshots/{snapshot}/export", Tags: tags,
		Description: "Streams the snapshot as a zstd-compressed tar that starts with its manifest (.holtdroid-snapshot).",
		Responses:   map[string]*huma.Response{"200": {Description: "the archive", Content: archive}},
	}, func(ctx context.Context, in *snapshotInput) (*huma.StreamResponse, error) {
		dp, err := devices()
		if err != nil {
			return nil, toHuma(err)
		}
		rc, err := dp.ExportSnapshot(ctx, in.ID, in.Snapshot)
		if err != nil {
			return nil, toHuma(err)
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			defer rc.Close()
			hc.SetHeader("Content-Type", SnapshotArchiveType)
			if _, err := io.Copy(hc.BodyWriter(), rc); err != nil {
				panic(http.ErrAbortHandler)
			}
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "importSnapshot", Method: http.MethodPost, Path: "/v1/devices/{id}/snapshots/import", Tags: tags, DefaultStatus: http.StatusCreated,
		Description:     "Creates a snapshot of the device from an exported archive. 413 over the provider's size limit, 507 when the host would run short of disk.",
		RequestBody:     &huma.RequestBody{Required: true, Content: archive},
		BodyReadTimeout: -1,
	}, func(ctx context.Context, in *importSnapshotInput) (*body[Snapshot], error) {
		dp, err := devices()
		if err != nil {
			return nil, toHuma(err)
		}
		s, err := dp.ImportSnapshot(ctx, in.ID, ImportSnapshot{Label: in.Label}, in.body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[Snapshot]{s}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteSnapshot", Method: http.MethodDelete, Path: "/v1/devices/{id}/snapshots/{snapshot}", Tags: tags, DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *snapshotInput) (*struct{}, error) {
		dp, err := devices()
		if err != nil {
			return nil, toHuma(err)
		}
		return nil, toHuma(dp.DeleteSnapshot(ctx, in.ID, in.Snapshot))
	})
}

func devicePath(id string) string { return "/v1/devices/" + url.PathEscape(id) }

func (p *ProviderClient) PutDevice(ctx context.Context, id string, spec DeviceSpec) (Device, error) {
	var d Device
	err := p.c.do(ctx, http.MethodPut, devicePath(id), spec, &d)
	return d, err
}

func (p *ProviderClient) ListDevices(ctx context.Context) ([]Device, error) {
	var l DeviceList
	err := p.c.do(ctx, http.MethodGet, "/v1/devices", nil, &l)
	return l.Items, err
}

func (p *ProviderClient) GetDevice(ctx context.Context, id string) (Device, error) {
	var d Device
	err := p.c.do(ctx, http.MethodGet, devicePath(id), nil, &d)
	return d, err
}

func (p *ProviderClient) DeleteDevice(ctx context.Context, id string) error {
	return p.c.do(ctx, http.MethodDelete, devicePath(id), nil, nil)
}

func (p *ProviderClient) StartDevice(ctx context.Context, id string) (Device, error) {
	var d Device
	err := p.c.withTimeout(installTimeout).do(ctx, http.MethodPost, devicePath(id)+"/start", nil, &d)
	return d, err
}

func (p *ProviderClient) StopDevice(ctx context.Context, id string) (Device, error) {
	var d Device
	err := p.c.do(ctx, http.MethodPost, devicePath(id)+"/stop", nil, &d)
	return d, err
}

func snapshotPath(id, snapshot string) string {
	return devicePath(id) + "/snapshots/" + url.PathEscape(snapshot)
}

func (p *ProviderClient) CreateSnapshot(ctx context.Context, id string, req CreateSnapshot) (Snapshot, error) {
	var s Snapshot
	err := p.c.withTimeout(0).do(ctx, http.MethodPost, devicePath(id)+"/snapshots", req, &s)
	return s, err
}

func (p *ProviderClient) RestoreSnapshot(ctx context.Context, id, snapshot string) (Device, error) {
	var d Device
	err := p.c.withTimeout(0).do(ctx, http.MethodPost, snapshotPath(id, snapshot)+"/restore", nil, &d)
	return d, err
}

func (p *ProviderClient) DeleteSnapshot(ctx context.Context, id, snapshot string) error {
	return p.c.do(ctx, http.MethodDelete, snapshotPath(id, snapshot), nil, nil)
}

// ExportSnapshot streams the snapshot's archive; ctx bounds the whole transfer.
func (p *ProviderClient) ExportSnapshot(ctx context.Context, id, snapshot string) (io.ReadCloser, error) {
	resp, err := p.c.withTimeout(0).raw(ctx, http.MethodGet, snapshotPath(id, snapshot)+"/export", nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (p *ProviderClient) ImportSnapshot(ctx context.Context, id string, req ImportSnapshot, archive io.Reader) (Snapshot, error) {
	path := devicePath(id) + "/snapshots/import"
	if req.Label != "" {
		path += "?" + url.Values{"label": {req.Label}}.Encode()
	}
	resp, err := p.c.withTimeout(0).stream(ctx, http.MethodPost, path, SnapshotArchiveType, archive)
	if err != nil {
		return Snapshot{}, err
	}
	defer resp.Body.Close()
	var s Snapshot
	return s, json.NewDecoder(resp.Body).Decode(&s)
}
