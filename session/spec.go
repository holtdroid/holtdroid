// Package session defines the runtime-neutral specification of a redroid
// session (Android container, device agent and optional sing-box VPN sidecar),
// rendered by both the Kubernetes (provider-emulator) and Docker
// (provider-docker) providers so they cannot drift.
package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/telemetry"
	"github.com/holtdroid/holtdroid/vpn"
)

// Telemetry is what session agents inherit from a provider's telemetry config.
type Telemetry struct {
	MetricsPort int
	Tracing     telemetry.TracingConfig
}

// Device is what a launch picked for its Android container.
type Device struct {
	Screen      contract.Display
	RefreshRate int
	Version     string
	Image       string
	Location    string
}

// EnvVar is a single environment variable for the agent container.
type EnvVar struct {
	Name  string
	Value string
}

// Options holds the provider-wide settings that shape an agent's environment.
type Options struct {
	AgentPort  int
	TunnelPort int
	Redroid    Redroid
	VPN        vpn.Config
	Telemetry  Telemetry
	// HostCgroup is where the host's cgroup v2 tree is mounted in the agent
	// container; empty omits HOLTDROID_HOSTCGROUP.
	HostCgroup string
}

// ABIsForArch returns the Android ABIs a redroid session runs on the given
// host CPU architecture: x86_64 hosts translate arm64 via libndk_translation;
// arm64 hosts run 64-bit ARM natively (_64only base images so Apple Silicon,
// Graviton and other AArch32-less CPUs boot without Exec format errors).
func ABIsForArch(arch string) []string {
	switch strings.ToLower(arch) {
	case "arm64", "aarch64":
		return []string{"arm64-v8a"}
	default:
		return []string{"x86_64", "x86", "arm64-v8a"}
	}
}

// Capabilities describes an x86_64 redroid provider's capabilities.
func Capabilities(v vpn.Config, r Redroid) contract.Capabilities {
	return CapabilitiesForArch(v, r, "amd64")
}

// CapabilitiesForArch describes a redroid provider's capabilities for host arch.
func CapabilitiesForArch(v vpn.Config, r Redroid, arch string) contract.Capabilities {
	return contract.Capabilities{
		Kind:            "emulator",
		WebDriver:       true,
		Scripts:         true,
		Display:         contract.DisplayScrcpy,
		DevTools:        true,
		Clipboard:       true,
		Locations:       v.Offered(),
		DefaultLocation: v.DefaultLocation(),
		ABIs:            ABIsForArch(arch),
		Screens:         r.Screens,
		RefreshRates:    r.RefreshRates,
		Versions:        r.Versions(),
		WebView:         true,
		MITM:            v.Enabled() && v.MITM,
	}
}

// SlotCapabilities describes a running x86_64 redroid session's capabilities.
func SlotCapabilities(r Redroid, screenID, refreshRate, android string) *contract.SlotCapabilities {
	return SlotCapabilitiesForArch(r, screenID, refreshRate, android, "amd64")
}

// SlotCapabilitiesForArch describes a running redroid session's capabilities
// for host arch.
func SlotCapabilitiesForArch(r Redroid, screenID, refreshRate, android, arch string) *contract.SlotCapabilities {
	caps := &contract.SlotCapabilities{
		Android:  android,
		ABIs:     ABIsForArch(arch),
		Root:     true,
		DevTools: contract.DevToolsAll,
		ADB:      true,
		Shell:    r.Shell == contract.ShellFull,
		AppData:  true,
	}
	if hz, err := strconv.Atoi(refreshRate); err == nil && hz > 0 {
		caps.RefreshRate = hz
	}
	if screen, err := r.Screen(screenID); err == nil {
		caps.Model = Model(screen)
		caps.Screen = &screen
	}
	return caps
}

// AgentEnv builds the environment variables passed to the agent container.
// Runtime-specific cgroup identifiers (Pod UID in Kubernetes, container ID in
// Docker) are added by each provider.
func AgentEnv(opts Options, id, slot string, req contract.CreateSession, dev Device, now time.Time) []EnvVar {
	at := now.UTC().Format(time.RFC3339Nano)
	env := []EnvVar{
		{Name: "HOLTDROID_LISTEN", Value: ":" + strconv.Itoa(opts.AgentPort)},
		{Name: "HOLTDROID_TUNNELLISTEN", Value: ":" + strconv.Itoa(opts.TunnelPort)},
		{Name: "HOLTDROID_ARTIFACTURL", Value: req.ArtifactURL},
		{Name: "HOLTDROID_PACKAGE", Value: req.Package},
		{Name: "HOLTDROID_SESSION__ID", Value: id},
		{Name: "HOLTDROID_SESSION__OWNER", Value: req.Owner},
		{Name: "HOLTDROID_SESSION__ARTIFACTREF", Value: req.ArtifactRef},
		{Name: "HOLTDROID_SESSION__SLOT", Value: slot},
		{Name: "HOLTDROID_SESSION__CREATEDAT", Value: at},
		{Name: "HOLTDROID_ADBSHELL", Value: string(opts.Redroid.Shell)},
		{Name: "HOLTDROID_REDROID__DEXOPT", Value: opts.Redroid.Dexopt},
		{Name: "ANDROID_ADB_SERVER_PORT", Value: "5038"},
	}
	if opts.HostCgroup != "" {
		env = append(env, EnvVar{Name: "HOLTDROID_HOSTCGROUP", Value: opts.HostCgroup})
	}
	if c := dev.Screen.Cutout; c != "" && c != "none" {
		env = append(env, EnvVar{Name: "HOLTDROID_REDROID__CUTOUT", Value: c})
	}
	if dev.Location != "" {
		env = append(env, EnvVar{Name: "HOLTDROID_LOCATION", Value: dev.Location})
	}
	if req.AppData != nil {
		env = append(env,
			EnvVar{Name: "HOLTDROID_APPDATA__URL", Value: req.AppData.URL},
			EnvVar{Name: "HOLTDROID_APPDATA__CACHE", Value: strconv.FormatBool(req.AppData.Cache)},
		)
	}
	if w := req.WebView; w != nil {
		env = append(env,
			EnvVar{Name: "HOLTDROID_WEBVIEW__URL", Value: w.URL},
			EnvVar{Name: "HOLTDROID_WEBVIEW__VERSION", Value: w.Version},
		)
		if w.Package != "" {
			env = append(env, EnvVar{Name: "HOLTDROID_WEBVIEW__PACKAGE", Value: w.Package})
		}
		if w.Frontend != "" {
			env = append(env, EnvVar{Name: "HOLTDROID_WEBVIEW__FRONTEND", Value: w.Frontend})
		}
		if w.ABI != "" {
			env = append(env, EnvVar{Name: "HOLTDROID_WEBVIEW__ABI", Value: w.ABI})
		}
	}
	if req.Frontend != "" {
		env = append(env, EnvVar{Name: "HOLTDROID_FRONTEND", Value: req.Frontend})
	}
	if req.Scripts != "" {
		env = append(env, EnvVar{Name: "HOLTDROID_SCRIPTS", Value: req.Scripts})
	}
	if req.DarkMode != nil {
		env = append(env, EnvVar{Name: "HOLTDROID_DARKMODE", Value: strconv.FormatBool(*req.DarkMode)})
	}
	if r := req.Recording; r != nil {
		env = append(env,
			EnvVar{Name: "HOLTDROID_RECORDING__ID", Value: r.ID},
			EnvVar{Name: "HOLTDROID_RECORDING__URL", Value: r.URL},
		)
		if st := r.Stream; st != nil {
			for _, f := range []struct {
				name string
				v    int
			}{{"MAXSIZE", st.MaxSize}, {"MAXFPS", st.MaxFPS}, {"BITRATE", st.BitRate}} {
				if f.v > 0 {
					env = append(env, EnvVar{Name: "HOLTDROID_RECORDING__STREAM__" + f.name, Value: strconv.Itoa(f.v)})
				}
			}
		}
	}
	if mp := opts.Telemetry.MetricsPort; mp != 0 {
		env = append(env, EnvVar{Name: "HOLTDROID_TELEMETRY__METRICS__LISTEN", Value: ":" + strconv.Itoa(mp)})
	}
	if tr := opts.Telemetry.Tracing; tr.Enabled {
		env = append(env,
			EnvVar{Name: "HOLTDROID_TELEMETRY__TRACING__ENABLED", Value: "true"},
			EnvVar{Name: "HOLTDROID_TELEMETRY__TRACING__ENDPOINT", Value: tr.Endpoint},
			EnvVar{Name: "HOLTDROID_TELEMETRY__TRACING__INSECURE", Value: strconv.FormatBool(tr.Insecure)},
			EnvVar{Name: "HOLTDROID_TELEMETRY__TRACING__SAMPLERATIO", Value: strconv.FormatFloat(tr.SampleRatio, 'g', -1, 64)},
		)
	}
	if limit := opts.Redroid.DataLimit(); limit > 0 {
		env = append(env, EnvVar{Name: "HOLTDROID_DATALIMIT", Value: strconv.FormatInt(limit, 10)})
	}
	if opts.VPN.Enabled() {
		env = append(env,
			EnvVar{Name: "HOLTDROID_CLASHAPI", Value: "http://" + vpn.ClashAPI},
			EnvVar{Name: "HOLTDROID_CONNECTIONSAPI", Value: vpn.ConnectionsAPI},
			EnvVar{Name: "HOLTDROID_IPINFOPROXY", Value: "http://" + vpn.Proxy},
			EnvVar{Name: "HOLTDROID_REDROID__VPN", Value: "true"},
			EnvVar{Name: "HOLTDROID_REDROID__BYPASS", Value: strings.Join(opts.VPN.BypassCIDRs, ",")},
		)
		if opts.VPN.MITM {
			env = append(env, EnvVar{Name: "HOLTDROID_MITM__LISTEN", Value: vpn.MITMListen})
			if req.InspectHTTPS {
				env = append(env, EnvVar{Name: "HOLTDROID_MITM__INSPECT", Value: "true"})
			}
			if opts.VPN.MITMCertTTL > 0 {
				env = append(env, EnvVar{Name: "HOLTDROID_MITM__CERTTTL", Value: opts.VPN.MITMCertTTL.String()})
			}
			l := opts.VPN.MITMLimits
			for _, v := range []struct {
				name string
				n    int
			}{{"FLOWS", l.Flows}, {"BODIES", l.Bodies}, {"RESPONSEBODY", l.ResponseBody}, {"REQUESTBODY", l.RequestBody}} {
				if v.n > 0 {
					env = append(env, EnvVar{Name: "HOLTDROID_MITM__" + v.name, Value: strconv.Itoa(v.n)})
				}
			}
		}
		env = append(env, GeoEnv(opts.VPN)...)
		if r, err := json.Marshal(req.Route); req.Route != nil && err == nil {
			env = append(env, EnvVar{Name: "HOLTDROID_NETWORKROUTE", Value: string(r)})
		}
	}
	return env
}

// GeoEnv hands the agent where each location is, so GPS and timezone follow a
// location switch.
func GeoEnv(v vpn.Config) []EnvVar {
	var env []EnvVar
	for _, l := range v.Locations {
		key := "HOLTDROID_GEO__" + strings.ToUpper(l.ID) + "__"
		if l.Timezone != "" {
			env = append(env, EnvVar{Name: key + "TIMEZONE", Value: l.Timezone})
		}
		if g := l.Geo; g != nil {
			f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
			env = append(env,
				EnvVar{Name: key + "LAT", Value: f(g.Lat)},
				EnvVar{Name: key + "LNG", Value: f(g.Lng)},
				EnvVar{Name: key + "RADIUS", Value: f(g.Radius)},
			)
		}
	}
	return env
}

func RandomID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
