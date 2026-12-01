package agent

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/internal/agent/mitm"
	"github.com/holtdroid/holtdroid/internal/contract"
	"github.com/holtdroid/holtdroid/internal/vpn"
)

// MITMConfig turns on the traffic proxy the VPN sidecar routes the device's
// TCP 80 and 443 to (decision #199).
type MITMConfig struct {
	Listen  string
	Inspect bool
	CertTTL time.Duration
}

const (
	trafficFlows     = 2000
	trafficBodyBytes = 64 << 20
	trafficNames     = 20000
)

// traffic feeds the proxy's flows into the DevTools watch as the target
// "mitm", keeps the newest for the flows API and installs the session's CA.
type traffic struct {
	proxy   *mitm.Proxy
	page    *cdpPage
	watch   *devtoolsWatch
	dev     Device
	version string
	log     *slog.Logger

	mu        sync.Mutex
	flows     []contract.DevToolsRequest
	bodies    int
	installed bool
	caErr     string
	names     map[netip.Addr]string
}

func newTraffic(cfg MITMConfig, watch *devtoolsWatch, dev Device, version string, log *slog.Logger) (*traffic, error) {
	ca, err := mitm.NewCA("Holtdroid session CA", cfg.CertTTL)
	if err != nil {
		return nil, err
	}
	t := &traffic{watch: watch, dev: dev, version: version, log: log, names: map[netip.Addr]string{}}
	t.page = newCDPPage(contract.MITMTarget, watch)
	t.page.kind = "proxy"
	t.page.page = contract.DevToolsPage{Type: "proxy", Title: "Device traffic"}
	t.proxy, err = mitm.New(mitm.Config{Listen: cfg.Listen, Upstream: "http://" + vpn.MITMUpstream}, ca, t, t.name)
	if err != nil {
		return nil, err
	}
	t.proxy.SetInspect(cfg.Inspect)
	return t, nil
}

func (t *traffic) Clock() int64 { return t.watch.Clock() }

func (t *traffic) addClientCert(keyDER []byte, certDERs [][]byte) {
	subject, err := t.proxy.AddClientCertDER(keyDER, certDERs)
	if err != nil {
		t.log.Warn("captured client cert ignored", "err", err)
		return
	}
	t.log.Info("captured mTLS client cert for traffic proxy", "subject", subject, "chain", len(certDERs))
}

func (t *traffic) Started(r contract.DevToolsRequest) {
	t.page.mu.Lock()
	t.page.requests[r.ID] = &cdpRequest{DevToolsRequest: r}
	t.page.mu.Unlock()
}

func (t *traffic) Finished(r contract.DevToolsRequest) {
	t.page.mu.Lock()
	delete(t.page.requests, r.ID)
	t.page.mu.Unlock()
	t.keep(r)
	t.page.emit(contract.DevToolsEntry{T: r.End, Type: contract.DevToolsRequestEntry, Request: &r})
}

func (t *traffic) keep(r contract.DevToolsRequest) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.flows = append(t.flows, r)
	t.bodies += len(r.Body) + len(r.PostData)
	drop := 0
	for len(t.flows)-drop > trafficFlows || (t.bodies > trafficBodyBytes && drop < len(t.flows)-1) {
		t.bodies -= len(t.flows[drop].Body) + len(t.flows[drop].PostData)
		drop++
	}
	if drop > 0 {
		t.flows = append(t.flows[:0:0], t.flows[drop:]...)
	}
}

func (t *traffic) Socket(s contract.DevToolsSocket) {
	if s.State == "open" {
		now := t.Clock()
		t.page.mu.Lock()
		cs := &cdpSocket{DevToolsSocket: s, since: now}
		t.page.sockets[s.ID] = cs
		t.page.mu.Unlock()
		t.page.emitSocket(cs)
		return
	}
	t.page.socketState(s.ID, func(cs *cdpSocket) bool {
		cs.State = s.State
		return true
	})
	t.page.mu.Lock()
	delete(t.page.sockets, s.ID)
	t.page.mu.Unlock()
}

func (t *traffic) Frame(socket string, sent bool, opcode int, payload []byte) {
	data := string(payload)
	if opcode == 2 {
		data = base64.StdEncoding.EncodeToString(payload)
	}
	t.page.frame(socket, sent, opcode, data)
}

func (t *traffic) name(a netip.Addr) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.names[a]
}

// learnNames maps the addresses the device's DNS answered to the names it
// asked for, so HTTPS that isn't decrypted still shows a host.
func (t *traffic) learnNames(ctx context.Context, events <-chan contract.DNSEvent) {
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-events:
			q := e.Query
			if q == nil {
				continue
			}
			t.mu.Lock()
			for _, ans := range q.Answers {
				if ans.Type != "A" && ans.Type != "AAAA" {
					continue
				}
				if a, err := netip.ParseAddr(ans.Data); err == nil {
					if len(t.names) >= trafficNames {
						clear(t.names)
					}
					t.names[a.Unmap()] = strings.TrimSuffix(q.Name, ".")
				}
			}
			t.mu.Unlock()
		}
	}
}

func (t *traffic) state() contract.MITMState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return contract.MITMState{
		Available: true, InspectHTTPS: t.proxy.Inspect(), CAInstalled: t.installed, CAError: t.caErr, Flows: len(t.flows),
	}
}

func (t *traffic) set(ctx context.Context, in contract.SetMITM) (contract.MITMState, error) {
	if in.InspectHTTPS {
		if err := t.install(ctx); err != nil {
			return t.state(), err
		}
	}
	t.proxy.SetInspect(in.InspectHTTPS)
	return t.state(), nil
}

func (t *traffic) install(ctx context.Context) error {
	t.mu.Lock()
	done := t.installed
	t.mu.Unlock()
	if done {
		return nil
	}
	ca := t.proxy.CA()
	_, err := t.dev.Shell(ctx, installCA(ca.AndroidName(), string(ca.PEM())))
	t.mu.Lock()
	defer t.mu.Unlock()
	if err != nil {
		t.caErr = err.Error()
		return fmt.Errorf("install the session's CA: %w", err)
	}
	t.installed, t.caErr = true, ""
	return nil
}

// installCA puts the CA into Android's system store as root: a tmpfs over
// /system/etc/security/cacerts with the system CAs and ours, and on Android
// 14 and later, where conscrypt reads its APEX, that directory bound over
// the APEX one in zygote's and every app's mount namespace. It also goes
// into every user's added CAs: Chrome checks servers against its own root
// store and trusts only those besides it.
func installCA(name, pem string) string {
	return `set -e
s=/system/etc/security/cacerts; a=/apex/com.android.conscrypt/cacerts; d=/data/local/tmp/holtdroid-cacerts
if ! grep -q " $s tmpfs " /proc/mounts; then
  rm -rf $d; mkdir -p $d
  if [ -d $a ]; then cp $a/* $d/; else cp $s/* $d/; fi
  mount -t tmpfs tmpfs $s
  cp $d/* $s/; rm -rf $d
fi
printf '%s' '` + pem + `' > $s/` + name + `
chown root:root $s/*; chmod 644 $s/*; chmod 755 $s; chcon u:object_r:system_file:s0 $s $s/*
for u in /data/misc/user/*; do
  [ -d $u ] || continue
  mkdir -p $u/cacerts-added; cp $s/` + name + ` $u/cacerts-added/` + name + `
  chown -R system:system $u/cacerts-added; chmod 755 $u/cacerts-added; chmod 644 $u/cacerts-added/*; restorecon -R $u/cacerts-added
done
am broadcast -a android.security.action.TRUST_STORE_CHANGED >/dev/null 2>&1 || true
[ -d $a ] || exit 0
z=$(pidof zygote zygote64 || true)
for p in $z $(ps -A -o PID=,PPID= | while read pid ppid; do for q in $z; do [ "$ppid" = "$q" ] && echo $pid; done; done); do
  grep -q " $a tmpfs " /proc/$p/mounts 2>/dev/null && continue
  nsenter --mount=/proc/$p/ns/mnt -- mount --bind $s $a 2>/dev/null || true
done`
}

func (t *traffic) list() contract.MITMFlows {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]contract.DevToolsRequest, len(t.flows))
	for i, f := range t.flows {
		f.Body, f.PostData = "", ""
		out[i] = f
	}
	return contract.MITMFlows{Flows: out}
}

func (t *traffic) flow(id string) (contract.DevToolsRequest, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, f := range slices.Backward(t.flows) {
		if f.ID == id {
			return f, nil
		}
	}
	return contract.DevToolsRequest{}, fmt.Errorf("%w: no flow %q", contract.ErrNotFound, id)
}

func (t *traffic) har() ([]byte, error) {
	t.mu.Lock()
	flows := slices.Clone(t.flows)
	t.mu.Unlock()
	return mitm.HAR(flows, t.version)
}
