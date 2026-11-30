package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/holtdroid/internal/audit"
	"github.com/holtdroid/holtdroid/internal/contract"
	"github.com/holtdroid/holtdroid/internal/storage"
)

const maxPixelFrames = 50

var pixelFile = regexp.MustCompile(`^pixel-[0-9a-f]{8}-(screen|reference)\.png$`)

// PixelFrame is a Pixel perfect comparison saved into a recording: the
// screen, the reference laid over it at the same size, and how it was set up.
type PixelFrame struct {
	ID           string      `json:"id"`
	T            int64       `json:"t" doc:"milliseconds since the recording started"`
	Name         string      `json:"name" maxLength:"120" doc:"the reference's name"`
	Width        int         `json:"width" doc:"pixels of both pictures"`
	Height       int         `json:"height"`
	Padding      PixelInsets `json:"padding" doc:"pixels kept clear of the reference along each edge"`
	Image        *PixelBox   `json:"image,omitempty" doc:"where the reference lies, which may reach past the frame"`
	Color        string      `json:"color" enum:"blue,red" doc:"how the padding is drawn"`
	Opacity      float64     `json:"opacity" minimum:"0" maximum:"1"`
	Blend        string      `json:"blend" enum:"normal,difference,invert"`
	Marks        []PixelMark `json:"marks" maxItems:"50" doc:"areas marked as problems"`
	CreatedAt    time.Time   `json:"createdAt"`
	ScreenURL    string      `json:"screenUrl,omitempty"`
	ReferenceURL string      `json:"referenceUrl,omitempty"`
}

type PixelInsets struct {
	Top    int `json:"top" minimum:"0"`
	Right  int `json:"right" minimum:"0"`
	Bottom int `json:"bottom" minimum:"0"`
	Left   int `json:"left" minimum:"0"`
}

type PixelBox struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w" minimum:"1"`
	H int `json:"h" minimum:"1"`
}

type PixelMark struct {
	X    int    `json:"x" minimum:"0"`
	Y    int    `json:"y" minimum:"0"`
	W    int    `json:"w" minimum:"1"`
	H    int    `json:"h" minimum:"1"`
	Note string `json:"note,omitempty" maxLength:"200"`
}

type pixelFrames struct {
	Items []PixelFrame `json:"items"`
}

func (r *recordingStore) pixelFrames(ctx context.Context, ref recordingRef) []PixelFrame {
	f, err := readJSON[pixelFrames](ctx, r.store, r.metaKey(ref, ".pixel.json"))
	if err != nil || f.Items == nil {
		return []PixelFrame{}
	}
	return f.Items
}

func pixelFrameFiles(id string) (screen, reference string) {
	return "pixel-" + id + "-screen.png", "pixel-" + id + "-reference.png"
}

func pixelFrameViews(items []PixelFrame, files string) []PixelFrame {
	out := slices.Clone(items)
	for i := range out {
		screen, reference := pixelFrameFiles(out[i].ID)
		out[i].ScreenURL, out[i].ReferenceURL = files+screen, files+reference
	}
	return out
}

func (f PixelFrame) validate() error {
	if f.Width <= 0 || f.Height <= 0 {
		return fmt.Errorf("%w: the frame has no size", contract.ErrInvalid)
	}
	p := f.Padding
	if p.Top < 0 || p.Right < 0 || p.Bottom < 0 || p.Left < 0 || p.Top+p.Bottom >= f.Height || p.Left+p.Right >= f.Width {
		return fmt.Errorf("%w: the padding leaves nothing of the frame", contract.ErrInvalid)
	}
	if i := f.Image; i != nil && (i.W < 1 || i.H < 1 || i.W > 64*f.Width || i.H > 64*f.Height) {
		return fmt.Errorf("%w: the reference's place makes no sense", contract.ErrInvalid)
	}
	if len(f.Marks) > 50 {
		return fmt.Errorf("%w: at most 50 marks", contract.ErrInvalid)
	}
	for _, m := range f.Marks {
		if m.X < 0 || m.Y < 0 || m.W < 1 || m.H < 1 || m.X+m.W > f.Width || m.Y+m.H > f.Height || len([]rune(m.Note)) > 200 {
			return fmt.Errorf("%w: a mark lies outside the frame", contract.ErrInvalid)
		}
	}
	if f.Opacity < 0 || f.Opacity > 1 || !slices.Contains([]string{"normal", "difference", "invert"}, f.Blend) ||
		!slices.Contains([]string{"blue", "red"}, f.Color) {
		return fmt.Errorf("%w: unknown view settings", contract.ErrInvalid)
	}
	return nil
}

type pixelFrameInput struct {
	Provider string `path:"provider"`
	ID       string `path:"id"`
	RawBody  huma.MultipartFormFiles[struct {
		Screen    huma.FormFile `form:"screen" contentType:"image/png,application/octet-stream" required:"true" doc:"the screen as compared"`
		Reference huma.FormFile `form:"reference" contentType:"image/png,application/octet-stream" required:"true" doc:"the reference laid out over a picture of the screen's size, transparent around it"`
		Frame     string        `form:"frame" required:"true" doc:"a PixelFrame as JSON; id, t and createdAt are set by the server"`
	}]
}

type pixelFramePath struct {
	ID    string `path:"id"`
	Frame string `path:"frame"`
}

func (s *Server) readPixelPNG(f huma.FormFile, w, h int) ([]byte, error) {
	limit := int64(s.cfg.Recordings.MaxFileSize)
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("%w: a picture is larger than %d bytes", contract.ErrTooLarge, limit)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width != w || cfg.Height != h {
		return nil, fmt.Errorf("%w: the pictures must be %d×%d PNGs", contract.ErrInvalid, w, h)
	}
	return raw, nil
}

func (s *Server) addPixelFrame(ctx context.Context, in *pixelFrameInput, ev *audit.Event) (PixelFrame, error) {
	if s.recordings == nil {
		return PixelFrame{}, errRecordingsDisabled
	}
	form := in.RawBody.Data()
	defer form.Screen.Close()
	defer form.Reference.Close()
	var f PixelFrame
	if err := json.Unmarshal([]byte(form.Frame), &f); err != nil {
		return PixelFrame{}, fmt.Errorf("%w: frame: %w", contract.ErrInvalid, err)
	}
	f.Name = cleanReferenceName(f.Name)
	if f.Marks == nil {
		f.Marks = []PixelMark{}
	}
	for i := range f.Marks {
		f.Marks[i].Note = strings.TrimSpace(f.Marks[i].Note)
	}
	if err := f.validate(); err != nil {
		return PixelFrame{}, err
	}
	if int64(f.Width)*int64(f.Height) > 64<<20 {
		return PixelFrame{}, fmt.Errorf("%w: the frame is larger than 64 megapixels", contract.ErrInvalid)
	}
	screen, err := s.readPixelPNG(form.Screen, f.Width, f.Height)
	if err != nil {
		return PixelFrame{}, err
	}
	reference, err := s.readPixelPNG(form.Reference, f.Width, f.Height)
	if err != nil {
		return PixelFrame{}, err
	}

	_, sess, err := s.ownedSession(ctx, in.Provider, in.ID)
	if err != nil {
		return PixelFrame{}, err
	}
	ev.Artifact = sess.ArtifactRef
	c, err := s.agentClient(ctx, in.Provider, in.ID)
	if err != nil {
		return PixelFrame{}, err
	}
	st, err := c.Recording(ctx)
	if err != nil {
		return PixelFrame{}, err
	}
	if !st.Active || st.ID == "" {
		return PixelFrame{}, fmt.Errorf("%w: nothing is being recorded", contract.ErrInvalid)
	}
	ref := recordingRef{userDir(sess.Owner), st.ID}
	meta, err := s.recordings.meta(ctx, ref, s.now())
	if err != nil {
		return PixelFrame{}, err
	}
	if meta.Session != sess.ID {
		return PixelFrame{}, fmt.Errorf("%w: recording %s", contract.ErrNotFound, st.ID)
	}
	ev.Details = map[string]string{"recording": st.ID, "name": f.Name}
	items := s.recordings.pixelFrames(ctx, ref)
	if len(items) >= maxPixelFrames {
		return PixelFrame{}, fmt.Errorf("%w: a recording keeps at most %d Pixel perfect frames", contract.ErrInvalid, maxPixelFrames)
	}
	f.ID, f.T, f.CreatedAt, f.ScreenURL, f.ReferenceURL = randomHex(4), st.Duration, s.now().UTC(), "", ""
	screenFile, referenceFile := pixelFrameFiles(f.ID)
	for name, data := range map[string][]byte{screenFile: screen, referenceFile: reference} {
		if err := s.recordings.store.Put(ctx, s.recordings.fileKey(ref, name), bytes.NewReader(data), int64(len(data))); err != nil {
			return PixelFrame{}, err
		}
	}
	items = append(items, f)
	slices.SortStableFunc(items, func(a, b PixelFrame) int { return cmp.Compare(a.T, b.T) })
	if err := writeJSON(ctx, s.recordings.store, s.recordings.metaKey(ref, ".pixel.json"), pixelFrames{Items: items}); err != nil {
		return PixelFrame{}, err
	}
	s.activity.Mark(sessionKey{in.Provider, in.ID})
	return pixelFrameViews([]PixelFrame{f}, ownBase(st.ID)+"files/")[0], nil
}

func (s *Server) deletePixelFrame(ctx context.Context, in *pixelFramePath) error {
	e, err := s.ownRecording(ctx, in.ID)
	if err != nil {
		return err
	}
	items := s.recordings.pixelFrames(ctx, e.ref)
	i := slices.IndexFunc(items, func(f PixelFrame) bool { return f.ID == in.Frame })
	if i < 0 {
		return fmt.Errorf("%w: frame %s", contract.ErrNotFound, in.Frame)
	}
	items = slices.Delete(items, i, i+1)
	if err := writeJSON(ctx, s.recordings.store, s.recordings.metaKey(e.ref, ".pixel.json"), pixelFrames{Items: items}); err != nil {
		return err
	}
	screen, reference := pixelFrameFiles(in.Frame)
	for _, name := range []string{screen, reference} {
		if err := s.recordings.store.Delete(ctx, s.recordings.fileKey(e.ref, name)); err != nil && !errors.Is(err, storage.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *Server) registerPixelFrames(api huma.API) {
	tags := []string{"ui"}

	huma.Register(api, huma.Operation{
		OperationID: "addPixelFrame", Method: http.MethodPost, Path: "/api/v1/sessions/{provider}/{id}/recording/pixel-perfect", Tags: tags,
		DefaultStatus: http.StatusCreated, MaxBodyBytes: 2*int64(s.cfg.Recordings.MaxFileSize) + 1<<20,
		Description: "Saves a Pixel perfect comparison into the session's running recording at this moment. 422 when nothing is being recorded.",
	}, func(ctx context.Context, in *pixelFrameInput) (*out[PixelFrame], error) {
		ev := audit.Event{Action: audit.RecordingPixel, Provider: in.Provider, Session: in.ID}
		f, err := s.addPixelFrame(ctx, in, &ev)
		s.emitResult(ctx, ev, err)
		if err != nil {
			return nil, httpError(err)
		}
		return &out[PixelFrame]{f}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deletePixelFrame", Method: http.MethodDelete, Path: "/api/v1/recordings/{id}/pixel-perfect/{frame}", Tags: tags,
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *pixelFramePath) (*struct{}, error) {
		return nil, httpError(s.deletePixelFrame(ctx, in))
	})
}
