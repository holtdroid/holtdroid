package session

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/internal/contract"
	"github.com/holtdroid/holtdroid/internal/vpn"
)

func TestBootArgs(t *testing.T) {
	screen := contract.Display{ID: "classic", Width: 1080, Height: 1920, DPI: 480}

	r := DefaultRedroid()
	got := r.BootArgs(screen, 30)
	if !slices.Contains(got, "androidboot.redroid_fps=30") {
		t.Fatalf("refresh rate boot arg = %v", got)
	}
	if !slices.Contains(got, "androidboot.redroid_gpu_mode=host") || !slices.Contains(got, "androidboot.redroid_gpu_node=/dev/dri/renderD128") {
		t.Fatalf("host gpu boot args = %v", got)
	}

	r.GPU = ""
	r.Args = []string{"androidboot.redroid_net_ndns=1"}
	got = r.BootArgs(screen, 60)
	if !slices.Contains(got, "androidboot.redroid_gpu_mode=guest") {
		t.Fatalf("guest gpu boot args = %v", got)
	}
	for _, a := range got {
		if strings.HasPrefix(a, "androidboot.redroid_gpu_node=") {
			t.Fatalf("unexpected gpu node in guest mode: %v", got)
		}
	}
	if !slices.Contains(got, "androidboot.redroid_net_ndns=1") {
		t.Fatalf("missing extra arg: %v", got)
	}
}

func TestRefreshRate(t *testing.T) {
	r := DefaultRedroid()
	tests := []struct {
		hz, want int
		err      bool
	}{
		{hz: 0, want: 30},
		{hz: 30, want: 30},
		{hz: 60, want: 60},
		{hz: 45, err: true},
	}
	for _, tt := range tests {
		got, err := r.RefreshRate(tt.hz)
		if (err != nil) != tt.err || got != tt.want {
			t.Errorf("RefreshRate(%d) = %d, %v; want %d, err %v", tt.hz, got, err, tt.want, tt.err)
		}
	}
}

func TestValidRefreshRates(t *testing.T) {
	tests := []struct {
		rates []int
		ok    bool
	}{
		{rates: []int{30, 60}, ok: true},
		{rates: []int{60}, ok: true},
		{rates: nil},
		{rates: []int{30, 30}},
		{rates: []int{0}},
		{rates: []int{300}},
	}
	for _, tt := range tests {
		r := DefaultRedroid()
		r.RefreshRates = tt.rates
		if err := r.Validate(); (err == nil) != tt.ok {
			t.Errorf("Validate(refreshRates %v) = %v, want ok %v", tt.rates, err, tt.ok)
		}
	}
}

func TestCharMajor(t *testing.T) {
	const proc = "Character devices:\n  1 mem\n247 binder\n\nBlock devices:\n  7 loop\n247 binder\n"
	major, err := CharMajor(strings.NewReader(proc), "binder")
	if err != nil || major != 247 {
		t.Fatalf("CharMajor = %d, %v; want 247", major, err)
	}
	if _, err := CharMajor(strings.NewReader("Character devices:\n  1 mem\n"), "binder"); err == nil || !strings.Contains(err.Error(), "CONFIG_ANDROID_BINDERFS") {
		t.Fatalf("missing binder err = %v", err)
	}
}

func TestAgentEnv(t *testing.T) {
	r := DefaultRedroid().Normalize()
	screen, err := r.Screen("hd")
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{
		AgentPort:  DefaultAgentPort,
		TunnelPort: DefaultTunnelPort,
		Redroid:    r,
		VPN:        vpn.DefaultConfig(),
		HostCgroup: HostCgroup,
	}
	env := AgentEnv(opts, "0123456789", "docker-1", contract.CreateSession{
		ArtifactURL: "http://api:8081/internal/artifacts/abc",
		ArtifactRef: "local/app.apk@1",
		Package:     "com.example.app",
		Owner:       "local",
		Recording:   &contract.RecordingTarget{ID: "r", URL: "http://api:8081/internal/recordings/r", Stream: &contract.RecordingStream{MaxSize: 720, MaxFPS: 10}},
	}, Device{Screen: screen, Version: "15", Image: DefaultImage}, time.Unix(1_760_000_000, 0).UTC())

	byName := map[string]string{}
	for _, e := range env {
		byName[e.Name] = e.Value
	}
	if byName["HOLTDROID_LISTEN"] != ":18580" || byName["HOLTDROID_TUNNELLISTEN"] != ":18581" ||
		byName["HOLTDROID_PACKAGE"] != "com.example.app" || byName["HOLTDROID_REDROID__CUTOUT"] != "tall" ||
		byName["HOLTDROID_HOSTCGROUP"] != "/host/cgroup" || byName["HOLTDROID_DATALIMIT"] != "8589934592" {
		t.Fatalf("env = %+v", byName)
	}
	if byName["HOLTDROID_RECORDING__STREAM__MAXSIZE"] != "720" || byName["HOLTDROID_RECORDING__STREAM__MAXFPS"] != "10" {
		t.Fatalf("recording stream env = %+v", byName)
	}
	if _, ok := byName["HOLTDROID_RECORDING__STREAM__BITRATE"]; ok {
		t.Fatalf("a zero bitRate is passed: %+v", byName)
	}
}
