package fake

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/internal/agent/mitm"
)

type fakeMITM struct {
	mu        sync.Mutex
	inspect   bool
	installed bool
	n         int
	seq       int64
	kept      chan struct{}
	flows     []contract.DevToolsRequest
}

const fakeFlows = 200

func (m *fakeMITM) add(r *contract.DevToolsRequest) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	r.Seq, r.WallEnd = m.seq, r.Wall+(r.End-r.Start)
	m.flows = append(m.flows, *r)
	if len(m.flows) > fakeFlows {
		m.flows = slices.Clone(m.flows[len(m.flows)-fakeFlows:])
	}
	if m.kept != nil {
		close(m.kept)
		m.kept = nil
	}
}

// next makes up the device's next flows: an API call (a tunnel while
// HTTPS isn't decrypted), a plain HTTP call and an asset from the CDN.
func (m *fakeMITM) next(now time.Time, clock int64) []contract.DevToolsRequest {
	m.mu.Lock()
	m.n++
	n, inspect := m.n, m.inspect
	m.mu.Unlock()
	api := contract.DevToolsRequest{
		ID: "mitm." + strconv.Itoa(n), Start: clock, Response: clock + 41, End: clock + 55, Wall: now.UnixMilli(),
		RemoteAddress: "203.0.113.10:443",
	}
	if inspect {
		api.Method, api.URL, api.Protocol, api.ResourceType = "GET", "https://api.example.com/v1/cart?n="+strconv.Itoa(n), "h2", "Fetch"
		api.RequestHeaders = map[string]string{"Accept": "application/json", "Authorization": "Bearer fake-token", "User-Agent": "okhttp/4.12.0"}
		api.Status, api.StatusText, api.MimeType = 200, "OK", "application/json"
		api.ResponseHeaders = map[string]string{"Content-Type": "application/json", "Cache-Control": "no-store", "Date": now.UTC().Format(time.RFC1123)}
		api.Body = fmt.Sprintf(`{"id":"c-%d","items":[{"sku":"A-100","qty":2}],"updatedAt":%q}`, n, now.UTC().Format(time.RFC3339Nano))
		api.Size = int64(len(api.Body))
		api.Timing = &contract.DevToolsTiming{Blocked: -1, DNS: -1, Connect: -1, SSL: -1, Wait: 41, Receive: 14}
	} else {
		api.Method, api.URL, api.Tunnel, api.Status, api.StatusText = "CONNECT", "https://api.example.com/", true, 200, "Connection Established"
	}
	plain := contract.DevToolsRequest{
		ID: "mitm.http." + strconv.Itoa(n), Start: clock + 5, Response: clock + 30, End: clock + 32, Wall: now.UnixMilli(),
		Method: "GET", URL: "http://captive.example.org/generate_204", Protocol: "http/1.1", ResourceType: "Other",
		RequestHeaders: map[string]string{"User-Agent": "Dalvik/2.1.0 (Linux; U; Android 15)"},
		Status:         204, StatusText: "No Content", RemoteAddress: "198.51.100.7:80",
		Timing: &contract.DevToolsTiming{Blocked: -1, DNS: -1, Connect: -1, SSL: -1, Wait: 25, Receive: 2},
	}
	out := []contract.DevToolsRequest{api, plain}
	if inspect {
		asset := assetRequest(n, now)
		asset.ID, asset.Start, asset.Response, asset.End = "mitm.cdn."+strconv.Itoa(n), clock+8, clock+29, clock+42
		asset.Cached = ""
		out = append(out, asset)
	}
	for i := range out {
		m.add(&out[i])
	}
	return out
}

func (d *device) MITM(context.Context) contract.MITMState {
	d.mitm.mu.Lock()
	defer d.mitm.mu.Unlock()
	return contract.MITMState{Available: true, InspectHTTPS: d.mitm.inspect, CAInstalled: d.mitm.installed, Flows: len(d.mitm.flows)}
}

func (d *device) SetMITM(ctx context.Context, in contract.SetMITM) (contract.MITMState, error) {
	d.mitm.mu.Lock()
	d.mitm.inspect = in.InspectHTTPS
	d.mitm.installed = d.mitm.installed || in.InspectHTTPS
	d.mitm.mu.Unlock()
	return d.MITM(ctx), nil
}

func (d *device) MITMCA(context.Context) ([]byte, error) {
	ca, err := mitm.NewCA("Holtdroid fake session CA")
	if err != nil {
		return nil, err
	}
	return ca.PEM(), nil
}

func (d *device) MITMFlows(ctx context.Context, q contract.MITMQuery) (contract.MITMFlows, error) {
	var timeout <-chan time.Time
	if q.Wait > 0 {
		timer := time.NewTimer(time.Duration(min(q.Wait, contract.MaxMITMWait)) * time.Millisecond)
		defer timer.Stop()
		timeout = timer.C
	}
	for {
		d.mitm.mu.Lock()
		out, err := mitm.Select(d.mitm.flows, d.mitm.seq, q)
		if d.mitm.kept == nil {
			d.mitm.kept = make(chan struct{})
		}
		kept := d.mitm.kept
		d.mitm.mu.Unlock()
		if err != nil || len(out.Flows) > 0 || timeout == nil {
			return out, err
		}
		select {
		case <-kept:
		case <-timeout:
			return out, nil
		case <-ctx.Done():
			return out, nil
		}
	}
}

func (d *device) MITMFlow(_ context.Context, id string) (contract.DevToolsRequest, error) {
	d.mitm.mu.Lock()
	defer d.mitm.mu.Unlock()
	for _, f := range d.mitm.flows {
		if f.ID == id {
			return f, nil
		}
	}
	return contract.DevToolsRequest{}, fmt.Errorf("%w: no flow %q", contract.ErrNotFound, id)
}

func (d *device) MITMHAR(context.Context) ([]byte, error) {
	d.mitm.mu.Lock()
	flows := slices.Clone(d.mitm.flows)
	d.mitm.mu.Unlock()
	return mitm.HAR(flows, "fake")
}

// WatchMITM makes up the proxy's lines: its target, a WebSocket with a
// frame every two seconds and a few flows each time.
func (d *device) WatchMITM(ctx context.Context, send func(contract.DevToolsEntry) error) error {
	started := time.Now()
	line := func(e contract.DevToolsEntry) error {
		e.Target, e.Wall = contract.MITMTarget, time.Now().UnixMilli()
		if id, at := d.recordingNow(); id != "" {
			e.Rec, e.T = id, max(1, time.Since(at).Milliseconds())
		}
		return send(e)
	}
	if err := line(contract.DevToolsEntry{Type: contract.DevToolsPageEntry, Page: &contract.DevToolsPage{Type: "proxy", Title: "Device traffic"}}); err != nil {
		return err
	}
	if err := line(contract.DevToolsEntry{Type: contract.DevToolsSocketEntry, Socket: &contract.DevToolsSocket{ID: "mitm.ws", URL: "wss://rt.example.com/socket", State: "open", Status: 101}}); err != nil {
		return err
	}
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for n := 1; ; n++ {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		now := time.Now()
		for _, r := range d.mitm.next(now, time.Since(started).Milliseconds()) {
			r.Body, r.PostData = "", ""
			if err := line(contract.DevToolsEntry{Type: contract.DevToolsRequestEntry, Request: &r}); err != nil {
				return err
			}
		}
		data := fmt.Sprintf(`{"type":"price","sku":"A-100","price":%d.5,"ts":%d}`, 10+n%5, now.UnixMilli())
		if err := line(contract.DevToolsEntry{Type: contract.DevToolsFrameEntry, Frame: &contract.DevToolsFrame{Socket: "mitm.ws", Opcode: 1, Size: len(data), Data: data}}); err != nil {
			return err
		}
	}
}
