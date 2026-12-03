package contract

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/image/draw"
)

type ScreenshotOptions struct {
	MaxSize int    `query:"maxSize" minimum:"0" maximum:"4096" doc:"optional max pixel dimension for downscaling (0 keeps full size)"`
	Format  string `query:"format" enum:"png,jpeg" doc:"png (default) or jpeg"`
	Quality int    `query:"quality" minimum:"0" maximum:"100" doc:"JPEG quality (default 70 when format=jpeg)"`
}

// EncodeScreenshot optionally downscales a PNG screenshot and re-encodes it
// as PNG or JPEG, returning the image bytes, scale factor and Content-Type.
func EncodeScreenshot(rawPNG []byte, opts ScreenshotOptions) ([]byte, float64, string, error) {
	if opts.MaxSize <= 0 && (opts.Format == "" || opts.Format == "png") {
		return rawPNG, 1, "image/png", nil
	}
	img, err := png.Decode(bytes.NewReader(rawPNG))
	if err != nil {
		return nil, 0, "", err
	}
	scale := 1.0
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if opts.MaxSize > 0 && (w > opts.MaxSize || h > opts.MaxSize) {
		long := max(w, h)
		scale = float64(opts.MaxSize) / float64(long)
		nw := max(1, int(float64(w)*scale+0.5))
		nh := max(1, int(float64(h)*scale+0.5))
		dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
		draw.BiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
		img = dst
	}
	var out bytes.Buffer
	if opts.Format == "jpeg" {
		q := opts.Quality
		if q <= 0 {
			q = 70
		}
		if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: q}); err != nil {
			return nil, 0, "", err
		}
		return out.Bytes(), scale, "image/jpeg", nil
	}
	if err := png.Encode(&out, img); err != nil {
		return nil, 0, "", err
	}
	return out.Bytes(), scale, "image/png", nil
}

type LogcatQuery struct {
	Level       string `query:"level" enum:"V,D,I,W,E,F" doc:"minimum priority level (default W)"`
	Grep        string `query:"grep" maxLength:"200" doc:"case-insensitive substring or tag match"`
	Cursor      string `query:"cursor" maxLength:"128" doc:"opaque cursor from previous LogcatResult to return only newer lines"`
	PackageOnly bool   `query:"packageOnly" doc:"restrict lines to the session package's PIDs"`
	Crashes     bool   `query:"crashes" doc:"read crash buffer / fatal traces"`
	Limit       int    `query:"limit" minimum:"1" maximum:"500" doc:"maximum returned lines (default 50)"`
}

type LogcatResult struct {
	Lines     []string `json:"lines"`
	Cursor    string   `json:"cursor,omitempty"`
	Collapsed int      `json:"collapsed,omitempty" doc:"adjacent duplicate lines collapsed"`
}

type AppOpen struct {
	URL string `json:"url" minLength:"1" maxLength:"4096" doc:"deep link or https URL to open inside the session package"`
}

type ActTarget struct {
	Ref        string `json:"ref,omitempty" doc:"element ref from UIHierarchy, e.g. e12"`
	Text       string `json:"text,omitempty" doc:"match element by visible text (case-insensitive substring if no exact match)"`
	ID         string `json:"id,omitempty" doc:"match element by resource-id (full or short suffix)"`
	Desc       string `json:"desc,omitempty" doc:"match element by content-desc"`
	Generation int64  `json:"generation,omitempty" doc:"optional UIHierarchy generation matching ref"`
	X          *int   `json:"x,omitempty"`
	Y          *int   `json:"y,omitempty"`
}

type ActSwipe struct {
	Direction  string `json:"direction,omitempty" enum:"up,down,left,right"`
	X1         *int   `json:"x1,omitempty"`
	Y1         *int   `json:"y1,omitempty"`
	X2         *int   `json:"x2,omitempty"`
	Y2         *int   `json:"y2,omitempty"`
	DurationMS int    `json:"durationMs,omitempty"`
}

type ActScroll struct {
	In        string `json:"in,omitempty" doc:"optional scrollable container ref"`
	Until     string `json:"until,omitempty" doc:"stop scrolling once text/desc appears"`
	Direction string `json:"direction,omitempty" enum:"up,down,left,right"`
	MaxSwipes int    `json:"maxSwipes,omitempty" minimum:"1" maximum:"20"`
}

type ActType struct {
	Ref    string `json:"ref,omitempty" doc:"optional element ref to tap before typing"`
	Text   string `json:"text" maxLength:"4096"`
	Submit bool   `json:"submit,omitempty" doc:"press ENTER after typing"`
}

type ActWait struct {
	Text      string `json:"text,omitempty"`
	ID        string `json:"id,omitempty"`
	Gone      string `json:"gone,omitempty" doc:"text or resource-id that must disappear"`
	Activity  string `json:"activity,omitempty"`
	TimeoutMS int    `json:"timeoutMs,omitempty" minimum:"100" maximum:"120000"`
}

type DeviceActStep struct {
	Tap       *ActTarget `json:"tap,omitempty"`
	LongPress *ActTarget `json:"long,omitempty"`
	Swipe     *ActSwipe  `json:"swipe,omitempty"`
	Scroll    *ActScroll `json:"scroll,omitempty"`
	Type      *ActType   `json:"type,omitempty"`
	Key       string     `json:"key,omitempty"`
	Wait      *ActWait   `json:"wait,omitempty"`
	App       AppAction  `json:"app,omitempty"`
	Open      string     `json:"open,omitempty"`
	SleepMS   int        `json:"sleepMs,omitempty" minimum:"0" maximum:"30000"`
}

type DeviceActRequest struct {
	Steps     []DeviceActStep `json:"steps" minItems:"1" maxItems:"25"`
	Observe   string          `json:"observe,omitempty" enum:"diff,tree,shot,diff+shot,tree+shot,none" doc:"what to capture after steps finish (default diff)"`
	TimeoutMS int             `json:"timeoutMs,omitempty" minimum:"100" maximum:"180000"`
}

type DeviceActResult struct {
	OK         bool         `json:"ok"`
	Completed  int          `json:"completed"`
	FailedStep int          `json:"failedStep,omitempty"`
	Error      string       `json:"error,omitempty"`
	Before     *UIHierarchy `json:"before,omitempty"`
	After      *UIHierarchy `json:"after,omitempty"`
	Screenshot []byte       `json:"screenshot,omitempty" doc:"base64 JPEG when observe=shot"`
	Scale      float64      `json:"scale,omitempty"`
}

type DevToolsSummaryQuery struct {
	Kind        string `query:"kind" enum:"console,network,all" doc:"console, network, or all"`
	Target      string `query:"target" doc:"filter by DevTools target ID"`
	Grep        string `query:"grep" maxLength:"200"`
	Pattern     string `query:"pattern" maxLength:"200"`
	URLPattern  string `query:"urlPattern" maxLength:"200"`
	RequestID   string `query:"requestId" maxLength:"128"`
	OnlyErrors  bool   `query:"onlyErrors"`
	FailedOnly  bool   `query:"failedOnly"`
	IncludeBody bool   `query:"includeBody"`
	Limit       int    `query:"limit" minimum:"1" maximum:"200"`
}

type DevToolsSummary struct {
	Console  []DevToolsEntry `json:"console"`
	Requests []DevToolsEntry `json:"requests"`
}

type AXNode struct {
	NodeID           string            `json:"nodeId"`
	BackendDOMNodeID int64             `json:"backendDomNodeId,omitempty"`
	ParentID         string            `json:"parentId,omitempty"`
	Role             string            `json:"role,omitempty"`
	Name             string            `json:"name,omitempty"`
	Value            string            `json:"value,omitempty"`
	Tag              string            `json:"tag,omitempty"`
	Attrs            map[string]string `json:"attrs,omitempty"`
	Selector         string            `json:"selector,omitempty"`
	Disabled         bool              `json:"disabled,omitempty"`
	Focused          bool              `json:"focused,omitempty"`
	Checked          string            `json:"checked,omitempty"`
	Expanded         bool              `json:"expanded,omitempty"`
	Depth            int               `json:"depth,omitempty"`
}

type CDPRequest struct {
	Socket    string    `json:"socket,omitempty"`
	TargetID  string    `json:"targetId,omitempty" doc:"empty picks the first page target"`
	Op        string    `json:"op" enum:"snapshot,find,text,selectors,shot,click,tap,fill,select,scroll,key,type,navigate,wait,eval,clear"`
	NodeID    int64     `json:"nodeId,omitempty" doc:"CDP backendDOMNodeId from snapshot"`
	Selector  string    `json:"selector,omitempty" doc:"CSS selector fallback for element operations"`
	Text      string    `json:"text,omitempty" doc:"text/name filter for find, selectors, click, tap"`
	Role      string    `json:"role,omitempty" doc:"role filter for find or selectors"`
	Query     string    `json:"query,omitempty" doc:"search query for find"`
	Attrs     []string  `json:"attrs,omitempty" doc:"DOM attribute names to include in snapshot/find"`
	JS        string    `json:"js,omitempty" maxLength:"16384" doc:"JavaScript predicate to wait for until truthy"`
	Gone      string    `json:"gone,omitempty" maxLength:"4096" doc:"CSS selector or text that must disappear"`
	Value     string    `json:"value,omitempty" maxLength:"16384"`
	Label     string    `json:"label,omitempty" maxLength:"1024"`
	Index     *int      `json:"index,omitempty"`
	Checked   *bool     `json:"checked,omitempty"`
	Key       string    `json:"key,omitempty" maxLength:"64"`
	Direction string    `json:"direction,omitempty" enum:"up,down,left,right"`
	X         *float64  `json:"x,omitempty"`
	Y         *float64  `json:"y,omitempty"`
	DeltaX    float64   `json:"deltaX,omitempty"`
	DeltaY    float64   `json:"deltaY,omitempty"`
	Rect      []float64 `json:"rect,omitempty"`
	Padding   float64   `json:"padding,omitempty"`
	Quality   int       `json:"quality,omitempty"`
	Submit    bool      `json:"submit,omitempty"`
	Selectors bool      `json:"selectors,omitempty"`
	URL       string    `json:"url,omitempty" maxLength:"4096"`
	Expr      string    `json:"expr,omitempty" maxLength:"16384"`
	Cookies   bool      `json:"cookies,omitempty"`
	Storage   bool      `json:"storage,omitempty"`
	MaxNodes  int       `json:"maxNodes,omitempty"`
	TimeoutMS int       `json:"timeoutMs,omitempty" minimum:"100" maximum:"180000"`
}

type CDPResponse struct {
	Target     DevToolsTarget `json:"target"`
	URL        string         `json:"url,omitempty"`
	Title      string         `json:"title,omitempty"`
	AXNodes    []AXNode       `json:"axNodes,omitempty"`
	Result     string         `json:"result,omitempty"`
	Exception  string         `json:"exception,omitempty"`
	Screenshot []byte         `json:"screenshot,omitempty"`
	Scale      float64        `json:"scale,omitempty"`
}

type ADBRunRequest struct {
	Cmd       string `json:"cmd" minLength:"1" maxLength:"8192" doc:"shell command to run on the device via adb shell"`
	TimeoutMS int    `json:"timeoutMs,omitempty" minimum:"100" maximum:"60000" doc:"command timeout in milliseconds (default 15000)"`
}

type ADBRunResult struct {
	Output    string `json:"output"`
	ExitCode  int    `json:"exitCode,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

var blockedADBTokens = map[string]bool{
	"reboot": true, "shutdown": true, "poweroff": true, "halt": true,
	"unroot": true, "remount": true, "tcpip": true, "usb": true,
	"sideload": true, "disable-verity": true, "enable-verity": true,
}

// SanitizeADBShellCmd trims cmd (stripping a redundant "adb shell " prefix)
// and rejects empty or session-disrupting commands.
func SanitizeADBShellCmd(raw string) (string, error) {
	cmd := strings.TrimSpace(raw)
	if rest, ok := strings.CutPrefix(cmd, "adb shell "); ok {
		cmd = strings.TrimSpace(rest)
	}
	if cmd == "" {
		return "", fmt.Errorf("%w: adb cmd is required", ErrInvalid)
	}
	for stmt := range strings.FieldsFuncSeq(cmd, func(r rune) bool { return r == ';' || r == '&' || r == '|' || r == '\n' }) {
		fields := strings.Fields(stmt)
		if len(fields) == 0 {
			continue
		}
		first := strings.TrimPrefix(fields[0], "/system/bin/")
		if blockedADBTokens[first] {
			return "", fmt.Errorf("%w: adb command %q is not allowed", ErrInvalid, first)
		}
	}
	return cmd, nil
}

func (a *AgentClient) Targets(ctx context.Context) ([]DevToolsTarget, error) {
	var out DevToolsTargets
	err := a.c.do(ctx, http.MethodGet, "/v1/devtools/targets", nil, &out)
	return out.Items, err
}

func (a *AgentClient) Clipboard(ctx context.Context) (string, error) {
	var c Clipboard
	err := a.c.do(ctx, http.MethodGet, "/v1/clipboard", nil, &c)
	return c.Text, err
}

func (a *AgentClient) SetClipboard(ctx context.Context, text string) error {
	return a.c.do(ctx, http.MethodPost, "/v1/clipboard", Clipboard{Text: text}, nil)
}

func (a *AgentClient) SetLocation(ctx context.Context, location string) (Network, error) {
	var n Network
	err := a.c.do(ctx, http.MethodPut, "/v1/network/location", SetLocation{Location: location}, &n)
	return n, err
}

func (a *AgentClient) App(ctx context.Context, action AppAction) error {
	return a.c.withTimeout(installTimeout).do(ctx, http.MethodPost, "/v1/app/"+string(action), nil, nil)
}

func (a *AgentClient) OpenURL(ctx context.Context, link string) error {
	return a.c.do(ctx, http.MethodPost, "/v1/app/open", AppOpen{URL: link}, nil)
}

func (a *AgentClient) Device(ctx context.Context) (DeviceState, error) {
	var d DeviceState
	err := a.c.do(ctx, http.MethodGet, "/v1/device", nil, &d)
	return d, err
}

func (a *AgentClient) DeviceAction(ctx context.Context, action DeviceAction) error {
	return a.c.do(ctx, http.MethodPost, "/v1/device/actions/"+string(action), nil, nil)
}

func (a *AgentClient) DeviceInput(ctx context.Context, in DeviceInput) error {
	return a.c.do(ctx, http.MethodPost, "/v1/device/input", in, nil)
}

func (a *AgentClient) DeviceAct(ctx context.Context, in DeviceActRequest) (DeviceActResult, error) {
	var res DeviceActResult
	err := a.c.withTimeout(webDriverStartTimeout).do(ctx, http.MethodPost, "/v1/device/act", in, &res)
	return res, err
}

func (a *AgentClient) ADBRun(ctx context.Context, in ADBRunRequest) (ADBRunResult, error) {
	var res ADBRunResult
	err := a.c.withTimeout(webDriverStartTimeout).do(ctx, http.MethodPost, "/v1/adb/run", in, &res)
	return res, err
}

func (a *AgentClient) UIHierarchy(ctx context.Context) (UIHierarchy, error) {
	var h UIHierarchy
	err := a.c.do(ctx, http.MethodGet, "/v1/device/ui", nil, &h)
	return h, err
}

func (a *AgentClient) ScreenshotScaled(ctx context.Context, opts ScreenshotOptions) ([]byte, float64, string, error) {
	q := url.Values{}
	if opts.MaxSize > 0 {
		q.Set("maxSize", strconv.Itoa(opts.MaxSize))
	}
	if opts.Format != "" {
		q.Set("format", opts.Format)
	}
	if opts.Quality > 0 {
		q.Set("quality", strconv.Itoa(opts.Quality))
	}
	p := "/v1/device/screenshot"
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	resp, err := a.c.raw(ctx, http.MethodGet, p, nil)
	if err != nil {
		return nil, 0, "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, 0, "", err
	}
	scale, _ := strconv.ParseFloat(resp.Header.Get("X-Holtdroid-Scale"), 64)
	if scale <= 0 {
		scale = 1
	}
	return data, scale, resp.Header.Get("Content-Type"), nil
}

func (a *AgentClient) Logcat(ctx context.Context, q LogcatQuery) (LogcatResult, error) {
	v := url.Values{}
	if q.Level != "" {
		v.Set("level", q.Level)
	}
	if q.Grep != "" {
		v.Set("grep", q.Grep)
	}
	if q.Cursor != "" {
		v.Set("cursor", q.Cursor)
	}
	if q.PackageOnly {
		v.Set("packageOnly", "true")
	}
	if q.Crashes {
		v.Set("crashes", "true")
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	p := "/v1/logcat"
	if len(v) > 0 {
		p += "?" + v.Encode()
	}
	var out LogcatResult
	err := a.c.do(ctx, http.MethodGet, p, nil, &out)
	return out, err
}

func (a *AgentClient) DevToolsSummary(ctx context.Context, q DevToolsSummaryQuery) (DevToolsSummary, error) {
	v := url.Values{}
	if q.Kind != "" {
		v.Set("kind", q.Kind)
	}
	if q.Target != "" {
		v.Set("target", q.Target)
	}
	if q.Grep != "" {
		v.Set("grep", q.Grep)
	}
	if q.Pattern != "" {
		v.Set("pattern", q.Pattern)
	}
	if q.URLPattern != "" {
		v.Set("urlPattern", q.URLPattern)
	}
	if q.RequestID != "" {
		v.Set("requestId", q.RequestID)
	}
	if q.OnlyErrors {
		v.Set("onlyErrors", "true")
	}
	if q.FailedOnly {
		v.Set("failedOnly", "true")
	}
	if q.IncludeBody {
		v.Set("includeBody", "true")
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	p := "/v1/devtools/summary"
	if len(v) > 0 {
		p += "?" + v.Encode()
	}
	var out DevToolsSummary
	err := a.c.do(ctx, http.MethodGet, p, nil, &out)
	return out, err
}

func (a *AgentClient) DevToolsCDP(ctx context.Context, in CDPRequest) (CDPResponse, error) {
	var out CDPResponse
	c := a.c
	if in.TimeoutMS > 0 {
		timeout := time.Duration(in.TimeoutMS)*time.Millisecond + 10*time.Second
		if timeout > 30*time.Second {
			c = c.withTimeout(timeout)
		}
	}
	err := c.do(ctx, http.MethodPost, "/v1/devtools/cdp", in, &out)
	return out, err
}

func (a *AgentClient) MITM(ctx context.Context) (MITMState, error) {
	var s MITMState
	err := a.c.do(ctx, http.MethodGet, "/v1/mitm", nil, &s)
	return s, err
}

func (a *AgentClient) SetMITM(ctx context.Context, in SetMITM) (MITMState, error) {
	var s MITMState
	err := a.c.do(ctx, http.MethodPut, "/v1/mitm", in, &s)
	return s, err
}

func (a *AgentClient) MITMFlows(ctx context.Context, q MITMQuery) (MITMFlows, error) {
	var f MITMFlows
	p := "/v1/mitm/flows"
	if v := q.values(); len(v) > 0 {
		p += "?" + v.Encode()
	}
	c := a.c
	if q.Wait > 0 {
		c = c.withTimeout(time.Duration(min(q.Wait, MaxMITMWait))*time.Millisecond + 30*time.Second)
	}
	err := c.do(ctx, http.MethodGet, p, nil, &f)
	return f, err
}

func (a *AgentClient) MITMFlow(ctx context.Context, id string) (DevToolsRequest, error) {
	var f DevToolsRequest
	err := a.c.do(ctx, http.MethodGet, "/v1/mitm/flows/"+url.PathEscape(id), nil, &f)
	return f, err
}

func (a *AgentClient) MITMRules(ctx context.Context) (MITMRules, error) {
	var r MITMRules
	err := a.c.do(ctx, http.MethodGet, "/v1/mitm/rules", nil, &r)
	return r, err
}

func (a *AgentClient) SetMITMRules(ctx context.Context, in MITMRules) (MITMRules, error) {
	var r MITMRules
	err := a.c.do(ctx, http.MethodPut, "/v1/mitm/rules", in, &r)
	return r, err
}

func (a *AgentClient) DNS(ctx context.Context) (DNSState, error) {
	var d DNSState
	err := a.c.do(ctx, http.MethodGet, "/v1/dns", nil, &d)
	return d, err
}

func (a *AgentClient) FlushDNS(ctx context.Context) error {
	return a.c.do(ctx, http.MethodPost, "/v1/dns/flush", nil, nil)
}

func (a *AgentClient) DNSLog(ctx context.Context, after int64) (DNSLog, error) {
	p := "/v1/dns/log"
	if after > 0 {
		p += fmt.Sprintf("?after=%d", after)
	}
	var l DNSLog
	err := a.c.do(ctx, http.MethodGet, p, nil, &l)
	return l, err
}

func (a *AgentClient) Scripts(ctx context.Context) (ScriptsState, error) {
	var s ScriptsState
	err := a.c.do(ctx, http.MethodGet, "/v1/scripts", nil, &s)
	return s, err
}

func (a *AgentClient) RunScript(ctx context.Context, in RunScript) (ScriptRun, error) {
	var r ScriptRun
	err := a.c.do(ctx, http.MethodPost, "/v1/scripts/run", in, &r)
	return r, err
}

func (a *AgentClient) SetScripts(ctx context.Context, scripts []UserScript) (ScriptsState, error) {
	var s ScriptsState
	err := a.c.do(ctx, http.MethodPut, "/v1/scripts", map[string]any{"scripts": scripts}, &s)
	return s, err
}

func (a *AgentClient) Automation(ctx context.Context) (AutomationState, error) {
	var s AutomationState
	err := a.c.do(ctx, http.MethodGet, "/v1/scripts/automation", nil, &s)
	return s, err
}

func (a *AgentClient) SetAutomation(ctx context.Context, scripts []AutomationScript, paused *bool) (AutomationState, error) {
	var s AutomationState
	err := a.c.do(ctx, http.MethodPut, "/v1/scripts/automation", map[string]any{"scripts": scripts, "paused": paused}, &s)
	return s, err
}

func (a *AgentClient) RunAutomation(ctx context.Context, in RunAutomation) (ScriptRun, error) {
	var r ScriptRun
	err := a.c.withTimeout(webDriverStartTimeout).do(ctx, http.MethodPost, "/v1/scripts/automation/run", in, &r)
	return r, err
}

func (a *AgentClient) ScriptLogs(ctx context.Context, limit int) ([]ScriptLog, error) {
	p := "/v1/scripts/logs"
	if limit > 0 {
		p += fmt.Sprintf("?limit=%d", limit)
	}
	var out ScriptLogs
	err := a.c.do(ctx, http.MethodGet, p, nil, &out)
	return out.Lines, err
}
