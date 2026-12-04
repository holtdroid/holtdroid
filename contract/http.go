package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/holtdroid/holtdroid/telemetry"
)

func toHuma(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, ErrNoCapacity):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, ErrInvalid):
		return huma.Error400BadRequest(err.Error())
	case errors.Is(err, ErrBusy):
		return huma.Error423Locked(err.Error())
	case errors.Is(err, ErrTooLarge):
		return huma.Error413RequestEntityTooLarge(err.Error())
	case errors.Is(err, ErrUnsupported):
		return huma.Error501NotImplemented(err.Error())
	case errors.Is(err, ErrNoSpace):
		return huma.NewError(http.StatusInsufficientStorage, err.Error())
	default:
		return huma.Error500InternalServerError(err.Error())
	}
}

type idInput struct {
	ID string `path:"id" minLength:"1"`
}

type body[T any] struct {
	Body T
}

func registerHealth(api huma.API, tag string) {
	huma.Register(api, huma.Operation{OperationID: "health", Method: http.MethodGet, Path: "/v1/health", Tags: []string{tag}},
		func(context.Context, *struct{}) (*body[Health], error) {
			return &body[Health]{Health{OK: true}}, nil
		})
}

type client struct {
	base string
	hc   *http.Client
}

func newClient(baseURL string, hc *http.Client) client {
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	if hc.Transport == nil {
		traced := *hc
		traced.Transport = telemetry.Transport(nil)
		hc = &traced
	}
	return client{base: strings.TrimRight(baseURL, "/"), hc: hc}
}

func (c client) withTimeout(d time.Duration) client {
	hc := *c.hc
	hc.Timeout = d
	return client{base: c.base, hc: &hc}
}

const (
	installTimeout       = 10 * time.Minute
	recordingStopTimeout = time.Minute
)

type ErrorDetail struct {
	Message  string `json:"message"`
	Location string `json:"location"`
}

type StatusError struct {
	Status int
	Detail string
	Errors []ErrorDetail
}

func (e *StatusError) Error() string {
	if len(e.Errors) == 0 {
		return e.Detail
	}
	parts := make([]string, 0, min(len(e.Errors), 4))
	for i, d := range e.Errors {
		if i >= 4 {
			parts = append(parts, fmt.Sprintf("+%d more", len(e.Errors)-i))
			break
		}
		if d.Location != "" {
			parts = append(parts, d.Location+": "+d.Message)
		} else if d.Message != "" {
			parts = append(parts, d.Message)
		}
	}
	if len(parts) == 0 {
		return e.Detail
	}
	return e.Detail + " (" + strings.Join(parts, "; ") + ")"
}

func (e *StatusError) Unwrap() error {
	switch e.Status {
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusConflict:
		return ErrNoCapacity
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return ErrInvalid
	case http.StatusLocked:
		return ErrBusy
	case http.StatusRequestEntityTooLarge:
		return ErrTooLarge
	case http.StatusNotImplemented:
		return ErrUnsupported
	case http.StatusInsufficientStorage:
		return ErrNoSpace
	}
	return nil
}

func (c client) raw(ctx context.Context, method, path string, in any) (*http.Response, error) {
	if in == nil {
		return c.stream(ctx, method, path, "", nil)
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	return c.stream(ctx, method, path, "application/json", bytes.NewReader(raw))
}

func (c client) stream(ctx context.Context, method, path, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		var problem struct {
			Detail string        `json:"detail"`
			Errors []ErrorDetail `json:"errors"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&problem)
		if problem.Detail == "" {
			problem.Detail = resp.Status
		}
		return nil, &StatusError{Status: resp.StatusCode, Detail: problem.Detail, Errors: problem.Errors}
	}
	return resp, nil
}

func (c client) do(ctx context.Context, method, path string, in, out any) error {
	resp, err := c.raw(ctx, method, path, in)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// NewAPI creates a huma API on mux for a contract server. The OpenAPI
// document is served at /openapi.json.
func NewAPI(mux *http.ServeMux, title string) huma.API {
	cfg := huma.DefaultConfig(title, "v1")
	cfg.DocsPath = ""
	cfg.SchemasPath = ""
	cfg.CreateHooks = nil
	api := humago.New(mux, cfg)
	telemetry.Instrument(api, title)
	return api
}

// AgentOpenAPI describes the device agent API, used to generate the web client.
func AgentOpenAPI() *huma.OpenAPI {
	api := NewAPI(http.NewServeMux(), "Holtdroid device agent")
	RegisterAgent(api, nil)
	return api.OpenAPI()
}

func init() {
	huma.DefaultArrayNullable = false
}

// HumaError maps the contract's sentinel errors to HTTP problems, for
// servers of contracts built on this package.
func HumaError(err error) error { return toHuma(err) }

// RegisterHealth serves GET /v1/health for a contract server.
func RegisterHealth(api huma.API, tag string) { registerHealth(api, tag) }

// Client calls a contract server: JSON bodies, traced transport and
// StatusError for responses outside 2xx.
type Client struct{ c client }

func NewClient(baseURL string, hc *http.Client) *Client {
	return &Client{newClient(baseURL, hc)}
}

func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	return c.c.do(ctx, method, path, in, out)
}
