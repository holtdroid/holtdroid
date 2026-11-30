package agent

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/internal/contract"
)

func TestTrafficFeedsTheWatch(t *testing.T) {
	w := newDevToolsWatch(nil, slog.Default())
	tr, err := newTraffic(MITMConfig{Listen: "127.0.0.1:0"}, w, nil, "test", slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	w.proxy = tr.page

	r := contract.DevToolsRequest{ID: "f1", Start: tr.Clock(), Method: http.MethodPost, URL: "https://api.example.com/v1?x=1", PostData: "hi", RequestHeaders: map[string]string{"Content-Type": "text/plain"}}
	tr.Started(r)
	r.End, r.Response, r.Status, r.Body, r.MimeType = tr.Clock(), tr.Clock(), 200, `{"ok":true}`, "application/json"
	tr.Finished(r)
	tr.Socket(contract.DevToolsSocket{ID: "s1", URL: "wss://rt.example.com/", State: "open", Status: 101})
	tr.Frame("s1", true, 1, []byte("ping"))

	cdp := newCDPPage("F1", w)
	cdp.emit(contract.DevToolsEntry{Type: contract.DevToolsRequestEntry, Request: &contract.DevToolsRequest{ID: "cdp", URL: "https://x/"}})
	cdp.emit(contract.DevToolsEntry{Type: contract.DevToolsConsoleEntry, Console: &contract.DevToolsConsole{Text: "kept"}})

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	var got []contract.DevToolsEntry
	_ = w.watchLive(ctx, func(e contract.DevToolsEntry) error {
		got = append(got, e)
		return nil
	})
	var request *contract.DevToolsRequest
	frames := 0
	for _, e := range got {
		if e.Target != contract.MITMTarget {
			t.Fatalf("line from %q while proxied: %+v", e.Target, e)
		}
		if e.Request != nil {
			request = e.Request
		}
		if e.Frame != nil {
			frames++
		}
	}
	if request == nil || request.Body != "" || request.Status != 200 {
		t.Fatalf("live request = %+v", request)
	}
	if frames != 1 {
		t.Fatalf("frames = %d in %+v", frames, got)
	}

	list := tr.list()
	if len(list.Flows) != 1 || list.Flows[0].Body != "" || list.Flows[0].PostData != "" {
		t.Fatalf("list = %+v", list)
	}
	one, err := tr.flow("f1")
	if err != nil || one.Body != `{"ok":true}` {
		t.Fatalf("flow = %+v %v", one, err)
	}
	if _, err := tr.flow("nope"); err == nil {
		t.Fatal("unknown flow found")
	}
	raw, err := tr.har()
	if err != nil {
		t.Fatal(err)
	}
	var har struct {
		Log struct {
			Entries []struct {
				Request struct {
					Method      string
					QueryString []struct{ Name, Value string }
					PostData    struct{ Text string }
				}
				Response struct {
					Status  int
					Content struct{ Text string }
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &har); err != nil {
		t.Fatal(err)
	}
	e := har.Log.Entries[0]
	if e.Request.Method != http.MethodPost || e.Request.PostData.Text != "hi" || e.Response.Content.Text != `{"ok":true}` || len(e.Request.QueryString) != 1 {
		t.Fatalf("har = %s", raw)
	}
	if st := tr.state(); !st.Available || st.InspectHTTPS || st.Flows != 1 {
		t.Fatalf("state = %+v", st)
	}
}

func TestTrafficKeepsBoundedFlows(t *testing.T) {
	w := newDevToolsWatch(nil, slog.Default())
	tr, err := newTraffic(MITMConfig{Listen: "127.0.0.1:0"}, w, nil, "test", slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", 1<<20)
	for i := range trafficFlows + 100 {
		r := contract.DevToolsRequest{ID: string(rune('a' + i%26)), Method: "GET", URL: "https://x/"}
		if i < 80 {
			r.Body = big
		}
		tr.keep(r)
	}
	if len(tr.flows) != trafficFlows || tr.bodies > trafficBodyBytes {
		t.Fatalf("kept %d flows, %d body bytes", len(tr.flows), tr.bodies)
	}
}

func TestInstallCAScript(t *testing.T) {
	s := installCA("1a2b3c4d.0", "-----BEGIN CERTIFICATE-----\nAAA\n-----END CERTIFICATE-----\n")
	for _, want := range []string{"$s/1a2b3c4d.0", "mount -t tmpfs tmpfs $s", "nsenter --mount=/proc/$p/ns/mnt -- mount --bind $s $a", "BEGIN CERTIFICATE", "$u/cacerts-added/1a2b3c4d.0"} {
		if !strings.Contains(s, want) {
			t.Fatalf("script lacks %q:\n%s", want, s)
		}
	}
}
