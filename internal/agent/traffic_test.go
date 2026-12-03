package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"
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
	if request == nil || request.Body != "" || request.Status != 200 || request.Seq != 1 {
		t.Fatalf("live request = %+v", request)
	}
	if frames != 1 {
		t.Fatalf("frames = %d in %+v", frames, got)
	}

	list, err := tr.list(context.Background(), contract.MITMQuery{})
	if err != nil || len(list.Flows) != 1 || list.Flows[0].Body != "" || list.Flows[0].PostData != "" || list.Flows[0].Seq != 1 || list.Last != 1 {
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

func newTestTraffic(t *testing.T, cfg MITMConfig) *traffic {
	t.Helper()
	cfg.Listen = "127.0.0.1:0"
	tr, err := newTraffic(cfg, newDevToolsWatch(nil, slog.Default()), nil, "test", slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestTrafficKeepsBoundedFlows(t *testing.T) {
	tr := newTestTraffic(t, MITMConfig{})
	body := strings.Repeat("x", 256<<10)
	for i := range trafficFlows + 500 {
		r := contract.DevToolsRequest{ID: strconv.Itoa(i), Method: "POST", URL: "https://x/"}
		if i%3 == 0 {
			r.Body, r.PostData = body, strings.Repeat("y", 64<<10)
		}
		tr.keep(r)
		if len(tr.flows) > trafficFlows || tr.bodies > trafficBodies {
			t.Fatalf("after %d: kept %d flows, %d body bytes", i, len(tr.flows), tr.bodies)
		}
	}
	sum := 0
	for _, f := range tr.flows {
		sum += len(f.Body) + len(f.PostData)
	}
	if sum != tr.bodies || tr.flows[len(tr.flows)-1].ID != strconv.Itoa(trafficFlows+499) {
		t.Fatalf("bodies %d counted as %d, newest %s", sum, tr.bodies, tr.flows[len(tr.flows)-1].ID)
	}
	for i := 1; i < len(tr.flows); i++ {
		if tr.flows[i].Seq != tr.flows[i-1].Seq+1 {
			t.Fatalf("seq %d after %d", tr.flows[i].Seq, tr.flows[i-1].Seq)
		}
	}
}

func TestTrafficBudgetSmallerThanAFlow(t *testing.T) {
	tr := newTestTraffic(t, MITMConfig{Flows: 3, Bodies: 10})
	got := tr.keep(contract.DevToolsRequest{ID: "big", Body: strings.Repeat("x", 11), PostData: "ab"})
	if got.Body == "" || got.Seq != 1 {
		t.Fatalf("returned %+v", got)
	}
	if f := tr.flows[0]; len(tr.flows) != 1 || f.Body != "" || f.BodySkipped != "size" || f.PostData != "ab" || tr.bodies != 2 {
		t.Fatalf("kept %+v, %d bytes", tr.flows, tr.bodies)
	}
	for i := range 5 {
		tr.keep(contract.DevToolsRequest{ID: strconv.Itoa(i), Body: "12345"})
	}
	if len(tr.flows) != 2 || tr.bodies != 10 {
		t.Fatalf("kept %d flows, %d bytes", len(tr.flows), tr.bodies)
	}
	tr.keep(contract.DevToolsRequest{ID: "upload", Body: "ok", PostData: strings.Repeat("y", 11)})
	if f := tr.flows[len(tr.flows)-1]; f.Body != "ok" || f.PostData != "" || !f.PostDataTruncated || tr.bodies > 10 {
		t.Fatalf("kept %+v, %d bytes", f, tr.bodies)
	}
}

func TestTrafficQuery(t *testing.T) {
	tr := newTestTraffic(t, MITMConfig{})
	add := func(method, u string, status int, mime string, wallEnd int64) {
		tr.keep(contract.DevToolsRequest{ID: u, Method: method, URL: u, Status: status, MimeType: mime, WallEnd: wallEnd, Body: "b"})
	}
	add("GET", "https://api.example.com/v1/cart?n=1", 200, "application/json", 1000)
	add("POST", "https://api.example.com/v1/promo", 400, "application/problem+json", 2000)
	add("GET", "https://cdn.example.com/app.js", 200, "text/javascript", 3000)
	add("GET", "https://example.com/v1/cart", 304, "", 4000)
	add("POST", "https://api.example.com/v1/promo", 200, "application/json", 5000)

	ids := func(q contract.MITMQuery) []int64 {
		t.Helper()
		out, err := tr.list(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		seqs := []int64{}
		for _, f := range out.Flows {
			if f.Body != "" {
				t.Fatalf("body in list: %+v", f)
			}
			seqs = append(seqs, f.Seq)
		}
		return seqs
	}
	for _, c := range []struct {
		q    contract.MITMQuery
		want []int64
	}{
		{contract.MITMQuery{}, []int64{1, 2, 3, 4, 5}},
		{contract.MITMQuery{Since: 3}, []int64{4, 5}},
		{contract.MITMQuery{SinceTime: 2000}, []int64{2, 3, 4, 5}},
		{contract.MITMQuery{Host: "example.com"}, []int64{1, 2, 3, 4, 5}},
		{contract.MITMQuery{Host: "API.example.com"}, []int64{1, 2, 5}},
		{contract.MITMQuery{Path: "/v1/"}, []int64{1, 2, 4, 5}},
		{contract.MITMQuery{Contains: "CART?N="}, []int64{1}},
		{contract.MITMQuery{Method: "post"}, []int64{2, 5}},
		{contract.MITMQuery{Status: "4xx"}, []int64{2}},
		{contract.MITMQuery{Status: "200"}, []int64{1, 3, 5}},
		{contract.MITMQuery{ContentType: "json"}, []int64{1, 2, 5}},
		{contract.MITMQuery{Limit: 2}, []int64{4, 5}},
		{contract.MITMQuery{Since: 1, Limit: 2}, []int64{2, 3}},
		{contract.MITMQuery{Host: "api.example.com", Method: "POST", Status: "2xx"}, []int64{5}},
	} {
		if got := ids(c.q); !slices.Equal(got, c.want) {
			t.Errorf("%+v: got %v, want %v", c.q, got, c.want)
		}
	}
	page, _ := tr.list(context.Background(), contract.MITMQuery{Since: 1, Limit: 2})
	if !page.More || page.Last != 3 {
		t.Fatalf("page = %+v", page)
	}
	rest, _ := tr.list(context.Background(), contract.MITMQuery{Since: page.Last, Limit: 2})
	if rest.More || rest.Last != 5 || len(rest.Flows) != 2 {
		t.Fatalf("rest = %+v", rest)
	}
	if _, err := tr.list(context.Background(), contract.MITMQuery{Status: "abc"}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("bad status: %v", err)
	}
}

func TestTrafficWaitsForAMatch(t *testing.T) {
	tr := newTestTraffic(t, MITMConfig{})
	tr.keep(contract.DevToolsRequest{ID: "old", URL: "https://api.example.com/v1/promo", Status: 200})
	go func() {
		time.Sleep(30 * time.Millisecond)
		tr.keep(contract.DevToolsRequest{ID: "other", URL: "https://cdn.example.com/x", Status: 200})
		time.Sleep(30 * time.Millisecond)
		tr.keep(contract.DevToolsRequest{ID: "new", URL: "https://api.example.com/v1/promo", Status: 200})
	}()
	start := time.Now()
	out, err := tr.list(context.Background(), contract.MITMQuery{Since: 1, Path: "/v1/promo", Wait: 5000})
	if err != nil || len(out.Flows) != 1 || out.Flows[0].ID != "new" || out.Last != 3 {
		t.Fatalf("waited for %+v, %v", out, err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("waited past the match")
	}
	start = time.Now()
	out, err = tr.list(context.Background(), contract.MITMQuery{Since: 3, Wait: 50})
	if err != nil || len(out.Flows) != 0 || out.Last != 3 || time.Since(start) < 50*time.Millisecond {
		t.Fatalf("timed out with %+v, %v after %s", out, err, time.Since(start))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if out, err := tr.list(ctx, contract.MITMQuery{Since: 3, Wait: 60000}); err != nil || len(out.Flows) != 0 {
		t.Fatalf("canceled wait = %+v, %v", out, err)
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

func TestMITMFlowsWaitsWithoutTheProxy(t *testing.T) {
	start := time.Now()
	out, err := (&Agent{}).MITMFlows(context.Background(), contract.MITMQuery{Wait: 50})
	if err != nil || len(out.Flows) != 0 || time.Since(start) < 50*time.Millisecond {
		t.Fatalf("got %+v, %v after %s", out, err, time.Since(start))
	}
}
