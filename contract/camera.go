package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// AgentCameraPath is the agent's WebSocket that takes the browser's camera:
// binary messages are JPEG frames. While it is open the device's camera
// shows them.
const AgentCameraPath = "/camera/browser"

type CameraSource string

const (
	CameraBars    CameraSource = "bars"
	CameraBlack   CameraSource = "black"
	CameraFile    CameraSource = "file"
	CameraBrowser CameraSource = "browser"
)

type Camera struct {
	Available bool         `json:"available" doc:"the device has Holtdroid's camera (redroid images with the camera HAL)"`
	Source    CameraSource `json:"source" enum:"bars,black,file,browser" doc:"bars: a test card with a running clock; black: no picture; file: an image or a video from the media library, on repeat; browser: the viewer's camera"`
	MediaID   string       `json:"mediaId,omitempty" doc:"the media file showing while the source is file"`
	File      string       `json:"file,omitempty" doc:"its name"`
	InUse     bool         `json:"inUse" doc:"an app has the camera open now"`
	Error     string       `json:"error,omitempty" doc:"why the last source stopped"`
}

type SetCamera struct {
	Source  CameraSource `json:"source" enum:"bars,black,file"`
	FileURL string       `json:"fileUrl,omitempty" format:"uri" doc:"where the agent downloads the file; only for the file source"`
	MediaID string       `json:"mediaId,omitempty" maxLength:"64"`
	File    string       `json:"file,omitempty" maxLength:"200"`
	Image   bool         `json:"image,omitempty" doc:"the file is a still image"`
}

type setCameraInput struct {
	Body SetCamera
}

// CameraFileMaxSize caps a file uploaded to the camera.
const CameraFileMaxSize = 64 << 20

// CameraUpload describes a file sent in the body of PUT /v1/camera/file.
type CameraUpload struct {
	File        string
	ContentType string
	// Image is set by the agent's handler from the declared and sniffed type.
	Image bool
}

type uploadCameraInput struct {
	File          string `query:"file" maxLength:"200" doc:"the file's name, shown as the camera's file"`
	ContentType   string `header:"Content-Type" doc:"an image/* or video/* type"`
	ContentLength int64  `header:"Content-Length"`
	body          io.Reader
}

func (in *uploadCameraInput) Resolve(ctx huma.Context) []error {
	in.body = ctx.BodyReader()
	return nil
}

func (in *uploadCameraInput) upload() (CameraUpload, io.Reader, error) {
	if in.ContentLength > CameraFileMaxSize {
		return CameraUpload{}, nil, errCameraFileSize
	}
	declared, _, _ := mime.ParseMediaType(in.ContentType)
	image := strings.HasPrefix(declared, "image/")
	if !image && !strings.HasPrefix(declared, "video/") {
		return CameraUpload{}, nil, fmt.Errorf("%w: the camera takes an image/* or video/* file, not %q", ErrInvalid, in.ContentType)
	}
	head := make([]byte, 512)
	n, err := io.ReadFull(in.body, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return CameraUpload{}, nil, err
	}
	if n == 0 {
		return CameraUpload{}, nil, fmt.Errorf("%w: the file is empty", ErrInvalid)
	}
	head = head[:n]
	switch sniffed := http.DetectContentType(head); {
	case strings.HasPrefix(sniffed, "image/"):
		image = true
	case strings.HasPrefix(sniffed, "video/"), sniffed == "application/ogg":
		image = false
	case sniffed != "application/octet-stream":
		return CameraUpload{}, nil, fmt.Errorf("%w: the file is %s, not an image or a video", ErrInvalid, sniffed)
	}
	r := &cappedReader{r: io.MultiReader(bytes.NewReader(head), in.body), left: CameraFileMaxSize}
	return CameraUpload{File: in.File, ContentType: declared, Image: image}, r, nil
}

var errCameraFileSize = fmt.Errorf("%w: the camera takes files up to %d bytes", ErrTooLarge, CameraFileMaxSize)

type cappedReader struct {
	r    io.Reader
	left int64
}

func (c *cappedReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.left -= int64(n)
	if c.left < 0 {
		return 0, errCameraFileSize
	}
	return n, err
}

func registerCamera(api huma.API, a Agent, tags []string) {
	huma.Register(api, huma.Operation{OperationID: "getCamera", Method: http.MethodGet, Path: "/v1/camera", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*body[Camera], error) {
			return &body[Camera]{a.Camera(ctx)}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "setCamera", Method: http.MethodPut, Path: "/v1/camera", Tags: tags,
		Description: "Replaces what the device's camera shows. The browser's camera takes over through " + AgentCameraPath + " instead.",
	}, func(ctx context.Context, in *setCameraInput) (*body[Camera], error) {
		c, err := a.SetCamera(ctx, in.Body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[Camera]{c}, nil
	})

	binary := &huma.Schema{Type: "string", Format: "binary"}
	huma.Register(api, huma.Operation{
		OperationID: "uploadCamera", Method: http.MethodPut, Path: "/v1/camera/file", Tags: tags,
		Description: "Shows the image or video in the request body on the device's camera, for callers whose devices can't reach a fileUrl. " +
			"The agent keeps it like a downloaded file and answers with its mediaId. 413 over CameraFileMaxSize, 400 for anything but an image or a video.",
		RequestBody:     &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"image/*": {Schema: binary}, "video/*": {Schema: binary}}},
		BodyReadTimeout: -1,
	}, func(ctx context.Context, in *uploadCameraInput) (*body[Camera], error) {
		up, r, err := in.upload()
		if err != nil {
			return nil, toHuma(err)
		}
		c, err := a.UploadCamera(ctx, up, r)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[Camera]{c}, nil
	})
}

func (a *AgentClient) Camera(ctx context.Context) (Camera, error) {
	var c Camera
	err := a.c.do(ctx, http.MethodGet, "/v1/camera", nil, &c)
	return c, err
}

func (a *AgentClient) SetCamera(ctx context.Context, in SetCamera) (Camera, error) {
	var c Camera
	err := a.c.withTimeout(installTimeout).do(ctx, http.MethodPut, "/v1/camera", in, &c)
	return c, err
}

// UploadCamera sends file in the request body and shows it on the camera;
// in.Image is decided by the agent.
func (a *AgentClient) UploadCamera(ctx context.Context, in CameraUpload, file io.Reader) (Camera, error) {
	path := "/v1/camera/file"
	if in.File != "" {
		path += "?" + url.Values{"file": {in.File}}.Encode()
	}
	resp, err := a.c.withTimeout(installTimeout).stream(ctx, http.MethodPut, path, in.ContentType, file)
	if err != nil {
		return Camera{}, err
	}
	defer resp.Body.Close()
	var c Camera
	return c, json.NewDecoder(resp.Body).Decode(&c)
}
