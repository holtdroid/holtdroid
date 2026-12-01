package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/holtdroid/holtdroid/internal/provider/fake"
)

func TestSessionWatchShareAndReadOnlyProxy(t *testing.T) {
	h := newHarness(t, 1, func(c *fake.Config) { c.StepDelay = time.Millisecond })
	v := h.create("otter")

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		got := decode[SessionView](t, h.do(http.MethodGet, "/api/v1/sessions/fake/"+v.ID, "otter", "", nil))
		if got.State == "ready" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	// Strangers cannot mint a watch link.
	if rec := h.do(http.MethodPost, "/api/v1/sessions/fake/"+v.ID+"/share", "mallory", "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("stranger share code = %d", rec.Code)
	}

	rec := h.do(http.MethodPost, "/api/v1/sessions/fake/"+v.ID+"/share", "otter", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("share code = %d %s", rec.Code, rec.Body.String())
	}
	share := decode[SessionShare](t, rec)
	if !strings.HasPrefix(share.URL, "/watch/") || share.Token == "" {
		t.Fatalf("unexpected share = %+v", share)
	}

	// Unauthenticated metadata & icon work via /api/v1/watch/{token}.
	metaRec := h.do(http.MethodGet, "/api/v1/watch/"+share.Token, "", "", nil)
	if metaRec.Code != http.StatusOK {
		t.Fatalf("watch meta code = %d %s", metaRec.Code, metaRec.Body.String())
	}
	view := decode[WatchSessionView](t, metaRec)
	if view.ID != v.ID || view.Capabilities == nil || view.Capabilities.ADB || view.Capabilities.Shell {
		t.Fatalf("watch capabilities leaked or wrong view: %+v", view)
	}
	if view.IconURL != "" {
		if iconRec := h.do(http.MethodGet, view.IconURL, "", "", nil); iconRec.Code != http.StatusOK {
			t.Fatalf("watch icon code = %d", iconRec.Code)
		}
	}

	// Interactive device endpoints work without login via the session share token; SSH tunnels are rejected.
	if r := h.do(http.MethodGet, "/api/v1/watch/"+share.Token+"/agent/v1/device", "", "", nil); r.Code != http.StatusOK {
		t.Fatalf("watch device state = %d %s", r.Code, r.Body.String())
	}
	if r := h.do(http.MethodPost, "/api/v1/watch/"+share.Token+"/ip-info", "", "", map[string]any{"addresses": []string{"10.1.2.3"}}); r.Code != http.StatusOK {
		t.Fatalf("watch ip-info = %d %s", r.Code, r.Body.String())
	}
	if r := h.do(http.MethodPost, "/api/v1/watch/"+share.Token+"/heartbeat", "", "", map[string]any{"active": true}); r.Code != http.StatusNoContent {
		t.Fatalf("watch heartbeat = %d %s", r.Code, r.Body.String())
	}
	if r := h.do(http.MethodPost, "/api/v1/watch/"+share.Token+"/agent/v1/clipboard", "", "", map[string]string{"text": "hi"}); r.Code != http.StatusNoContent && r.Code != http.StatusOK {
		t.Fatalf("watch post clipboard = %d %s", r.Code, r.Body.String())
	}
	if r := h.do(http.MethodGet, "/api/v1/watch/"+share.Token+"/agent/v1/tunnels", "", "", nil); r.Code != http.StatusForbidden {
		t.Fatalf("watch tunnels = %d, want 403", r.Code)
	}
	if r := h.do(http.MethodGet, "/api/v1/watch/bad-token", "", "", nil); r.Code != http.StatusNotFound {
		t.Fatalf("bad token = %d, want 404", r.Code)
	}

	// Scrcpy WebSocket streams through watch proxy with readonly=1 and accepts frames.
	ts := httptest.NewServer(h.handler)
	t.Cleanup(ts.Close)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/watch/" + share.Token + "/agent/display/scrcpy"
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("watch scrcpy dial: %v", err)
	}
	typ, frame, err := conn.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || len(frame) == 0 {
		t.Fatalf("watch scrcpy read: typ=%v len=%d err=%v", typ, len(frame), err)
	}
	_ = conn.Close(websocket.StatusNormalClosure, "")

	// Stopping the session causes /api/v1/watch/{token} to return 404.
	if r := h.do(http.MethodDelete, "/api/v1/sessions/fake/"+v.ID, "otter", "", nil); r.Code != http.StatusNoContent {
		t.Fatalf("delete session = %d", r.Code)
	}
	if r := h.do(http.MethodGet, "/api/v1/watch/"+share.Token, "", "", nil); r.Code != http.StatusNotFound {
		t.Fatalf("stopped watch = %d, want 404", r.Code)
	}
}
