package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func (h *harness) savePixelFrame(user, sessionID string, screen, reference []byte, frame map[string]any) *httptest.ResponseRecorder {
	h.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for name, content := range map[string][]byte{"screen": screen, "reference": reference} {
		part, _ := w.CreateFormFile(name, name+".png")
		_, _ = part.Write(content)
	}
	raw, _ := json.Marshal(frame)
	_ = w.WriteField("frame", string(raw))
	_ = w.Close()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/fake/"+sessionID+"/recording/pixel-perfect", &buf)
	r.Header.Set("Content-Type", w.FormDataContentType())
	r.Header.Set("Remote-User", user)
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, r)
	return rec
}

func TestRecordingPixelFrames(t *testing.T) {
	h := newRecordingHarness(t, nil)
	v := decode[SessionView](t, h.do(http.MethodPost, "/api/v1/sessions", "alice", "", map[string]any{
		"source": "local", "artifactId": encodeID("hello.apk"), "provider": "fake",
	}))
	h.waitReady(v.ID)
	time.Sleep(700 * time.Millisecond)

	png := testPNG(t, 36, 78)
	frame := map[string]any{
		"name": "Login", "width": 36, "height": 78, "padding": map[string]int{"top": 3, "bottom": 2},
		"image": map[string]int{"x": 0, "y": 10, "w": 36, "h": 60},
		"color": "blue", "opacity": 0.5, "blend": "normal",
		"marks": []map[string]any{{"x": 2, "y": 10, "w": 8, "h": 4, "note": " icon too low "}},
	}
	if rec := h.savePixelFrame("bob", v.ID, png, png, frame); rec.Code != http.StatusForbidden {
		t.Fatalf("bob saves into alice's recording: %d", rec.Code)
	}
	if rec := h.savePixelFrame("alice", v.ID, testPNG(t, 10, 10), png, frame); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a screen of another size: %d", rec.Code)
	}
	frame["marks"] = []map[string]any{{"x": 30, "y": 0, "w": 10, "h": 4}}
	if rec := h.savePixelFrame("alice", v.ID, png, png, frame); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a mark outside the frame: %d", rec.Code)
	}
	frame["marks"] = []map[string]any{{"x": 2, "y": 10, "w": 8, "h": 4, "note": " icon too low "}}
	rec := h.savePixelFrame("alice", v.ID, png, png, frame)
	saved := decode[PixelFrame](t, rec)
	if rec.Code != http.StatusCreated || saved.ID == "" || saved.T < 600 || saved.Marks[0].Note != "icon too low" || saved.ScreenURL == "" {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	h.stop("alice", v.ID)

	list := decode[RecordingList](t, h.do(http.MethodGet, "/api/v1/recordings", "alice", "", nil))
	if len(list.Items) != 1 {
		t.Fatalf("a recording with a saved frame should be kept: %+v", list.Items)
	}
	id := list.Items[0].ID
	detail := decode[RecordingDetail](t, h.do(http.MethodGet, "/api/v1/recordings/"+id, "alice", "", nil))
	if len(detail.Pixel) != 1 || detail.Pixel[0].ID != saved.ID || detail.Pixel[0].Padding.Top != 3 || detail.Pixel[0].Image == nil || detail.Pixel[0].Image.H != 60 {
		t.Fatalf("frames in the recording: %+v", detail.Pixel)
	}
	got := h.do(http.MethodGet, detail.Pixel[0].ReferenceURL, "alice", "", nil)
	if got.Code != http.StatusOK || got.Header().Get("Content-Type") != "image/png" || !bytes.Equal(got.Body.Bytes(), png) {
		t.Fatalf("reference picture: %d %v", got.Code, got.Header())
	}

	token := decode[RecordingView](t, h.do(http.MethodPost, "/api/v1/recordings/"+id+"/share", "alice", "", nil)).Share.Token
	shared := decode[RecordingDetail](t, h.do(http.MethodGet, "/api/v1/shared/"+token, "", "", nil))
	if len(shared.Pixel) != 1 || h.do(http.MethodGet, shared.Pixel[0].ScreenURL, "", "", nil).Code != http.StatusOK {
		t.Fatalf("a share link should show the frames: %+v", shared.Pixel)
	}

	if rec := h.do(http.MethodDelete, "/api/v1/recordings/"+id+"/pixel-perfect/"+saved.ID, "bob", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("bob deletes alice's frame: %d", rec.Code)
	}
	if rec := h.do(http.MethodDelete, "/api/v1/recordings/"+id+"/pixel-perfect/"+saved.ID, "alice", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if d := decode[RecordingDetail](t, h.do(http.MethodGet, "/api/v1/recordings/"+id, "alice", "", nil)); len(d.Pixel) != 0 {
		t.Fatalf("frame still there: %+v", d.Pixel)
	}
	if rec := h.do(http.MethodGet, detail.Pixel[0].ScreenURL, "alice", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("the picture outlived its frame: %d", rec.Code)
	}
}
