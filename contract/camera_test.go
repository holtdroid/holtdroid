package contract_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/provider/fake"
)

var pngHead = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

func fakeAgent(t *testing.T) *contract.AgentClient {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	p := fake.New(fake.Config{Slots: 1, StepDelay: time.Millisecond, PublicURL: srv.URL})
	srv.Config.Handler = p.AgentHandler()
	ctx := context.Background()
	s, err := p.Create(ctx, contract.CreateSession{ArtifactURL: "http://api/x", ArtifactRef: "src/x", Package: "com.example.shop", Owner: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && s.State != contract.StateReady; i++ {
		time.Sleep(5 * time.Millisecond)
		s, _ = p.Get(ctx, s.ID)
	}
	if s.State != contract.StateReady {
		t.Fatalf("session state = %s", s.State)
	}
	return contract.NewAgentClient(s.AgentURL, nil)
}

func TestAgentCameraUpload(t *testing.T) {
	ac := fakeAgent(t)
	ctx := t.Context()
	png := append(append([]byte{}, pngHead...), "rest of the picture"...)

	c, err := ac.UploadCamera(ctx, contract.CameraUpload{File: "qr.png", ContentType: "image/png"}, io.NopCloser(bytes.NewReader(png)))
	if err != nil || c.Source != contract.CameraFile || c.File != "qr.png" || !strings.HasPrefix(c.MediaID, "upload-") || len(c.MediaID) != 39 {
		t.Fatalf("upload = %+v, %v", c, err)
	}
	again, err := ac.UploadCamera(ctx, contract.CameraUpload{ContentType: "image/png"}, bytes.NewReader(png))
	if err != nil || again.MediaID != c.MediaID || again.File != "" {
		t.Fatalf("same file again = %+v, %v", again, err)
	}
	if got, err := ac.Camera(ctx); err != nil || got.MediaID != c.MediaID {
		t.Fatalf("camera = %+v, %v", got, err)
	}

	tooLarge := io.MultiReader(bytes.NewReader(pngHead), io.LimitReader(zeros{}, contract.CameraFileMaxSize))
	for _, tc := range []struct {
		name, contentType string
		body              io.Reader
		want              error
	}{
		{"not media", "application/json", strings.NewReader(`{}`), contract.ErrInvalid},
		{"no type", "", bytes.NewReader(png), contract.ErrInvalid},
		{"text as an image", "image/png", strings.NewReader("<html><body>hi</body></html>"), contract.ErrInvalid},
		{"a sound", "video/mp4", strings.NewReader("ID3\x03\x00\x00\x00\x00\x00\x00"), contract.ErrInvalid},
		{"empty", "image/png", strings.NewReader(""), contract.ErrInvalid},
		{"declared too large", "image/png", bytes.NewReader(make([]byte, contract.CameraFileMaxSize+1)), contract.ErrTooLarge},
		{"streamed too large", "image/png", tooLarge, contract.ErrTooLarge},
	} {
		if _, err := ac.UploadCamera(ctx, contract.CameraUpload{ContentType: tc.contentType}, tc.body); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	if got, err := ac.Camera(ctx); err != nil || got.MediaID != c.MediaID {
		t.Fatalf("a refused upload changed the camera: %+v, %v", got, err)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}
