package docker_test

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"sigs.k8s.io/yaml"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/internal/api"
	"github.com/holtdroid/holtdroid/internal/config"
	"github.com/holtdroid/holtdroid/provider/docker"
	"github.com/holtdroid/holtdroid/secrets"
	"github.com/holtdroid/holtdroid/session"
	"github.com/holtdroid/holtdroid/vpn"
)

type fakeContainer struct {
	id       string
	name     string
	spec     docker.ContainerCreate
	state    string
	status   string
	ip       string
	network  string
	archives map[string][]byte
}

type fakeDocker struct {
	mu         sync.Mutex
	seq        int
	info       docker.DaemonInfo
	networks   map[string]docker.NetworkInfo
	images     map[string]bool
	containers map[string]*fakeContainer
	volumes    map[string]map[string]string
	volumeData map[string]string
	complete   map[string]bool
	unpacked   map[string][]tar.Header
	scripts    []string
	diskAvail  int64
	diskTotal  int64
	helperExit int64
	helperGate chan struct{} // closed to let a waiting snapshot helper finish
	helperWait chan string   // receives the device of a helper that started waiting
	pullHook   func(ctx context.Context, ref string) error
	failStart  string   // role whose StartContainer fails
	missing    []string // device paths missing on the host: StartContainer fails when one is requested
	nextIP     int
}

func newFakeDocker() *fakeDocker {
	return &fakeDocker{
		info: docker.DaemonInfo{
			Name:            "box-1",
			OperatingSystem: "Ubuntu 24.04 LTS",
			KernelVersion:   "6.8.0",
			Architecture:    "x86_64",
			NCPU:            8,
			MemTotal:        16 << 30,
			ServerVersion:   "27.3.1",
			SwapLimit:       true,
		},
		networks: map[string]docker.NetworkInfo{
			"holtdroid": {ID: "net-1", Name: "holtdroid", Driver: "bridge"},
			"bridge":    {ID: "net-0", Name: "bridge", Driver: "bridge"},
		},
		images: map[string]bool{
			session.DefaultImage:           true,
			session.DefaultAgentImage:      true,
			vpn.DefaultConfig().Image:      true,
			"ghcr.io/holtdroid/redroid:16": true,
		},
		containers: map[string]*fakeContainer{},
		volumes:    map[string]map[string]string{},
		volumeData: map[string]string{},
		complete:   map[string]bool{},
		unpacked:   map[string][]tar.Header{},
		diskAvail:  100 << 30,
		diskTotal:  200 << 30,
		nextIP:     10,
	}
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/v1.44")
	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.Method == http.MethodGet && path == "/info":
		f.mu.Lock()
		info := f.info
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(info)

	case r.Method == http.MethodGet && strings.HasPrefix(path, "/networks/"):
		name, _ := url.PathUnescape(strings.TrimPrefix(path, "/networks/"))
		f.mu.Lock()
		n, ok := f.networks[name]
		f.mu.Unlock()
		if !ok {
			http.Error(w, `{"message":"network not found"}`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(n)

	case r.Method == http.MethodGet && strings.HasPrefix(path, "/images/") && strings.HasSuffix(path, "/json"):
		ref := strings.TrimSuffix(strings.TrimPrefix(path, "/images/"), "/json")
		ref, _ = url.PathUnescape(ref)
		f.mu.Lock()
		ok := f.images[ref]
		f.mu.Unlock()
		if !ok {
			http.Error(w, `{"message":"no such image"}`, http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"Id":"sha256:abc"}`))

	case r.Method == http.MethodPost && path == "/images/create":
		ref := r.URL.Query().Get("fromImage")
		f.mu.Lock()
		hook := f.pullHook
		f.mu.Unlock()
		if hook != nil {
			if err := hook(r.Context(), ref); err != nil {
				if r.Context().Err() != nil {
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
		}
		f.mu.Lock()
		f.images[ref] = true
		f.mu.Unlock()
		_, _ = w.Write([]byte(`{"status":"Downloaded"}` + "\n"))

	case r.Method == http.MethodGet && path == "/containers/json":
		wantLabels := parseLabelFilters(r.URL.Query().Get("filters"))
		f.mu.Lock()
		out := []docker.ContainerSummary{}
		for _, c := range f.containers {
			if !matchLabels(c.spec.Labels, wantLabels) {
				continue
			}
			s := docker.ContainerSummary{
				ID:     c.id,
				Names:  []string{"/" + c.name},
				Image:  c.spec.Image,
				State:  c.state,
				Status: c.status,
				Labels: maps.Clone(c.spec.Labels),
			}
			if c.ip != "" && c.network != "" {
				s.NetworkSettings.Networks = map[string]docker.EndpointSettings{
					c.network: {IPAddress: c.ip},
				}
			}
			out = append(out, s)
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(out)

	case r.Method == http.MethodPost && path == "/containers/create":
		var spec docker.ContainerCreate
		if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		name := r.URL.Query().Get("name")
		f.mu.Lock()
		if !f.images[spec.Image] {
			f.mu.Unlock()
			http.Error(w, `{"message":"no such image"}`, http.StatusNotFound)
			return
		}
		f.seq++
		id := fmt.Sprintf("%064x", f.seq)
		netName := ""
		if spec.NetworkingConfig != nil {
			for k := range spec.NetworkingConfig.EndpointsConfig {
				netName = k
			}
		}
		f.containers[id] = &fakeContainer{
			id:       id,
			name:     name,
			spec:     spec,
			state:    "created",
			status:   "Created",
			network:  netName,
			archives: map[string][]byte{},
		}
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"Id": id})

	case r.Method == http.MethodPut && strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/archive"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/containers/"), "/archive")
		dest := r.URL.Query().Get("path")
		data, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"message":"read archive"}`, http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		c, ok := f.containers[id]
		if ok {
			if vol := c.mountAt(dest); vol != "" {
				f.unpack(vol, data)
			} else {
				c.archives[dest] = data
			}
		}
		f.mu.Unlock()
		if !ok {
			http.Error(w, `{"message":"no such container"}`, http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)

	case r.Method == http.MethodGet && strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/archive"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/containers/"), "/archive")
		src := r.URL.Query().Get("path")
		f.mu.Lock()
		var out []byte
		if c, ok := f.containers[id]; ok {
			out = f.archive(c, src)
		}
		f.mu.Unlock()
		if out == nil {
			http.Error(w, `{"message":"no such file"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/x-tar")
		_, _ = w.Write(out)

	case r.Method == http.MethodPost && strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/start"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/containers/"), "/start")
		f.mu.Lock()
		c, ok := f.containers[id]
		if !ok {
			f.mu.Unlock()
			http.Error(w, `{"message":"no such container"}`, http.StatusNotFound)
			return
		}
		for _, d := range c.spec.HostConfig.Devices {
			if slices.Contains(f.missing, d.PathOnHost) {
				f.mu.Unlock()
				http.Error(w, fmt.Sprintf(`{"message":"error gathering device information while adding custom device \"%s\": no such file or directory"}`, d.PathOnHost), http.StatusInternalServerError)
				return
			}
		}
		if f.failStart != "" && c.spec.Labels["holtdroid.role"] == f.failStart {
			f.mu.Unlock()
			http.Error(w, `{"message":"boom on start"}`, http.StatusInternalServerError)
			return
		}
		c.state = "running"
		c.status = "Up 1 second"
		if c.network != "" && c.ip == "" {
			c.ip = fmt.Sprintf("172.30.0.%d", f.nextIP)
			f.nextIP++
		}
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)

	case r.Method == http.MethodPost && strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/wait"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/containers/"), "/wait")
		f.mu.Lock()
		c, ok := f.containers[id]
		if !ok {
			f.mu.Unlock()
			http.Error(w, `{"message":"no such container"}`, http.StatusNotFound)
			return
		}
		if gate, wait := f.helperGate, f.helperWait; gate != nil && c.spec.Labels["holtdroid.role"] == "snapshot-helper" {
			f.mu.Unlock()
			if wait != nil {
				wait <- c.spec.Labels["holtdroid.snapshot-of"]
			}
			select {
			case <-gate:
			case <-r.Context().Done():
				return
			}
			f.mu.Lock()
		}
		code := f.runHelper(c)
		c.state, c.status = "exited", "Exited"
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]int64{"StatusCode": code})

	case r.Method == http.MethodDelete && strings.HasPrefix(path, "/containers/"):
		id := strings.TrimPrefix(path, "/containers/")
		f.mu.Lock()
		_, ok := f.containers[id]
		delete(f.containers, id)
		f.mu.Unlock()
		if !ok {
			http.Error(w, `{"message":"no such container"}`, http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	case r.Method == http.MethodGet && strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/json"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/containers/"), "/json")
		f.mu.Lock()
		c, ok := f.containers[id]
		if !ok {
			f.mu.Unlock()
			http.Error(w, `{"message":"no such container"}`, http.StatusNotFound)
			return
		}
		var resp docker.ContainerInspect
		resp.ID = c.id
		resp.Name = "/" + c.name
		resp.Config.Image = c.spec.Image
		resp.Config.Labels = maps.Clone(c.spec.Labels)
		resp.State.Status = c.state
		resp.State.Running = c.state == "running"
		if c.network != "" {
			resp.NetworkSettings.Networks = map[string]docker.EndpointSettings{
				c.network: {IPAddress: c.ip},
			}
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(resp)

	case r.Method == http.MethodPost && path == "/volumes/create":
		var body struct {
			Name   string            `json:"Name"`
			Labels map[string]string `json:"Labels"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.volumes[body.Name] = body.Labels
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(body)

	case r.Method == http.MethodGet && path == "/volumes":
		wantLabels := parseLabelFilters(r.URL.Query().Get("filters"))
		f.mu.Lock()
		vols := []docker.VolumeSummary{}
		for name, l := range f.volumes {
			if matchLabels(l, wantLabels) {
				vols = append(vols, docker.VolumeSummary{Name: name, Labels: maps.Clone(l)})
			}
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"Volumes": vols})

	case r.Method == http.MethodDelete && strings.HasPrefix(path, "/volumes/"):
		name := strings.TrimPrefix(path, "/volumes/")
		f.mu.Lock()
		_, ok := f.volumes[name]
		delete(f.volumes, name)
		delete(f.volumeData, name)
		delete(f.complete, name)
		f.mu.Unlock()
		if !ok {
			http.Error(w, `{"message":"no such volume"}`, http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		http.Error(w, "unhandled: "+r.Method+" "+path, http.StatusNotFound)
	}
}

func (c *fakeContainer) mountAt(target string) string {
	for _, m := range c.spec.HostConfig.Mounts {
		if m.Target == target {
			return m.Source
		}
	}
	return ""
}

// tarOf writes files; a regular file's Linkname is its content.
func tarOf(files ...tar.Header) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, h := range files {
		var data string
		if h.Typeflag == tar.TypeReg {
			data, h.Linkname = h.Linkname, ""
			h.Size = int64(len(data))
		}
		_ = tw.WriteHeader(&h)
		_, _ = tw.Write([]byte(data))
	}
	_ = tw.Close()
	return buf.Bytes()
}

// archive answers GET /archive: a file a helper wrote, a snapshot's marker
// or a whole volume as one file "data"; f.mu is held.
func (f *fakeDocker) archive(c *fakeContainer, src string) []byte {
	if data, ok := c.archives[src]; ok {
		return tarOf(tar.Header{Name: pathpkg.Base(src), Typeflag: tar.TypeReg, Mode: 0o644, Linkname: string(data)})
	}
	if vol := c.mountAt(pathpkg.Dir(src)); vol != "" && pathpkg.Base(src) == ".holtdroid-snapshot" {
		if !f.complete[vol] {
			return nil
		}
		return tarOf(tar.Header{Name: ".holtdroid-snapshot", Typeflag: tar.TypeReg, Mode: 0o600})
	}
	vol := c.mountAt(src)
	if vol == "" {
		return nil
	}
	base := pathpkg.Base(src)
	files := []tar.Header{
		{Name: base + "/", Typeflag: tar.TypeDir, Mode: 0o771, Uid: 1000, Gid: 1000},
		{Name: base + "/data", Typeflag: tar.TypeReg, Mode: 0o600, Uid: 10123, Gid: 10123, Linkname: f.volumeData[vol]},
		{Name: base + "/link", Typeflag: tar.TypeSymlink, Mode: 0o777, Linkname: "/data/data"},
		{Name: base + "/hard", Typeflag: tar.TypeLink, Mode: 0o600, Linkname: base + "/data"},
	}
	if f.complete[vol] {
		files = append(files, tar.Header{Name: base + "/.holtdroid-snapshot", Typeflag: tar.TypeReg, Mode: 0o600})
	}
	return tarOf(files...)
}

// unpack plays PUT /archive into a volume; f.mu is held.
func (f *fakeDocker) unpack(vol string, data []byte) {
	tr := tar.NewReader(bytes.NewReader(data))
	f.unpacked[vol] = nil
	for {
		h, err := tr.Next()
		if err != nil {
			return
		}
		if h.Name == "data" {
			raw, _ := io.ReadAll(tr)
			f.volumeData[vol] = string(raw)
		}
		f.unpacked[vol] = append(f.unpacked[vol], *h)
	}
}

// runHelper plays a snapshot helper's script on volumeData; f.mu is held.
func (f *fakeDocker) runHelper(c *fakeContainer) int64 {
	if f.helperExit != 0 {
		return f.helperExit
	}
	from, to := c.mountAt("/from"), c.mountAt("/to")
	if len(c.spec.Cmd) != 1 {
		return 125
	}
	script := c.spec.Cmd[0]
	f.scripts = append(f.scripts, script)
	switch {
	case strings.Contains(script, "df -B1"):
		if _, ok := f.volumes[from]; !ok {
			return 1
		}
		size := 0
		if strings.Contains(script, "du -sb") {
			size = len(f.volumeData[from])
		}
		c.archives["/probe"] = fmt.Appendf(nil, "%d\n%d %d\n", size, f.diskAvail, f.diskTotal)
		return 0
	case from == "" && strings.Contains(script, ".holtdroid-snapshot"):
		if _, ok := f.volumes[to]; !ok {
			return 1
		}
		f.complete[to] = true
		return 0
	}
	if _, ok := f.volumes[to]; !ok || from == "" {
		return 125
	}
	if strings.Contains(script, "find /to") {
		if !f.complete[from] {
			return 1
		}
		f.volumeData[to] = f.volumeData[from]
		return 0
	}
	f.volumeData[to], f.complete[to] = f.volumeData[from], true
	return 0
}

func parseLabelFilters(raw string) map[string]string {
	out := map[string]string{}
	if raw == "" {
		return out
	}
	var m map[string][]string
	if json.Unmarshal([]byte(raw), &m) != nil {
		return out
	}
	for _, entry := range m["label"] {
		k, v, _ := strings.Cut(entry, "=")
		out[k] = v
	}
	return out
}

func matchLabels(got, want map[string]string) bool {
	for k, v := range want {
		gv, ok := got[k]
		if !ok || (v != "" && gv != v) {
			return false
		}
	}
	return true
}

func (f *fakeDocker) byRoleLocked(role string) bool {
	for _, c := range f.containers {
		if c.spec.Labels["holtdroid.role"] == role {
			return true
		}
	}
	return false
}

func (f *fakeDocker) byRole(role string) *fakeContainer {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.containers {
		if c.spec.Labels["holtdroid.role"] == role {
			return c
		}
	}
	return nil
}

type fakeSecrets map[secrets.Ref]string

func (s fakeSecrets) Resolve(_ context.Context, ref secrets.Ref) (string, error) {
	v, ok := s[ref]
	if !ok {
		return "", fmt.Errorf("missing secret %s", ref)
	}
	return v, nil
}

// roundTripFunc routes agent HTTP calls to an in-process test handler.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func newTestProvider(t *testing.T, fd *fakeDocker, mutate func(*docker.Config), opts ...docker.Option) *docker.Provider {
	t.Helper()
	srv := httptest.NewServer(fd)
	t.Cleanup(srv.Close)

	client, err := docker.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg := docker.DefaultConfig()
	cfg.Network = "holtdroid"
	cfg.Slots = 2
	cfg.Names = []string{"Fox", "Owl"}
	cfg.StateFile = filepath.Join(t.TempDir(), "state.json")
	if mutate != nil {
		mutate(&cfg)
	}
	allOpts := append([]docker.Option{
		docker.WithBinderMajor(func() (int64, error) { return 247, nil }),
		docker.WithRoot(fstest.MapFS{}),
	}, opts...)
	p, err := docker.New(t.Context(), cfg, client, fakeSecrets{}, allOpts...)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDockerProviderRoundTrip(t *testing.T) {
	fd := newFakeDocker()
	agentState := contract.StateBooting
	var installed contract.Install
	agentHC := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/v1/state":
				_ = json.NewEncoder(rec).Encode(contract.StatusEvent{State: agentState})
			case r.Method == http.MethodPost && r.URL.Path == "/v1/install":
				_ = json.NewDecoder(r.Body).Decode(&installed)
				rec.WriteHeader(http.StatusNoContent)
			default:
				rec.WriteHeader(http.StatusNotFound)
			}
			return rec.Result(), nil
		}),
	}
	stateFile := filepath.Join(t.TempDir(), "state.json")
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	p := newTestProvider(t, fd, func(c *docker.Config) {
		c.Slots = 1
		c.StateFile = stateFile
	}, docker.WithClock(func() time.Time { return now }), docker.WithHTTPClient(agentHC))

	mux := http.NewServeMux()
	contract.RegisterProvider(humago.New(mux, huma.DefaultConfig("docker", "v1")), p)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := contract.NewProviderClient(srv.URL, nil)
	ctx := t.Context()

	caps, err := c.Capabilities(ctx)
	if err != nil || caps.Kind != "emulator" || caps.Display != contract.DisplayScrcpy || !caps.WebView || !caps.WebDriver {
		t.Fatalf("capabilities = %+v, %v", caps, err)
	}

	s, err := c.Create(ctx, contract.CreateSession{
		ArtifactURL: "http://api:8081/internal/artifacts/abc",
		ArtifactRef: "local/app.apk@1",
		Package:     "com.example.app",
		Owner:       "local",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if s.Slot != "box-1-1" || s.SlotLabel != "Fox" || s.AgentURL == "" || s.TunnelURL == "" {
		t.Fatalf("session = %+v", s)
	}

	android := fd.byRole(session.ContainerAndroid)
	agent := fd.byRole(session.ContainerAgent)
	if android == nil || agent == nil {
		t.Fatalf("expected android and agent containers")
	}
	if android.spec.HostConfig.Privileged || !slices.Contains(android.spec.HostConfig.CapAdd, "MKNOD") ||
		!slices.Contains(android.spec.HostConfig.DeviceCgroupRules, "c 247:* rwm") ||
		!slices.Contains(android.spec.HostConfig.DeviceCgroupRules, "b 7:* rwm") ||
		android.spec.HostConfig.CgroupnsMode != "private" {
		t.Fatalf("android host config = %+v", android.spec.HostConfig)
	}
	if agent.spec.HostConfig.NetworkMode != "container:"+android.id {
		t.Fatalf("agent network_mode = %q, want container:%s", agent.spec.HostConfig.NetworkMode, android.id)
	}
	if !slices.Contains(agent.spec.Env, "HOLTDROID_CONTAINERID="+android.id) {
		t.Fatalf("agent env missing HOLTDROID_CONTAINERID: %v", agent.spec.Env)
	}

	if _, err := c.Create(ctx, contract.CreateSession{
		ArtifactURL: "http://api:8081/internal/artifacts/abc",
		ArtifactRef: "local/app.apk@1",
		Package:     "com.example.app",
		Owner:       "local",
	}); !errors.Is(err, contract.ErrNoCapacity) {
		t.Fatalf("second create = %v, want ErrNoCapacity", err)
	}

	if _, err := c.Install(ctx, s.ID, contract.Install{ArtifactURL: "http://api/y", ArtifactRef: "local/y@2"}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("install before ready = %v, want ErrInvalid", err)
	}

	agentState = contract.StateReady
	got, err := c.Get(ctx, s.ID)
	if err != nil || got.State != contract.StateReady {
		t.Fatalf("get ready = %+v, %v", got, err)
	}

	updated, err := c.Install(ctx, s.ID, contract.Install{ArtifactURL: "http://api/y", ArtifactRef: "local/y@2", KeepData: true})
	if err != nil || updated.ArtifactRef != "local/y@2" || installed.ArtifactRef != "local/y@2" {
		t.Fatalf("install = %+v, installed=%+v, err=%v", updated, installed, err)
	}

	at := now.Add(5 * time.Minute)
	if err := c.Touch(ctx, s.ID, at); err != nil {
		t.Fatal(err)
	}
	if err := c.SetMaintenance(ctx, contract.SetMaintenance{Slot: "box-1-1", Enabled: true, Reason: "upgrade", By: "admin"}); err != nil {
		t.Fatal(err)
	}

	// Simulate provider restart: new Provider reads sessions from Docker labels
	// and mutable fields/maintenance from stateFile.
	p2 := newTestProvider(t, fd, func(c *docker.Config) {
		c.Slots = 1
		c.StateFile = stateFile
	}, docker.WithHTTPClient(agentHC))
	got2, err := p2.Get(ctx, s.ID)
	if err != nil || got2.ArtifactRef != "local/y@2" || !got2.LastActivity.Equal(at) {
		t.Fatalf("after restart: %+v, %v", got2, err)
	}
	inv, err := p2.Inventory(ctx)
	if err != nil || len(inv.Devices) != 1 || inv.Devices[0].Session != s.ID ||
		inv.Devices[0].Host == nil || inv.Devices[0].Host.Runtime != "docker://27.3.1" ||
		inv.Devices[0].Slot.Maintenance == nil || inv.Devices[0].Slot.Maintenance.Reason != "upgrade" {
		t.Fatalf("inventory after restart = %+v, %v", inv, err)
	}

	if err := c.Delete(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, s.ID); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("get after delete = %v, want ErrNotFound", err)
	}
	fd.mu.Lock()
	leftContainers, leftVolumes := len(fd.containers), len(fd.volumes)
	fd.mu.Unlock()
	if leftContainers != 0 || leftVolumes != 0 {
		t.Fatalf("leaked resources after delete: containers=%d volumes=%d", leftContainers, leftVolumes)
	}
}

func TestDockerProviderVPN(t *testing.T) {
	fd := newFakeDocker()
	p := newTestProvider(t, fd, func(c *docker.Config) {
		c.VPN.Locations = []vpn.Location{{
			ID:       "pl",
			Label:    "Poland",
			Outbound: map[string]any{"type": "socks", "server": "vpn-gw", "server_port": 1080},
		}}
	})

	s, err := p.Create(t.Context(), contract.CreateSession{
		ArtifactURL:  "http://api:8081/internal/artifacts/abc",
		ArtifactRef:  "local/app.apk@1",
		Package:      "com.example.app",
		Owner:        "local",
		Location:     "pl",
		InspectHTTPS: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	vpnCtr := fd.byRole(session.ContainerVPN)
	android := fd.byRole(session.ContainerAndroid)
	agent := fd.byRole(session.ContainerAgent)
	if vpnCtr == nil || android == nil || agent == nil {
		t.Fatalf("expected vpn, android and agent containers")
	}
	if android.spec.HostConfig.NetworkMode != "container:"+vpnCtr.id || agent.spec.HostConfig.NetworkMode != "container:"+vpnCtr.id {
		t.Fatalf("network modes: android=%q agent=%q want container:%s", android.spec.HostConfig.NetworkMode, agent.spec.HostConfig.NetworkMode, vpnCtr.id)
	}
	if !slices.Contains(agent.spec.HostConfig.CapAdd, "NET_ADMIN") {
		t.Fatalf("agent missing NET_ADMIN with VPN: %v", agent.spec.HostConfig.CapAdd)
	}
	if !strings.Contains(s.AgentURL, vpnCtr.ip) {
		t.Fatalf("agentURL = %q, want vpn ip %s", s.AgentURL, vpnCtr.ip)
	}
	rawTar := vpnCtr.archives["/etc"]
	if len(rawTar) == 0 {
		t.Fatal("vpn config archive was not uploaded")
	}
	tr := tar.NewReader(bytes.NewReader(rawTar))
	if dir, err := tr.Next(); err != nil || dir.Typeflag != tar.TypeDir || dir.Name != "sing-box/" {
		t.Fatalf("archive dir header = %+v, %v", dir, err)
	}
	hdr, err := tr.Next()
	if err != nil || hdr.Name != "sing-box/"+session.VPNConfigKey || hdr.Mode != 0o600 {
		t.Fatalf("archive header = %+v, %v", hdr, err)
	}
	cfgBytes, _ := io.ReadAll(tr)
	if !strings.Contains(string(cfgBytes), "vpn-gw") {
		t.Fatalf("sing-box config missing outbound server: %s", cfgBytes)
	}
}

func TestDockerProviderAsyncImagePull(t *testing.T) {
	fd := newFakeDocker()
	delete(fd.images, session.DefaultImage)

	started := make(chan struct{})
	release := make(chan struct{})
	fd.pullHook = func(ctx context.Context, _ string) error {
		select {
		case <-started:
		default:
			close(started)
		}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	fastHC := &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			_ = json.NewEncoder(rec).Encode(contract.StatusEvent{State: contract.StateBooting})
			return rec.Result(), nil
		}),
	}
	p := newTestProvider(t, fd, nil, docker.WithHTTPClient(fastHC))
	s, err := p.Create(t.Context(), contract.CreateSession{
		ArtifactURL: "http://api:8081/internal/artifacts/abc",
		ArtifactRef: "local/app.apk@1",
		Package:     "com.example.app",
		Owner:       "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.State != contract.StateProvisioning || !strings.Contains(s.Detail, "Pulling") {
		t.Fatalf("provisioning session = %+v", s)
	}

	<-started
	capNow, err := p.Capacity(t.Context())
	if err != nil || capNow.Free() != 1 {
		t.Fatalf("capacity while pulling = %+v, %v", capNow, err)
	}

	close(release)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		got, err := p.Get(t.Context(), s.ID)
		if err == nil && got.State == contract.StateBooting && got.AgentURL != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	got, err := p.Get(t.Context(), s.ID)
	if err != nil || got.State != contract.StateBooting || got.AgentURL == "" {
		t.Fatalf("session did not start after pull: %+v, %v", got, err)
	}

	// Cancel a second pull mid-flight and confirm the slot frees immediately.
	delete(fd.images, session.DefaultImage)
	started2 := make(chan struct{})
	cancelled := make(chan struct{})
	fd.pullHook = func(ctx context.Context, _ string) error {
		close(started2)
		<-ctx.Done()
		close(cancelled)
		return ctx.Err()
	}
	s2, err := p.Create(t.Context(), contract.CreateSession{
		ArtifactURL: "http://api:8081/internal/artifacts/abc",
		ArtifactRef: "local/app.apk@1",
		Package:     "com.example.app",
		Owner:       "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started2
	if err := p.Delete(t.Context(), s2.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("pull context was not cancelled on Delete")
	}
	if capAfter, err := p.Capacity(t.Context()); err != nil || capAfter.Free() != 1 {
		t.Fatalf("capacity after cancel = %+v, %v", capAfter, err)
	}
}

func TestDockerProviderPrivilegedAndGuestGPU(t *testing.T) {
	fd := newFakeDocker()
	p := newTestProvider(t, fd, func(c *docker.Config) {
		c.Redroid.Privileged = true
		c.Redroid.GPU = ""
	})
	if _, err := p.Create(t.Context(), contract.CreateSession{
		ArtifactURL: "http://api:8081/internal/artifacts/abc",
		ArtifactRef: "local/app.apk@1",
		Package:     "com.example.app",
		Owner:       "local",
	}); err != nil {
		t.Fatal(err)
	}
	android := fd.byRole(session.ContainerAndroid)
	if !android.spec.HostConfig.Privileged || !slices.Contains(android.spec.Cmd, "androidboot.redroid_gpu_mode=guest") {
		t.Fatalf("android spec = %+v", android.spec)
	}
}

func TestDockerProviderRefreshRate(t *testing.T) {
	fd := newFakeDocker()
	p := newTestProvider(t, fd, nil)
	req := contract.CreateSession{
		ArtifactURL: "http://api:8081/internal/artifacts/abc",
		ArtifactRef: "local/app.apk@1",
		Package:     "com.example.app",
		Owner:       "local",
		RefreshRate: 45,
	}
	if _, err := p.Create(t.Context(), req); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("a refresh rate not offered: %v", err)
	}
	req.RefreshRate = 60
	s, err := p.Create(t.Context(), req)
	if err != nil || s.Capabilities == nil || s.Capabilities.RefreshRate != 60 {
		t.Fatalf("create %+v, %v", s, err)
	}
	android := fd.byRole(session.ContainerAndroid)
	if !slices.Contains(android.spec.Cmd, "androidboot.redroid_fps=60") || android.spec.Labels["holtdroid.refresh-rate"] != "60" {
		t.Fatalf("android spec = %+v", android.spec)
	}
	restarted := newTestProvider(t, fd, nil)
	got, err := restarted.Get(t.Context(), s.ID)
	if err != nil || got.Capabilities == nil || got.Capabilities.RefreshRate != 60 {
		t.Fatalf("after a restart %+v, %v", got, err)
	}
}

func TestDockerProviderARM64AndAutoGPUFallback(t *testing.T) {
	fd := newFakeDocker()
	fd.info.Architecture = "aarch64"
	fd.missing = []string{"/dev/dri/renderD128"}
	p := newTestProvider(t, fd, nil)

	caps, err := p.Capabilities(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(caps.ABIs, []string{"arm64-v8a"}) {
		t.Fatalf("arm64 ABIs = %v", caps.ABIs)
	}
	s, err := p.Create(t.Context(), contract.CreateSession{
		ArtifactURL: "http://api:8081/internal/artifacts/abc",
		ArtifactRef: "local/app.apk@1",
		Package:     "com.example.app",
		Owner:       "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Capabilities.ABIs, []string{"arm64-v8a"}) {
		t.Fatalf("session arm64 ABIs = %v", s.Capabilities.ABIs)
	}
	android := fd.byRole(session.ContainerAndroid)
	if android == nil || !slices.Contains(android.spec.Cmd, "androidboot.redroid_gpu_mode=guest") {
		t.Fatalf("expected guest gpu fallback, got %+v", android)
	}
	if !slices.ContainsFunc(android.spec.HostConfig.Devices, func(d docker.DeviceMapping) bool { return d.PathOnHost == session.DMAHeap }) {
		t.Fatalf("software rendering without the DMA-BUF heap: %+v", android.spec.HostConfig.Devices)
	}
}

func TestDockerProviderDMAHeap(t *testing.T) {
	for _, tc := range []struct {
		name     string
		missing  []string
		wantGPU  bool
		wantHeap bool
	}{
		{name: "gpu", wantGPU: true},
		{name: "no gpu", missing: []string{"/dev/dri/renderD128"}, wantHeap: true},
		{name: "no gpu and no heap", missing: []string{"/dev/dri/renderD128", session.DMAHeap}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fd := newFakeDocker()
			fd.missing = tc.missing
			p := newTestProvider(t, fd, nil)
			if _, err := p.Create(t.Context(), contract.CreateSession{
				ArtifactURL: "http://api:8081/internal/artifacts/abc",
				ArtifactRef: "local/app.apk@1",
				Package:     "com.example.app",
				Owner:       "local",
			}); err != nil {
				t.Fatal(err)
			}
			devices := fd.byRole(session.ContainerAndroid).spec.HostConfig.Devices
			has := func(path string) bool {
				return slices.ContainsFunc(devices, func(d docker.DeviceMapping) bool { return d.PathOnHost == path })
			}
			if has("/dev/dri/renderD128") != tc.wantGPU || has(session.DMAHeap) != tc.wantHeap {
				t.Fatalf("devices = %+v", devices)
			}
		})
	}
}

func TestDockerProviderCreateRollback(t *testing.T) {
	fd := newFakeDocker()
	fd.failStart = session.ContainerAgent
	p := newTestProvider(t, fd, nil)

	if _, err := p.Create(t.Context(), contract.CreateSession{
		ArtifactURL: "http://api:8081/internal/artifacts/abc",
		ArtifactRef: "local/app.apk@1",
		Package:     "com.example.app",
		Owner:       "local",
	}); err == nil {
		t.Fatal("expected start failure")
	}
	fd.mu.Lock()
	leftContainers, leftVolumes := len(fd.containers), len(fd.volumes)
	fd.mu.Unlock()
	if leftContainers != 0 || leftVolumes != 0 {
		t.Fatalf("rollback leaked resources: containers=%d volumes=%d", leftContainers, leftVolumes)
	}
}

func TestComposeConfigsValidate(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "deploy", "docker", "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var compose struct {
		Configs map[string]struct {
			Content string `json:"content"`
		} `json:"configs"`
	}
	if err := yaml.Unmarshal(raw, &compose); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()

	apiPath := filepath.Join(dir, "api.yaml")
	if err := os.WriteFile(apiPath, []byte(compose.Configs["api-config"].Content), 0o600); err != nil {
		t.Fatal(err)
	}
	apiCfg := api.DefaultConfig()
	if err := config.Load(apiPath, apiCfg, &apiCfg); err != nil {
		t.Fatalf("load api-config: %v", err)
	}
	if err := apiCfg.Validate(); err != nil {
		t.Fatalf("validate api-config: %v", err)
	}
	if apiCfg.Auth.Mode != "none" || apiCfg.Database.Type != "sqlite" || apiCfg.Storage.Type != "filesystem" {
		t.Fatalf("unexpected api-config: auth=%s db=%s storage=%s", apiCfg.Auth.Mode, apiCfg.Database.Type, apiCfg.Storage.Type)
	}

	provPath := filepath.Join(dir, "provider-docker.yaml")
	if err := os.WriteFile(provPath, []byte(compose.Configs["provider-docker-config"].Content), 0o600); err != nil {
		t.Fatal(err)
	}
	provCfg := docker.DefaultConfig()
	if err := config.Load(provPath, provCfg, &provCfg); err != nil {
		t.Fatalf("load provider-docker-config: %v", err)
	}
	if err := provCfg.Validate(); err != nil {
		t.Fatalf("validate provider-docker-config: %v", err)
	}
}

func TestResourceSwapLimits(t *testing.T) {
	for _, tt := range []struct {
		name  string
		res   map[string]string
		agent map[string]string
		ok    bool
	}{
		{"swap on android", map[string]string{"memory": "2Gi", "swap": "2Gi"}, nil, true},
		{"negative swap", map[string]string{"memory": "2Gi", "swap": "-1"}, nil, false},
		{"swap without memory", map[string]string{"swap": "2Gi"}, nil, false},
		{"zero swap without memory", map[string]string{"swap": "0"}, nil, true},
		{"swap on agent", nil, map[string]string{"memory": "1Gi", "swap": "1Gi"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := docker.DefaultConfig()
			if tt.res != nil {
				c.Resources.Limits = tt.res
			}
			if tt.agent != nil {
				c.AgentResources.Limits = tt.agent
			}
			if err := c.Validate(); (err == nil) != tt.ok {
				t.Fatalf("Validate() = %v", err)
			}
		})
	}
}

func TestSwapWarnings(t *testing.T) {
	withSwap := fstest.MapFS{"proc/meminfo": {Data: []byte("MemTotal: 16384000 kB\nSwapTotal: 8192000 kB\n")}}
	noSwap := fstest.MapFS{"proc/meminfo": {Data: []byte("MemTotal: 16384000 kB\nSwapTotal: 0 kB\n")}}
	for _, tt := range []struct {
		name      string
		swap      string
		swapLimit bool
		root      fstest.MapFS
		want      []string
	}{
		{"no swap configured", "", true, noSwap, nil},
		{"no swap configured, daemon can't limit swap", "", false, withSwap, []string{"can't limit swap"}},
		{"supported", "2Gi", true, withSwap, nil},
		{"daemon can't limit swap", "2Gi", false, withSwap, []string{"can't limit swap"}},
		{"host without swap", "2Gi", true, noSwap, []string{"host has no swap"}},
		{"both", "2Gi", false, noSwap, []string{"can't limit swap", "host has no swap"}},
		{"host unknown", "2Gi", true, fstest.MapFS{}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fd := newFakeDocker()
			fd.info.SwapLimit = tt.swapLimit
			var buf bytes.Buffer
			newTestProvider(t, fd, func(c *docker.Config) {
				c.Resources.Limits = map[string]string{"memory": "2Gi"}
				if tt.swap != "" {
					c.Resources.Limits["swap"] = tt.swap
				}
			}, docker.WithRoot(tt.root), docker.WithLogger(slog.New(slog.NewTextHandler(&buf, nil))))
			var got []string
			for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
				if !strings.Contains(line, "level=WARN") {
					continue
				}
				for _, w := range []string{"can't limit swap", "host has no swap"} {
					if strings.Contains(line, w) {
						got = append(got, w)
					}
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("warnings = %v, want %v\n%s", got, tt.want, buf.String())
			}
		})
	}
}
