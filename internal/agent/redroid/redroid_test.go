package redroid

import (
	"context"
	"errors"
	"log/slog"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeADB struct {
	mu     sync.Mutex
	calls  []string
	pushes []string
	pidofs int
	// noTun fails this many route scripts, as before the sidecar's tun exists.
	noTun int
	sdk   string
}

func (f *fakeADB) WaitBoot(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "wait-boot")
	return nil
}

func (f *fakeADB) Root(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "root")
	return nil
}

func (f *fakeADB) Push(_ context.Context, local, remote string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushes = append(f.pushes, local+" "+remote)
	return nil
}

func (f *fakeADB) Shell(_ context.Context, cmd string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if cmd == "test -d /data/local/tmp" {
		return "", nil
	}
	if strings.HasPrefix(cmd, "pkill -x frida-server") && len(f.pushes) == 0 {
		return "", errors.New("frida-server not pushed")
	}
	f.calls = append(f.calls, cmd)
	if strings.Contains(cmd, "ip link show holtdroid0") && f.noTun > 0 {
		f.noTun--
		return "", errors.New(`Device "holtdroid0" does not exist.`)
	}
	if cmd == "getprop ro.build.version.sdk" {
		return f.sdk + "\n", nil
	}
	if cmd == "pidof frida-server" {
		f.pidofs++
		if f.pidofs < 2 {
			return "", nil
		}
		return "1234\n", nil
	}
	return "", nil
}

func TestPrepare(t *testing.T) {
	tests := []struct {
		name      string
		vpn       bool
		home      bool
		launchers []string
	}{
		{"direct", false, false, []string{nexusLauncher, launcher3}},
		{"vpn", true, false, []string{nexusLauncher, launcher3}},
		{"home after install", false, true, []string{nexusLauncher}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.VPN = tt.vpn
			cfg.Home = tt.home
			adb := &fakeADB{sdk: "30"}
			r := New(cfg, adb, slog.New(slog.DiscardHandler))
			if err := r.prepare(context.Background()); err != nil {
				t.Fatal(err)
			}
			want := []string{
				"wait-boot", "root", "getprop ro.build.version.sdk",
				"for r in install install-fast install-bulk install-bulk-secondary; do setprop pm.dexopt.$r verify; done",
				Routes(cfg, r.uid), joinWiFi,
				defaultNavigation,
				LockScreenOverlay,
				allowHomeRotation(tt.launchers...),
				"dumpsys battery set level 65 && dumpsys battery unplug && dumpsys battery set status 3 && dumpsys battery set present 1",
				"pkill -x frida-server; chmod 755 /data/local/tmp/frida-server && /data/local/tmp/frida-server -D </dev/null >/dev/null 2>&1",
				"pidof frida-server",
				"pidof frida-server",
			}
			if !slices.Equal(adb.calls, want) {
				t.Fatalf("calls\n%s\nwant\n%s", strings.Join(adb.calls, "\n"), strings.Join(want, "\n"))
			}
			if want := []string{"/opt/holtdroid/frida-server /data/local/tmp/frida-server"}; !slices.Equal(adb.pushes, want) {
				t.Fatalf("pushes %q, want %q", adb.pushes, want)
			}
		})
	}
}

func TestHomeAllowsRotation(t *testing.T) {
	script := Home("com.example.app")
	for _, want := range []string{"p=" + launcher3, allowRotation, "am force-stop $p\n" + allowRotation, startHome} {
		if !strings.Contains(script, want) {
			t.Errorf("Home lacks %q", want)
		}
	}
	if n := strings.Count(script, "am force-stop"); n != 1 {
		t.Errorf("Home stops Launcher3 %d times, want once", n)
	}
	for _, s := range []string{script, allowHomeRotation(nexusLauncher, launcher3), WaitNetwork} {
		if out, err := exec.Command("sh", "-n", "-c", s).CombinedOutput(); err != nil {
			t.Errorf("%s: %v %s", s, err, out)
		}
	}
}

func TestPrepareWaitsForTun(t *testing.T) {
	tests := []struct {
		name    string
		noTun   int
		timeout time.Duration
		wantErr bool
	}{
		{"late", 2, time.Minute, false},
		{"never", 1000, 100 * time.Millisecond, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.VPN = true
			cfg.TunTimeout = tt.timeout
			adb := &fakeADB{noTun: tt.noTun}
			r := New(cfg, adb, slog.New(slog.DiscardHandler))
			err := r.prepare(context.Background())
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "tun holtdroid0 not ready after 100ms") {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			routes := 0
			for _, c := range adb.calls {
				if c == Routes(cfg, r.uid) {
					routes++
				}
			}
			if routes != 3 {
				t.Fatalf("route scripts run %d times, want 3", routes)
			}
		})
	}
}

func TestRoutes(t *testing.T) {
	const (
		wifi = "{ [ \"$r\" != 1 ] || { { ip rule list pref 9002 | grep -q . || ip rule add uidrange 0-0 fwmark 0x0/0xffff lookup main pref 9002; } && " +
			"{ ip rule list pref 9500 | grep -q . || ip rule add iif wifiup lookup main pref 9500; } && " +
			"{ ip rule list pref 9501 | grep -q . || ip rule add to 10.254.0.0/30 lookup main pref 9501; } && " +
			"{ ndc ipfwd enable holtdroid >/dev/null || true; } && " +
			"{ ! iptables -L oem_fwd -n >/dev/null 2>&1 || iptables -C oem_fwd -i wifiup -j ACCEPT 2>/dev/null || iptables -A oem_fwd -i wifiup -j ACCEPT; } && " +
			"{ ! iptables -L oem_fwd -n >/dev/null 2>&1 || iptables -C oem_fwd -o wifiup -j ACCEPT 2>/dev/null || iptables -A oem_fwd -o wifiup -j ACCEPT; }"
		agentMain = " && { ip rule list pref 9003 | grep -q . || ip rule add uidrange 65532-65532 lookup main pref 9003; }"
		tun       = "ip link show holtdroid0 >/dev/null && " +
			"ip route replace default dev holtdroid0 table 2022 && " +
			"ip route replace unreachable default metric 1000 table 2022 && " +
			"ip route replace throw 10.0.0.0/8 table 2022 && " +
			"{ ip rule list pref 8999 | grep -q . || ip rule add to 198.18.0.0/30 lookup 2022 pref 8999; } && "
	)
	tests := []struct {
		name string
		vpn  bool
		uid  int
		want string
	}{
		{"direct", false, 65532, "r=$([ -e /sys/class/net/wifiup ] && echo 1) && " + wifi + agentMain + "; }; }"},
		{"direct as root", false, 0, "r=$([ -e /sys/class/net/wifiup ] && echo 1) && " + wifi + "; }; }"},
		{"vpn", true, 65532, "r=$([ -e /sys/class/net/wifiup ] && echo 1) && " + tun +
			"if [ \"$r\" = 1 ]; then { ip rule list pref 9000 | grep -q . || ip rule add iif wifiup lookup 2022 pref 9000; } && " +
			"{ ip rule list pref 9001 | grep -q . || ip rule add uidrange 65532-65532 lookup 2022 pref 9001; }; " +
			"else { ip rule list pref 9000 | grep -q . || ip rule add not uidrange 0-0 lookup 2022 pref 9000; }; fi && " +
			wifi + agentMain + "; }; }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Routes(Config{VPN: tt.vpn, Bypass: []string{"10.0.0.0/8", "fc00::/7"}}, tt.uid)
			if got != tt.want {
				t.Fatalf("routes\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestEnableCutout(t *testing.T) {
	const enable = "cmd overlay enable --user 0 com.android.internal.display.cutout.emulation."
	const restart = "kill $(pidof com.android.systemui)"
	tests := []struct {
		sdk    int
		cutout string
		want   []string
	}{
		{31, "hole", nil},
		{31, "double", []string{enable + "double"}},
		{34, "hole", []string{enable + "hole"}},
		{35, "hole", []string{enable + "hole", restart}},
		{35, "tall", []string{enable + "tall", restart}},
	}
	for _, tt := range tests {
		t.Run(strconv.Itoa(tt.sdk)+"/"+tt.cutout, func(t *testing.T) {
			adb := &fakeADB{}
			New(DefaultConfig(), adb, slog.New(slog.DiscardHandler)).enableCutout(context.Background(), tt.cutout, tt.sdk)
			if !slices.Equal(adb.calls, tt.want) {
				t.Errorf("calls = %q, want %q", adb.calls, tt.want)
			}
		})
	}
}

func TestDexoptFilter(t *testing.T) {
	tests := []struct {
		filter string
		sdk    int
		want   string
	}{
		{"skip", 30, "verify"},
		{"skip", 31, "skip"},
		{"skip", 35, "skip"},
		{"skip", 0, "skip"},
		{"speed-profile", 30, "speed-profile"},
		{"", 35, ""},
		{"skip; reboot", 35, ""},
	}
	for _, tt := range tests {
		t.Run(tt.filter+"/"+strconv.Itoa(tt.sdk), func(t *testing.T) {
			if got := DexoptFilter(tt.filter, tt.sdk); got != tt.want {
				t.Errorf("DexoptFilter(%q, %d) = %q, want %q", tt.filter, tt.sdk, got, tt.want)
			}
		})
	}
}
