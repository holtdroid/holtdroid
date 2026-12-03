// Package redroid prepares a redroid container (Android on the node's
// kernel, next to the agent in the session Pod) once it boots: root adbd,
// frida-server, the simulated Wi-Fi when the image has one, and the routes
// that send apps into the VPN's tun.
package redroid

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/vpn"

	"github.com/holtdroid/holtdroid/session"
)

type Config struct {
	FridaServer string
	BootTimeout time.Duration
	Poll        time.Duration
	// VPN routes every app's traffic into the VPN sidecar's tun; Bypass are
	// the destinations that stay on the Pod network.
	VPN    bool
	Bypass []string
	// TunTimeout is how long to wait for the VPN sidecar's tun after boot.
	TunTimeout time.Duration
	// Cutout is the display cutout to emulate: one of Android's
	// DisplayCutoutEmulation overlays (corner, double, hole, tall, waterfall).
	Cutout string
	// Dexopt is the compiler filter for installs (pm.dexopt.install and its
	// bulk variants); empty keeps the image's.
	Dexopt string
	// Home means the agent runs Home after the install, which allows
	// Launcher3's rotation too.
	Home bool
}

func DefaultConfig() Config {
	return Config{
		FridaServer: "/opt/holtdroid/frida-server",
		BootTimeout: 3 * time.Minute,
		Poll:        10 * time.Second,
		TunTimeout:  time.Minute,
		Dexopt:      "skip",
		Bypass:      []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"},
	}
}

// ADB is what preparing the device needs from adb.
type ADB interface {
	WaitBoot(ctx context.Context) error
	Root(ctx context.Context) error
	Push(ctx context.Context, local, remote string) error
	Shell(ctx context.Context, cmd string) (string, error)
}

type Redroid struct {
	cfg Config
	adb ADB
	log *slog.Logger
	uid int
}

func New(cfg Config, adb ADB, log *slog.Logger) *Redroid {
	return &Redroid{cfg: cfg, adb: adb, log: log, uid: os.Getuid()}
}

// Run waits for Android, prepares it, calls booted and keeps the routes in
// place until ctx ends. Android itself is the Pod's other container, so a
// crash there ends the Pod rather than this loop.
func (r *Redroid) Run(ctx context.Context, booted func()) error {
	bootCtx, cancel := context.WithTimeout(ctx, r.cfg.BootTimeout)
	err := r.prepare(bootCtx)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	booted()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.cfg.Poll):
		}
		if err := r.route(ctx); err != nil && ctx.Err() == nil {
			r.log.Warn("routes", "err", err)
		}
	}
}

const (
	launcher3      = "com.android.launcher3"
	nexusLauncher  = "com.google.android.apps.nexuslauncher"
	rotationPrefs  = "/data/data/$p/shared_prefs/com.android.launcher3.prefs.xml"
	allowsRotation = "grep -q pref_allowRotation " + rotationPrefs + " 2>/dev/null"
	startHome      = "am start -a android.intent.action.MAIN -c android.intent.category.HOME >/dev/null"
)

const allowRotation = `if ! ` + allowsRotation + `; then
  d=/data/data/$p/shared_prefs; f=` + rotationPrefs + `
  if [ -f $f ]; then
    sed -i -e 's|<map />|<map></map>|' -e 's|<map>|<map><boolean name="pref_allowRotation" value="true" />|' $f
  else
    mkdir -p $d
    echo '<?xml version="1.0" encoding="utf-8" standalone="yes" ?><map><boolean name="pref_allowRotation" value="true" /></map>' >$f
    u=$(stat -c %u /data/data/$p); chown -R $u:$u $d; restorecon -R $d
  fi
fi`

func allowHomeRotation(launchers ...string) string {
	return `for p in ` + strings.Join(launchers, " ") + `; do
  [ -d /data/data/$p ] || continue
  ` + allowsRotation + ` && continue
  am force-stop $p
` + allowRotation + `
done
` + startHome
}

// Home leaves only pkg on Launcher3's home screen, below the row its first
// screen keeps for the search bar that holtdroid-redroid's overlay blanks
// (decision #126), and allows its rotation while Launcher3 is stopped anyway.
// Launcher3 doesn't add icons for adb installs. Its workspace lives in
// launcher.db or a per-grid launcher_<grid>.db.
func Home(pkg string) string {
	return `p=` + launcher3 + `
[ -d /data/data/$p ] || exit 0
db=
for i in $(seq 40); do
  for f in /data/data/$p/databases/launcher*.db; do sqlite3 $f 'select 1 from favorites limit 0' 2>/dev/null && db=$f && break 2; done
  sleep 0.25
done
c=$(cmd package resolve-activity --brief -c android.intent.category.LAUNCHER -a android.intent.action.MAIN ` + pkg + ` | tail -1)
am force-stop $p
` + allowRotation + `
if [ -n "$db" ]; then
  sqlite3 $db 'delete from favorites where container in (select _id from favorites where itemType=2); delete from favorites where container in (-100,-101)'
  case $c in */*) sqlite3 $db "insert into favorites (_id,title,intent,container,screen,cellX,cellY,spanX,spanY,itemType,profileId,rank,restored,options,modified)
    values ((select coalesce(max(_id),0)+1 from favorites),'','#Intent;action=android.intent.action.MAIN;category=android.intent.category.LAUNCHER;launchFlags=0x10200000;component=$c;end',-100,0,0,1,1,1,0,0,0,0,0,0)";; esac
fi
` + startHome
}

// WaitNetwork waits up to 15 s for Android's default network: the simulated
// Wi-Fi joins and gets its lease several seconds after boot, and an app
// started before that sees no network at all.
const WaitNetwork = `for i in $(seq 150); do dumpsys connectivity 2>/dev/null | grep -q 'Active default network: [0-9]' && exit 0; sleep 0.1; done; exit 1`

// WiFiProp is set by holtdroid-redroid once the image's simulated Wi-Fi is
// up: two mac80211_hwsim radios, the access point and the mobile uplink in a
// router namespace of their own (decision #105).
const WiFiProp = "vendor.holtdroid.wifi"

// WiFiJoinProp is pending while holtdroid-redroid joins its Wi-Fi during
// boot, then done or failed.
const WiFiJoinProp = "vendor.holtdroid.wifi.join"

// joinWiFi turns the simulated Wi-Fi on and saves its open network, which
// Android then rejoins by itself, unless the image already joined it.
const joinWiFi = `[ "$(getprop ` + WiFiProp + `)" = 1 ] || exit 0
for i in $(seq 60); do [ "$(getprop ` + WiFiJoinProp + `)" = pending ] || break; sleep 0.25; done
[ "$(getprop ` + WiFiJoinProp + `)" = done ] && exit 0
svc wifi enable
for i in $(seq 40); do cmd wifi status 2>/dev/null | grep -q "Wifi is enabled" && break; sleep 0.25; done
cmd wifi connect-network HoltdroidWifi open >/dev/null`

// LockScreenOverlay turns off config_disableLockscreenByDefault, which
// redroid builds with, so locking the screen shows a lock screen (Android 12
// and later; Android 11 can't fabricate overlays and fails quietly). Done at
// boot: the configuration change it causes put the screen back to sleep when
// it came with the first lock.
const LockScreenOverlay = `cmd overlay list android | grep -q holtdroid_lock || cmd overlay fabricate --target android --name holtdroid_lock android:bool/config_disableLockscreenByDefault 0x12 0 >/dev/null 2>&1 && cmd overlay enable --user 0 com.android.shell:holtdroid_lock; true`

// GestureNavigation and ButtonNavigation pick Android's system navigation by
// its navbar overlays; defaultNavigation turns gestures on unless one was
// already picked.
const (
	navbarOverlay     = "cmd overlay enable-exclusive --category com.android.internal.systemui.navbar."
	GestureNavigation = navbarOverlay + "gestural"
	ButtonNavigation  = navbarOverlay + "threebutton"
	defaultNavigation = `cmd overlay list | grep -q '\[x\] com.android.internal.systemui.navbar' || ` + GestureNavigation
)

const fridaRemote = "/data/local/tmp/frida-server"

func (r *Redroid) prepare(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pushed := make(chan error, 1)
	go func() { pushed <- r.pushFrida(ctx) }()
	r.log.Info("waiting for Android to boot")
	if err := r.adb.WaitBoot(ctx); err != nil {
		return fmt.Errorf("boot: %w", err)
	}
	r.log.Info("android booted")
	if err := r.adb.Root(ctx); err != nil {
		return fmt.Errorf("adb root: %w", err)
	}
	sdk := r.sdk(ctx)
	if f := DexoptFilter(r.cfg.Dexopt, sdk); f != "" {
		if _, err := r.adb.Shell(ctx, dexoptProps(f)); err != nil {
			r.log.Warn("could not set the install compiler filter", "filter", f, "err", err)
		}
	}
	if err := r.waitRoute(ctx); err != nil {
		return fmt.Errorf("routes: %w", err)
	}
	if _, err := r.adb.Shell(ctx, joinWiFi); err != nil {
		r.log.Warn("could not join the simulated Wi-Fi", "err", err)
	}
	if c := r.cfg.Cutout; c != "" && c != "none" {
		r.enableCutout(ctx, c, sdk)
	}
	if _, err := r.adb.Shell(ctx, defaultNavigation); err != nil {
		r.log.Warn("could not turn on gesture navigation", "err", err)
	}
	if _, err := r.adb.Shell(ctx, LockScreenOverlay); err != nil {
		r.log.Warn("could not allow the lock screen", "err", err)
	}
	launchers := []string{nexusLauncher, launcher3}
	if r.cfg.Home {
		launchers = launchers[:1]
	}
	if _, err := r.adb.Shell(ctx, allowHomeRotation(launchers...)); err != nil {
		r.log.Warn("could not allow home screen rotation", "err", err)
	}
	if _, err := r.adb.Shell(ctx, "dumpsys battery set level 65 && dumpsys battery unplug && dumpsys battery set status 3 && dumpsys battery set present 1"); err != nil {
		r.log.Warn("could not set the battery", "err", err)
	}
	if err := <-pushed; err != nil {
		return err
	}
	if _, err := r.adb.Shell(ctx, "pkill -x frida-server; chmod 755 "+fridaRemote+" && "+fridaRemote+" -D </dev/null >/dev/null 2>&1"); err != nil {
		return fmt.Errorf("start frida-server: %w", err)
	}
	for {
		out, err := r.adb.Shell(ctx, "pidof frida-server")
		if err == nil && strings.TrimSpace(out) != "" {
			r.log.Info("device is ready")
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("frida-server did not start: %w", ctx.Err())
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// pushFrida copies frida-server while Android boots, as soon as init has
// made /data/local/tmp, and again if adbd restarts in the middle.
func (r *Redroid) pushFrida(ctx context.Context) error {
	for {
		_, err := r.adb.Shell(ctx, "test -d "+path.Dir(fridaRemote))
		if err == nil {
			if err = r.adb.Push(ctx, r.cfg.FridaServer, fridaRemote); err == nil {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("push frida-server: %w", errors.Join(ctx.Err(), err))
		case <-time.After(time.Second):
		}
	}
}

func (r *Redroid) sdk(ctx context.Context) int {
	out, _ := r.adb.Shell(ctx, "getprop ro.build.version.sdk")
	sdk, _ := strconv.Atoi(strings.TrimSpace(out))
	return sdk
}

// DexoptFilter is the compiler filter installs get on Android sdk: skip
// needs Android 12's PackageManager, Android 11's rejects it and restarts
// system_server, so it gets verify there.
func DexoptFilter(filter string, sdk int) string {
	if !session.ValidDexopt(filter) {
		return ""
	}
	if filter == "skip" && sdk > 0 && sdk < 31 {
		return "verify"
	}
	return filter
}

func dexoptProps(filter string) string {
	return "for r in install install-fast install-bulk install-bulk-secondary; do setprop pm.dexopt.$r " + filter + "; done"
}

// enableCutout skips the corner, hole and tall emulations on Android 12,
// where they crash SystemUI's ScreenDecorations in a loop (a null bottomLeft
// rounded corner) and leave the screen black. Android 15's SystemUI keeps the
// status bar height it measured at boot, so it is restarted to fit the cutout.
func (r *Redroid) enableCutout(ctx context.Context, cutout string, sdk int) {
	if sdk == 31 && (cutout == "corner" || cutout == "hole" || cutout == "tall") {
		r.log.Warn("display cutout not emulated on Android 12", "cutout", cutout)
		return
	}
	if _, err := r.adb.Shell(ctx, "cmd overlay enable --user 0 com.android.internal.display.cutout.emulation."+cutout); err != nil {
		r.log.Warn("could not enable the display cutout", "cutout", cutout, "err", err)
		return
	}
	if sdk >= 35 {
		if _, err := r.adb.Shell(ctx, "kill $(pidof com.android.systemui)"); err != nil {
			r.log.Warn("could not restart SystemUI", "err", err)
		}
	}
}

// waitRoute retries route until the sidecar has created its tun: the
// containers start in parallel and Android may boot first.
func (r *Redroid) waitRoute(ctx context.Context) error {
	if !r.cfg.VPN {
		return r.route(ctx)
	}
	deadline := time.Now().Add(r.cfg.TunTimeout)
	for {
		err := r.route(ctx)
		if err == nil {
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("tun %s not ready after %s: %w", vpn.TunInterface, r.cfg.TunTimeout, err)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("tun %s not ready: %w", vpn.TunInterface, err)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// route runs Routes as root inside Android, which shares the Pod's network
// namespace with the VPN sidecar and the agent.
func (r *Redroid) route(ctx context.Context) error {
	_, err := r.adb.Shell(ctx, Routes(r.cfg, r.uid))
	return err
}

// Routes keeps the Pod's policy routing, which Android's netd owns: it
// flushes rules it doesn't know when it starts, so the script is idempotent
// and re-run.
//
// With a VPN every uid but root goes into the tun, except bypass and the
// tun's own network, where the sing-box system stack answers.
//
// With holtdroid-redroid's router namespace (decision #105) Android doesn't
// see the Pod's eth0: its apps reach the Pod through the simulated Wi-Fi or
// the eth1 uplink and the router, which arrives on wifiup, and netd sends
// every other unmarked socket to Android's default network or nowhere. So
// root (sing-box, adbd's clients) and the agent's uid, which answers the
// api, are pinned to the Pod's own routes. On kernels with legacy xtables
// netd's tetherctrl_FORWARD drops everything forwarded, the router's traffic
// included, so wifiup is accepted in the oem_fwd hook netd leaves alone.
func Routes(cfg Config, agentUID int) string {
	table := vpn.TunTable
	rule := func(pref int, sel string) string {
		p := strconv.Itoa(pref)
		return "{ ip rule list pref " + p + " | grep -q . || ip rule add " + sel + " pref " + p + "; }"
	}
	accept := func(dir string) string {
		r := "oem_fwd " + dir + " wifiup -j ACCEPT"
		return "{ ! iptables -L oem_fwd -n >/dev/null 2>&1 || iptables -C " + r + " 2>/dev/null || iptables -A " + r + "; }"
	}
	agent := ""
	if agentUID != 0 {
		agent = "uidrange " + strconv.Itoa(agentUID) + "-" + strconv.Itoa(agentUID)
	}
	router := []string{
		rule(9002, "uidrange 0-0 fwmark 0x0/0xffff lookup main"),
		rule(9500, "iif wifiup lookup main"),
		rule(9501, "to 10.254.0.0/30 lookup main"),
		"{ ndc ipfwd enable holtdroid >/dev/null || true; }",
		accept("-i"), accept("-o"),
	}
	if agent != "" {
		router = append(router, rule(9003, agent+" lookup main"))
	}
	cmds := []string{`r=$([ -e /sys/class/net/wifiup ] && echo 1)`}
	if cfg.VPN {
		cmds = append(cmds,
			"ip link show "+vpn.TunInterface+" >/dev/null",
			"ip route replace default dev "+vpn.TunInterface+" table "+table,
			"ip route replace unreachable default metric 1000 table "+table,
		)
		for _, cidr := range cfg.Bypass {
			if strings.Contains(cidr, ":") {
				continue
			}
			cmds = append(cmds, "ip route replace throw "+cidr+" table "+table)
		}
		cmds = append(cmds, rule(8999, "to "+vpn.TunNetwork+" lookup "+table))
		viaWiFi := []string{rule(9000, "iif wifiup lookup "+table)}
		if agent != "" {
			viaWiFi = append(viaWiFi, rule(9001, agent+" lookup "+table))
		}
		cmds = append(cmds, `if [ "$r" = 1 ]; then `+strings.Join(viaWiFi, " && ")+
			"; else "+rule(9000, "not uidrange 0-0 lookup "+table)+"; fi")
	}
	cmds = append(cmds, `{ [ "$r" != 1 ] || { `+strings.Join(router, " && ")+"; }; }")
	return strings.Join(cmds, " && ")
}
