package docker

import (
	"archive/tar"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
)

const apiVersion = "v1.44"

var errNotFound = errors.New("docker: not found")

// Engine is the subset of the Docker Engine API provider-docker uses.
type Engine interface {
	Info(ctx context.Context) (DaemonInfo, error)
	ListContainers(ctx context.Context, labels map[string]string) ([]ContainerSummary, error)
	InspectContainer(ctx context.Context, id string) (ContainerInspect, error)
	CreateContainer(ctx context.Context, name string, spec ContainerCreate) (string, error)
	StartContainer(ctx context.Context, id string) error
	StopContainer(ctx context.Context, id string, timeoutSeconds int) error
	RemoveContainer(ctx context.Context, id string, force, volumes bool) error
	WaitContainer(ctx context.Context, id string) (int64, error)
	PutArchive(ctx context.Context, id, destPath string, tarData []byte) error
	CopyToContainer(ctx context.Context, id, destPath string, content io.Reader) error
	CopyFromContainer(ctx context.Context, id, srcPath string) (io.ReadCloser, error)
	ImageExists(ctx context.Context, ref string) (bool, error)
	PullImage(ctx context.Context, ref string) error
	InspectNetwork(ctx context.Context, name string) (NetworkInfo, error)
	CreateVolume(ctx context.Context, name string, labels map[string]string) error
	RemoveVolume(ctx context.Context, name string, force bool) error
	ListVolumes(ctx context.Context, labels map[string]string) ([]VolumeSummary, error)
}

type DaemonInfo struct {
	Name            string `json:"Name"`
	OperatingSystem string `json:"OperatingSystem"`
	KernelVersion   string `json:"KernelVersion"`
	Architecture    string `json:"Architecture"`
	NCPU            int    `json:"NCPU"`
	MemTotal        int64  `json:"MemTotal"`
	ServerVersion   string `json:"ServerVersion"`
	SwapLimit       bool   `json:"SwapLimit"`
}

type ContainerSummary struct {
	ID              string            `json:"Id"`
	Names           []string          `json:"Names"`
	Image           string            `json:"Image"`
	State           string            `json:"State"`
	Status          string            `json:"Status"`
	Created         int64             `json:"Created"`
	Labels          map[string]string `json:"Labels"`
	NetworkSettings struct {
		Networks map[string]EndpointSettings `json:"Networks"`
	} `json:"NetworkSettings"`
}

type EndpointSettings struct {
	NetworkID string `json:"NetworkID"`
	IPAddress string `json:"IPAddress"`
}

type ContainerInspect struct {
	ID      string `json:"Id"`
	Name    string `json:"Name"`
	Created string `json:"Created"`
	Config  struct {
		Image  string            `json:"Image"`
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	State struct {
		Status     string `json:"Status"`
		Running    bool   `json:"Running"`
		OOMKilled  bool   `json:"OOMKilled"`
		Dead       bool   `json:"Dead"`
		ExitCode   int    `json:"ExitCode"`
		Error      string `json:"Error"`
		FinishedAt string `json:"FinishedAt"`
	} `json:"State"`
	NetworkSettings struct {
		Networks map[string]EndpointSettings `json:"Networks"`
	} `json:"NetworkSettings"`
}

type ContainerCreate struct {
	Image            string            `json:"Image"`
	User             string            `json:"User,omitempty"`
	Entrypoint       []string          `json:"Entrypoint,omitempty"`
	Cmd              []string          `json:"Cmd,omitempty"`
	Env              []string          `json:"Env,omitempty"`
	Labels           map[string]string `json:"Labels,omitempty"`
	HostConfig       HostConfig        `json:"HostConfig"`
	NetworkingConfig *NetworkingConfig `json:"NetworkingConfig,omitempty"`
}

type HostConfig struct {
	NetworkMode       string          `json:"NetworkMode,omitempty"`
	CapAdd            []string        `json:"CapAdd,omitempty"`
	CapDrop           []string        `json:"CapDrop,omitempty"`
	Privileged        bool            `json:"Privileged,omitempty"`
	SecurityOpt       []string        `json:"SecurityOpt,omitempty"`
	CgroupnsMode      string          `json:"CgroupnsMode,omitempty"`
	Devices           []DeviceMapping `json:"Devices,omitempty"`
	DeviceCgroupRules []string        `json:"DeviceCgroupRules,omitempty"`
	Binds             []string        `json:"Binds,omitempty"`
	Mounts            []Mount         `json:"Mounts,omitempty"`
	Memory            int64           `json:"Memory,omitempty"`
	MemorySwap        int64           `json:"MemorySwap,omitempty"`
	NanoCPUs          int64           `json:"NanoCpus,omitempty"`
	RestartPolicy     RestartPolicy   `json:"RestartPolicy"`
}

type DeviceMapping struct {
	PathOnHost        string `json:"PathOnHost"`
	PathInContainer   string `json:"PathInContainer"`
	CgroupPermissions string `json:"CgroupPermissions"`
}

type Mount struct {
	Type     string `json:"Type"`
	Source   string `json:"Source"`
	Target   string `json:"Target"`
	ReadOnly bool   `json:"ReadOnly,omitempty"`
}

type RestartPolicy struct {
	Name string `json:"Name"`
}

type NetworkingConfig struct {
	EndpointsConfig map[string]EndpointConfig `json:"EndpointsConfig,omitempty"`
}

type EndpointConfig struct{}

type NetworkInfo struct {
	ID     string `json:"Id"`
	Name   string `json:"Name"`
	Driver string `json:"Driver"`
}

type VolumeSummary struct {
	Name   string            `json:"Name"`
	Labels map[string]string `json:"Labels"`
}

// Client speaks the Docker Engine HTTP API over a Unix socket or TCP/HTTP URL.
type Client struct {
	base string
	hc   *http.Client
	pull *http.Client
}

// NewClient dials host (e.g. unix:///var/run/docker.sock, tcp://127.0.0.1:2375,
// http://...). Empty uses DOCKER_HOST or unix:///var/run/docker.sock.
func NewClient(host string) (*Client, error) {
	host = cmp.Or(host, os.Getenv("DOCKER_HOST"), "unix:///var/run/docker.sock")
	u, err := url.Parse(host)
	if err != nil {
		return nil, fmt.Errorf("docker host %q: %w", host, err)
	}
	var tr *http.Transport
	var base string
	switch u.Scheme {
	case "unix":
		sock := u.Path
		if sock == "" {
			sock = "/" + u.Host
		}
		tr = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sock)
			},
		}
		base = "http://docker"
	case "tcp":
		tr = http.DefaultTransport.(*http.Transport).Clone()
		base = "http://" + u.Host
	case "http", "https":
		tr = http.DefaultTransport.(*http.Transport).Clone()
		base = strings.TrimRight(host, "/")
	default:
		return nil, fmt.Errorf("docker host %q: unsupported scheme %q (use unix://, tcp:// or http://)", host, u.Scheme)
	}
	return &Client{
		base: base + "/" + apiVersion,
		hc:   &http.Client{Transport: tr, Timeout: 30 * time.Second},
		pull: &http.Client{Transport: tr},
	}, nil
}

func (c *Client) do(ctx context.Context, hc *http.Client, method, path string, body io.Reader, contentType string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		msg := dockerError(resp.Body)
		if resp.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("%w: %s", errNotFound, msg)
		}
		return nil, fmt.Errorf("docker %s %s: status %d: %s", method, path, resp.StatusCode, msg)
	}
	return resp, nil
}

func dockerError(r io.Reader) string {
	raw, _ := io.ReadAll(io.LimitReader(r, 4096))
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Message != "" {
		return e.Message
	}
	return strings.TrimSpace(string(raw))
}

func (c *Client) doJSON(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	ct := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
		ct = "application/json"
	}
	resp, err := c.do(ctx, c.hc, method, path, body, ct)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func labelFilters(labels map[string]string) string {
	list := make([]string, 0, len(labels))
	for k, v := range labels {
		if v == "" {
			list = append(list, k)
		} else {
			list = append(list, k+"="+v)
		}
	}
	b, _ := json.Marshal(map[string][]string{"label": list})
	return string(b)
}

func (c *Client) Info(ctx context.Context) (DaemonInfo, error) {
	var info DaemonInfo
	err := c.doJSON(ctx, http.MethodGet, "/info", nil, &info)
	return info, err
}

func (c *Client) ListContainers(ctx context.Context, labels map[string]string) ([]ContainerSummary, error) {
	q := url.Values{"all": {"1"}}
	if len(labels) > 0 {
		q.Set("filters", labelFilters(labels))
	}
	var out []ContainerSummary
	err := c.doJSON(ctx, http.MethodGet, "/containers/json?"+q.Encode(), nil, &out)
	return out, err
}

func (c *Client) InspectContainer(ctx context.Context, id string) (ContainerInspect, error) {
	var out ContainerInspect
	err := c.doJSON(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/json", nil, &out)
	return out, err
}

func (c *Client) CreateContainer(ctx context.Context, name string, spec ContainerCreate) (string, error) {
	q := url.Values{}
	if name != "" {
		q.Set("name", name)
	}
	path := "/containers/create"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var resp struct {
		ID string `json:"Id"`
	}
	err := c.doJSON(ctx, http.MethodPost, path, spec, &resp)
	return resp.ID, err
}

func (c *Client) StartContainer(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/start", nil, nil)
}

func (c *Client) StopContainer(ctx context.Context, id string, timeoutSeconds int) error {
	q := url.Values{"t": {strconv.Itoa(timeoutSeconds)}}
	err := c.doJSON(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/stop?"+q.Encode(), nil, nil)
	if errors.Is(err, errNotFound) {
		return nil
	}
	return err
}

func (c *Client) RemoveContainer(ctx context.Context, id string, force, volumes bool) error {
	q := url.Values{}
	if force {
		q.Set("force", "1")
	}
	if volumes {
		q.Set("v", "1")
	}
	path := "/containers/" + url.PathEscape(id)
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	err := c.doJSON(ctx, http.MethodDelete, path, nil, nil)
	if errors.Is(err, errNotFound) {
		return nil
	}
	return err
}

// WaitContainer blocks until the container exits and returns its exit code.
func (c *Client) WaitContainer(ctx context.Context, id string) (int64, error) {
	resp, err := c.do(ctx, c.pull, http.MethodPost, "/containers/"+url.PathEscape(id)+"/wait", nil, "")
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	var out struct {
		StatusCode int64 `json:"StatusCode"`
		Error      *struct {
			Message string `json:"Message"`
		} `json:"Error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, err
	}
	if out.Error != nil && out.Error.Message != "" {
		return out.StatusCode, fmt.Errorf("wait for container %s: %s", id, out.Error.Message)
	}
	return out.StatusCode, nil
}

func (c *Client) PutArchive(ctx context.Context, id, destPath string, tarData []byte) error {
	q := url.Values{"path": {destPath}}
	resp, err := c.do(ctx, c.hc, http.MethodPut, "/containers/"+url.PathEscape(id)+"/archive?"+q.Encode(), bytes.NewReader(tarData), "application/x-tar")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// CopyToContainer streams a tar into destPath, which may be a volume
// mount of a container that never started; ctx bounds the transfer.
func (c *Client) CopyToContainer(ctx context.Context, id, destPath string, content io.Reader) error {
	q := url.Values{"path": {destPath}}
	resp, err := c.do(ctx, c.pull, http.MethodPut, "/containers/"+url.PathEscape(id)+"/archive?"+q.Encode(), content, "application/x-tar")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// CopyFromContainer streams srcPath as a tar whose entries start with the
// path's base name; the caller closes it.
func (c *Client) CopyFromContainer(ctx context.Context, id, srcPath string) (io.ReadCloser, error) {
	q := url.Values{"path": {srcPath}}
	resp, err := c.do(ctx, c.pull, http.MethodGet, "/containers/"+url.PathEscape(id)+"/archive?"+q.Encode(), nil, "")
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (c *Client) ImageExists(ctx context.Context, ref string) (bool, error) {
	err := c.doJSON(ctx, http.MethodGet, "/images/"+url.PathEscape(ref)+"/json", nil, nil)
	if errors.Is(err, errNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (c *Client) PullImage(ctx context.Context, ref string) error {
	q := url.Values{"fromImage": {ref}}
	resp, err := c.do(ctx, c.pull, http.MethodPost, "/images/create?"+q.Encode(), nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var msg struct {
			Error       string `json:"error"`
			ErrorDetail struct {
				Message string `json:"message"`
			} `json:"errorDetail"`
		}
		if json.Unmarshal(sc.Bytes(), &msg) == nil {
			if msg.Error != "" {
				return fmt.Errorf("pull %s: %s", ref, msg.Error)
			}
			if msg.ErrorDetail.Message != "" {
				return fmt.Errorf("pull %s: %s", ref, msg.ErrorDetail.Message)
			}
		}
	}
	return sc.Err()
}

func (c *Client) InspectNetwork(ctx context.Context, name string) (NetworkInfo, error) {
	var out NetworkInfo
	err := c.doJSON(ctx, http.MethodGet, "/networks/"+url.PathEscape(name), nil, &out)
	return out, err
}

func (c *Client) CreateVolume(ctx context.Context, name string, labels map[string]string) error {
	body := struct {
		Name   string            `json:"Name"`
		Labels map[string]string `json:"Labels,omitempty"`
	}{Name: name, Labels: labels}
	return c.doJSON(ctx, http.MethodPost, "/volumes/create", body, nil)
}

func (c *Client) RemoveVolume(ctx context.Context, name string, force bool) error {
	path := "/volumes/" + url.PathEscape(name)
	if force {
		path += "?force=1"
	}
	err := c.doJSON(ctx, http.MethodDelete, path, nil, nil)
	if errors.Is(err, errNotFound) {
		return nil
	}
	return err
}

func (c *Client) ListVolumes(ctx context.Context, labels map[string]string) ([]VolumeSummary, error) {
	q := url.Values{}
	if len(labels) > 0 {
		q.Set("filters", labelFilters(labels))
	}
	path := "/volumes"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var resp struct {
		Volumes []VolumeSummary `json:"Volumes"`
	}
	err := c.doJSON(ctx, http.MethodGet, path, nil, &resp)
	return resp.Volumes, err
}

// singleFileTar builds an in-memory tar archive holding one file and its
// parent directory, for PutArchive.
func singleFileTar(name string, data []byte, mode int64) ([]byte, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if dir := path.Dir(name); dir != "." {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: dir + "/", Mode: 0o755}); err != nil {
			return nil, err
		}
	}
	if err := tw.WriteHeader(&tar.Header{
		Name: name,
		Mode: mode,
		Size: int64(len(data)),
	}); err != nil {
		return nil, err
	}
	if _, err := tw.Write(data); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
