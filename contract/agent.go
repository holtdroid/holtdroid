package contract

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/sse"
)

// Agent is the JSON part of the device agent API. Display assets and the
// DevTools WebSocket/frontend proxy are plain HTTP routes next to it.
type Agent interface {
	Status(ctx context.Context) StatusEvent
	WatchStatus(ctx context.Context, send func(StatusEvent) error) error
	Targets(ctx context.Context) ([]DevToolsTarget, error)
	WatchDevTools(ctx context.Context, send func(DevToolsEntry) error) error
	Clipboard(ctx context.Context) (string, error)
	SetClipboard(ctx context.Context, text string) error
	WatchClipboard(ctx context.Context, send func(Clipboard) error) error
	WatchVibrations(ctx context.Context, send func(Vibration) error) error
	WatchScreen(ctx context.Context, send func(Screen) error) error
	Network(ctx context.Context) (Network, error)
	SetLocation(ctx context.Context, location string) (Network, error)
	App(ctx context.Context, action AppAction) error
	Install(ctx context.Context, req Install) error
	ExportAppData(ctx context.Context, req AppDataExport) (AppDataInfo, io.ReadCloser, error)
	Device(ctx context.Context) (DeviceState, error)
	UpdateDevice(ctx context.Context, settings DeviceSettings) (DeviceState, error)
	DeviceAction(ctx context.Context, action DeviceAction) error
	DeviceInput(ctx context.Context, in DeviceInput) error
	DeviceAct(ctx context.Context, in DeviceActRequest) (DeviceActResult, error)
	ADBRun(ctx context.Context, in ADBRunRequest) (ADBRunResult, error)
	Screenshot(ctx context.Context) ([]byte, error)
	ScreenshotScaled(ctx context.Context, opts ScreenshotOptions) ([]byte, float64, string, error)
	UIHierarchy(ctx context.Context) (UIHierarchy, error)
	SystemBars(ctx context.Context) (SystemBars, error)
	Logcat(ctx context.Context, q LogcatQuery) (LogcatResult, error)
	OpenURL(ctx context.Context, link string) error
	DevToolsSummary(ctx context.Context, q DevToolsSummaryQuery) (DevToolsSummary, error)
	DevToolsCDP(ctx context.Context, in CDPRequest) (CDPResponse, error)
	Tunnels(ctx context.Context) (Tunnels, error)
	WatchTunnels(ctx context.Context, probe bool, send func(Tunnels) error) error
	WatchMetrics(ctx context.Context, send func(Metrics) error) error
	Recording(ctx context.Context) RecordingState
	StartRecording(ctx context.Context, target RecordingTarget) (RecordingState, error)
	StopRecording(ctx context.Context) (RecordingState, error)
	DNS(ctx context.Context) DNSState
	SetDNS(ctx context.Context, settings DNSSettings) (DNSState, error)
	FlushDNS(ctx context.Context) error
	WatchDNS(ctx context.Context, send func(DNSEvent) error) error
	DNSLog(ctx context.Context, after int64) (DNSLog, error)
	Connections(ctx context.Context) ConnectionsState
	WatchConnections(ctx context.Context, send func(Connection) error) error
	ConnectionsLog(ctx context.Context, since time.Time) (ConnectionsLog, error)
	Microphone(ctx context.Context) Microphone
	SetMicrophone(ctx context.Context, in SetMicrophone) (Microphone, error)
	Camera(ctx context.Context) Camera
	SetCamera(ctx context.Context, in SetCamera) (Camera, error)
	UploadCamera(ctx context.Context, in CameraUpload, file io.Reader) (Camera, error)
	StartWebDriver(ctx context.Context, in WebDriverStart) (WebDriverSession, error)
	StopWebDriver(ctx context.Context) error
	ResetWebDriverApp(ctx context.Context, action AppAction) (WebDriverSession, error)
	MITMAgent
	ScriptsAgent
}

type AppAction string

// AppRestart starts the app, killing it first if it is running.
const (
	AppRestart   AppAction = "restart"
	AppReinstall AppAction = "reinstall"
	// AppClearData clears the app's data (pm clear) and starts it again.
	AppClearData AppAction = "clear-data"
	// AppClearCache empties the app's cache/ and code_cache/ (root) and
	// starts it again.
	AppClearCache AppAction = "clear-cache"
	// AppClearWebView empties the app's WebView storage (app_webview/) and
	// cache while keeping the app's own data (shared_prefs, databases), then
	// starts it again (root).
	AppClearWebView AppAction = "clear-webview"
)

// DisplayUnsupportedCodec is the WebSocket close code of /display/scrcpy
// when the device can't encode the requested codec.
const DisplayUnsupportedCodec = 4001

type clipboardInput struct {
	Body Clipboard
}

type locationInput struct {
	Body SetLocation
}

type appInput struct {
	Action AppAction `path:"action" enum:"restart,reinstall,clear-data,clear-cache,clear-webview"`
}

type installInput struct {
	Body Install
}

type exportAppDataInput struct {
	Body AppDataExport
}

const (
	HeaderAppDataSize  = "X-App-Data-Size"
	HeaderAppDataCache = "X-App-Data-Cache"
)

type recordingInput struct {
	Body RecordingTarget
}

type dnsSettingsInput struct {
	Body DNSSettings
}

type dnsLogInput struct {
	After int64 `query:"after" minimum:"0" doc:"the last query id already seen; 0 for every query kept"`
}

type connectionsLogInput struct {
	Since time.Time `query:"since" doc:"leave out connections that closed before it; every one kept when empty"`
}

type deviceSettingsInput struct {
	Body DeviceSettings
}

type deviceActionInput struct {
	Action DeviceAction `path:"action" enum:"volume-up,volume-down,mute,screen-off,lock,unlock,back,home,recents,notifications,quick-settings,rotate-left,rotate-right"`
}

type deviceInputBody struct {
	Body DeviceInput
}

type screenshotOutput struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	Scale        string `header:"X-Holtdroid-Scale"`
	Body         []byte
}

type appOpenInput struct {
	Body AppOpen
}

type deviceActInput struct {
	Body DeviceActRequest
}

type cdpInput struct {
	Body CDPRequest
}

type adbRunInput struct {
	Body ADBRunRequest
}

func RegisterAgent(api huma.API, a Agent) {
	tags := []string{"agent"}
	registerMicrophone(api, a, tags)
	registerCamera(api, a, tags)
	registerWebDriver(api, a, tags)
	registerMITM(api, a, tags)
	registerScripts(api, a, tags)

	huma.Register(api, huma.Operation{OperationID: "agentHealth", Method: http.MethodGet, Path: "/v1/health", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*body[Health], error) {
			if a.Status(ctx).State != StateReady {
				return nil, huma.Error503ServiceUnavailable("device is not ready")
			}
			return &body[Health]{Health{OK: true}}, nil
		})

	huma.Register(api, huma.Operation{OperationID: "getStatus", Method: http.MethodGet, Path: "/v1/state", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*body[StatusEvent], error) {
			ev := a.Status(ctx)
			ev.ContractVersion = Version
			return &body[StatusEvent]{ev}, nil
		})

	sse.Register(api, huma.Operation{OperationID: "watchStatus", Method: http.MethodGet, Path: "/v1/status", Tags: tags},
		map[string]any{"state": StatusEvent{}},
		func(ctx context.Context, _ *struct{}, send sse.Sender) {
			_ = a.WatchStatus(ctx, func(ev StatusEvent) error {
				ev.ContractVersion = Version
				return send.Data(ev)
			})
		})

	huma.Register(api, huma.Operation{OperationID: "listTargets", Method: http.MethodGet, Path: "/v1/devtools/targets", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*body[DevToolsTargets], error) {
			items, err := a.Targets(ctx)
			if err != nil {
				return nil, toHuma(err)
			}
			if items == nil {
				items = []DevToolsTarget{}
			}
			return &body[DevToolsTargets]{DevToolsTargets{Items: items}}, nil
		})

	huma.Register(api, huma.Operation{OperationID: "getClipboard", Method: http.MethodGet, Path: "/v1/clipboard", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*body[Clipboard], error) {
			text, err := a.Clipboard(ctx)
			if err != nil {
				return nil, toHuma(err)
			}
			return &body[Clipboard]{Clipboard{Text: text}}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "setClipboard", Method: http.MethodPost, Path: "/v1/clipboard", Tags: tags, DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *clipboardInput) (*struct{}, error) {
		return nil, toHuma(a.SetClipboard(ctx, in.Body.Text))
	})

	sse.Register(api, huma.Operation{
		OperationID: "watchDevTools", Method: http.MethodGet, Path: "/v1/devtools/live", Tags: tags,
		Description: "The WebViews' traffic live: the kept lines, then every target and the sockets open now, then each change, frame and finished request (without bodies), with the agent's clock and, while recording, the recording time.",
	}, map[string]any{"line": DevToolsEntry{}},
		func(ctx context.Context, _ *struct{}, send sse.Sender) {
			_ = a.WatchDevTools(ctx, func(e DevToolsEntry) error { return send.Data(e) })
		})

	sse.Register(api, huma.Operation{OperationID: "watchClipboard", Method: http.MethodGet, Path: "/v1/clipboard/events", Tags: tags},
		map[string]any{"clip": Clipboard{}},
		func(ctx context.Context, _ *struct{}, send sse.Sender) {
			_ = a.WatchClipboard(ctx, func(c Clipboard) error { return send.Data(c) })
		})

	sse.Register(api, huma.Operation{
		OperationID: "watchVibrations", Method: http.MethodGet, Path: "/v1/vibrations", Tags: tags,
		Description: "Vibrations that start after the stream opens, without touch feedback; the device is only polled while someone listens.",
	}, map[string]any{"vibration": Vibration{}},
		func(ctx context.Context, _ *struct{}, send sse.Sender) {
			_ = a.WatchVibrations(ctx, func(v Vibration) error { return send.Data(v) })
		})

	sse.Register(api, huma.Operation{
		OperationID: "watchScreen", Method: http.MethodGet, Path: "/v1/screen", Tags: tags,
		Description: "Whether the display is on and locked; the first event is the current state, then one per change. The device is only polled while someone listens.",
	}, map[string]any{"screen": Screen{}},
		func(ctx context.Context, _ *struct{}, send sse.Sender) {
			_ = a.WatchScreen(ctx, func(s Screen) error { return send.Data(s) })
		})

	huma.Register(api, huma.Operation{
		OperationID: "getTunnels", Method: http.MethodGet, Path: "/v1/tunnels/current", Tags: tags,
		Description: "SSH tunnels into the device right now.",
	}, func(ctx context.Context, _ *struct{}) (*body[Tunnels], error) {
		t, err := a.Tunnels(ctx)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[Tunnels]{t}, nil
	})

	sse.Register(api, huma.Operation{
		OperationID: "watchTunnels", Method: http.MethodGet, Path: "/v1/tunnels", Tags: tags,
		Description: "SSH tunnels into the device; the first event is the current set.",
	}, map[string]any{"tunnels": Tunnels{}},
		func(ctx context.Context, in *watchTunnelsInput, send sse.Sender) {
			_ = a.WatchTunnels(ctx, in.Probe, func(t Tunnels) error { return send.Data(t) })
		})

	sse.Register(api, huma.Operation{
		OperationID: "watchMetrics", Method: http.MethodGet, Path: "/v1/metrics", Tags: tags,
		Description: "Load samples every few seconds; the device is only measured while someone listens.",
	}, map[string]any{"metrics": Metrics{}},
		func(ctx context.Context, _ *struct{}, send sse.Sender) {
			_ = a.WatchMetrics(ctx, func(m Metrics) error { return send.Data(m) })
		})

	huma.Register(api, huma.Operation{OperationID: "getNetwork", Method: http.MethodGet, Path: "/v1/network", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*body[Network], error) {
			n, err := a.Network(ctx)
			if err != nil {
				return nil, toHuma(err)
			}
			return &body[Network]{n}, nil
		})

	huma.Register(api, huma.Operation{OperationID: "setLocation", Method: http.MethodPut, Path: "/v1/network/location", Tags: tags},
		func(ctx context.Context, in *locationInput) (*body[Network], error) {
			n, err := a.SetLocation(ctx, in.Body.Location)
			if err != nil {
				return nil, toHuma(err)
			}
			return &body[Network]{n}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "appAction", Method: http.MethodPost, Path: "/v1/app/{action}", Tags: tags, DefaultStatus: http.StatusAccepted,
		Description: "restart starts the app again (or a closed one); reinstall uninstalls it, clearing its data, and installs the build again; " +
			"clear-data clears its data with pm clear, clear-cache empties its cache/ and code_cache/ (400 without root), and clear-webview clears app_webview/ and cache/ while keeping app login/data (400 without root), then each starts it again. " +
			"The app runs instrumented again as at launch.",
	}, func(ctx context.Context, in *appInput) (*struct{}, error) {
		return nil, toHuma(a.App(ctx, in.Action))
	})

	huma.Register(api, huma.Operation{
		OperationID: "installApp", Method: http.MethodPost, Path: "/v1/install", Tags: tags, DefaultStatus: http.StatusNoContent,
		Description: "Downloads and installs another build of the app, then starts it. Returns once it runs.",
	}, func(ctx context.Context, in *installInput) (*struct{}, error) {
		return nil, toHuma(a.Install(ctx, in.Body))
	})

	huma.Register(api, huma.Operation{
		OperationID: "exportAppData", Method: http.MethodPost, Path: "/v1/app-data/export", Tags: tags,
		Description: "Stops the app and streams its private data (/data/data and /data/user_de) as a zstd-compressed tar.",
		Responses: map[string]*huma.Response{"200": {
			Description: "the archive",
			Headers: map[string]*huma.Param{
				HeaderAppDataSize:  {Description: "bytes on the device, uncompressed", Schema: &huma.Schema{Type: "integer"}},
				HeaderAppDataCache: {Description: "the archive includes the cache", Schema: &huma.Schema{Type: "boolean"}},
			},
			Content: map[string]*huma.MediaType{"application/zstd": {Schema: &huma.Schema{Type: "string", Format: "binary"}}},
		}},
	}, func(ctx context.Context, in *exportAppDataInput) (*huma.StreamResponse, error) {
		info, rc, err := a.ExportAppData(ctx, in.Body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			defer rc.Close()
			hc.SetHeader("Content-Type", "application/zstd")
			hc.SetHeader(HeaderAppDataSize, strconv.FormatInt(info.Size, 10))
			hc.SetHeader(HeaderAppDataCache, strconv.FormatBool(info.Cache))
			_, _ = io.Copy(hc.BodyWriter(), rc)
		}}, nil
	})

	huma.Register(api, huma.Operation{OperationID: "getRecording", Method: http.MethodGet, Path: "/v1/recording", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*body[RecordingState], error) {
			return &body[RecordingState]{a.Recording(ctx)}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "startRecording", Method: http.MethodPost, Path: "/v1/recording", Tags: tags,
		Description: "Starts recording the screen, the device's state and logcat to the target; 423 while another recording runs.",
	}, func(ctx context.Context, in *recordingInput) (*body[RecordingState], error) {
		r, err := a.StartRecording(ctx, in.Body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[RecordingState]{r}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "stopRecording", Method: http.MethodDelete, Path: "/v1/recording", Tags: tags,
		Description: "Stops the recording and returns once its last files are uploaded.",
	}, func(ctx context.Context, _ *struct{}) (*body[RecordingState], error) {
		r, err := a.StopRecording(ctx)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[RecordingState]{r}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getDNS", Method: http.MethodGet, Path: "/v1/dns", Tags: tags,
		Description: "Whether the device's DNS goes through the agent, and its rewrites and TTL limit.",
	}, func(ctx context.Context, _ *struct{}) (*body[DNSState], error) {
		return &body[DNSState]{a.DNS(ctx)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setDNS", Method: http.MethodPut, Path: "/v1/dns", Tags: tags,
		Description: "Replaces the rewrites and the TTL limit. A change of the rewrites clears the device's DNS cache.",
	}, func(ctx context.Context, in *dnsSettingsInput) (*body[DNSState], error) {
		s, err := a.SetDNS(ctx, in.Body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[DNSState]{s}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "flushDNS", Method: http.MethodPost, Path: "/v1/dns/flush", Tags: tags, DefaultStatus: http.StatusNoContent,
		Description: "Clears Android's DNS cache. Apps' own caches (a WebView keeps names for up to a minute) stay.",
	}, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		return nil, toHuma(a.FlushDNS(ctx))
	})

	sse.Register(api, huma.Operation{
		OperationID: "watchDNS", Method: http.MethodGet, Path: "/v1/dns/events", Tags: tags,
		Description: "The DNS log: first the settings and the queries kept (the last 2000), then each query, settings change and cache clear.",
	}, map[string]any{"dns": DNSEvent{}},
		func(ctx context.Context, _ *struct{}, send sse.Sender) {
			_ = a.WatchDNS(ctx, func(e DNSEvent) error { return send.Data(e) })
		})

	huma.Register(api, huma.Operation{
		OperationID: "getDNSLog", Method: http.MethodGet, Path: "/v1/dns/log", Tags: tags,
		Description: "The queries kept (the last 2000) newer than after, as JSON for clients that poll; 400 without a VPN sidecar.",
	}, func(ctx context.Context, in *dnsLogInput) (*body[DNSLog], error) {
		l, err := a.DNSLog(ctx, in.After)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[DNSLog]{l}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getConnectionsLog", Method: http.MethodGet, Path: "/v1/connections/log", Tags: tags,
		Description: "The open connections and the kept closed ones (the last 2000) that ended at or after since, as JSON for clients that poll; 400 without a sidecar that reports them.",
	}, func(ctx context.Context, in *connectionsLogInput) (*body[ConnectionsLog], error) {
		l, err := a.ConnectionsLog(ctx, in.Since)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[ConnectionsLog]{l}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getConnections", Method: http.MethodGet, Path: "/v1/connections", Tags: tags,
		Description: "Whether the device's connections can be followed.",
	}, func(ctx context.Context, _ *struct{}) (*body[ConnectionsState], error) {
		return &body[ConnectionsState]{a.Connections(ctx)}, nil
	})

	sse.Register(api, huma.Operation{
		OperationID: "watchConnections", Method: http.MethodGet, Path: "/v1/connections/events", Tags: tags,
		Description: "The device's connections: first the open ones and the last 2000 closed, then a line when one opens, every 10 s while its traffic grows, and when it closes.",
	}, map[string]any{"connection": Connection{}},
		func(ctx context.Context, _ *struct{}, send sse.Sender) {
			_ = a.WatchConnections(ctx, func(c Connection) error { return send.Data(c) })
		})

	huma.Register(api, huma.Operation{OperationID: "getDevice", Method: http.MethodGet, Path: "/v1/device", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*body[DeviceState], error) {
			s, err := a.Device(ctx)
			if err != nil {
				return nil, toHuma(err)
			}
			return &body[DeviceState]{s}, nil
		})

	huma.Register(api, huma.Operation{OperationID: "updateDevice", Method: http.MethodPatch, Path: "/v1/device", Tags: tags},
		func(ctx context.Context, in *deviceSettingsInput) (*body[DeviceState], error) {
			s, err := a.UpdateDevice(ctx, in.Body)
			if err != nil {
				return nil, toHuma(err)
			}
			return &body[DeviceState]{s}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "deviceAction", Method: http.MethodPost, Path: "/v1/device/actions/{action}", Tags: tags, DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *deviceActionInput) (*struct{}, error) {
		return nil, toHuma(a.DeviceAction(ctx, in.Action))
	})

	huma.Register(api, huma.Operation{
		OperationID: "deviceInput", Method: http.MethodPost, Path: "/v1/device/input", Tags: tags, DefaultStatus: http.StatusNoContent,
		Description: "Sends a tap, long press, swipe, text or key event to the device.",
	}, func(ctx context.Context, in *deviceInputBody) (*struct{}, error) {
		return nil, toHuma(a.DeviceInput(ctx, in.Body))
	})

	huma.Register(api, huma.Operation{
		OperationID: "deviceAct", Method: http.MethodPost, Path: "/v1/device/act", Tags: tags,
		Description: "Runs a batch of UI/app steps with cached ref resolution and returns the settled UI hierarchy or screenshot.",
	}, func(ctx context.Context, in *deviceActInput) (*body[DeviceActResult], error) {
		r, err := a.DeviceAct(ctx, in.Body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[DeviceActResult]{r}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "appOpen", Method: http.MethodPost, Path: "/v1/app/open", Tags: tags, DefaultStatus: http.StatusNoContent,
		Description: "Opens a URL or deep link inside the session's package.",
	}, func(ctx context.Context, in *appOpenInput) (*struct{}, error) {
		return nil, toHuma(a.OpenURL(ctx, in.Body.URL))
	})

	huma.Register(api, huma.Operation{
		OperationID: "getLogcat", Method: http.MethodGet, Path: "/v1/logcat", Tags: tags,
		Description: "Reads filtered Android logcat or crash lines with cursor pagination.",
	}, func(ctx context.Context, in *LogcatQuery) (*body[LogcatResult], error) {
		r, err := a.Logcat(ctx, *in)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[LogcatResult]{r}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getDevToolsSummary", Method: http.MethodGet, Path: "/v1/devtools/summary", Tags: tags,
		Description: "Recent console and request history kept by cdpwatch.",
	}, func(ctx context.Context, in *DevToolsSummaryQuery) (*body[DevToolsSummary], error) {
		r, err := a.DevToolsSummary(ctx, *in)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[DevToolsSummary]{r}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "runDevToolsCDP", Method: http.MethodPost, Path: "/v1/devtools/cdp", Tags: tags,
		Description: "Runs one DOM/AXTree/eval/navigation operation against a Chrome or WebView DevTools target.",
	}, func(ctx context.Context, in *cdpInput) (*body[CDPResponse], error) {
		r, err := a.DevToolsCDP(ctx, in.Body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[CDPResponse]{r}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "adbRun", Method: http.MethodPost, Path: "/v1/adb/run", Tags: tags,
		Description: "Runs an adb shell command on the session device and returns captured output.",
	}, func(ctx context.Context, in *adbRunInput) (*body[ADBRunResult], error) {
		r, err := a.ADBRun(ctx, in.Body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[ADBRunResult]{r}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "screenshot", Method: http.MethodGet, Path: "/v1/device/screenshot", Tags: tags,
		Responses: map[string]*huma.Response{"200": {
			Description: "PNG or downscaled JPEG of the current screen",
			Headers: map[string]*huma.Param{
				"X-Holtdroid-Scale": {Description: "pixel scale relative to full display resolution", Schema: &huma.Schema{Type: "string"}},
			},
			Content: map[string]*huma.MediaType{
				"image/png":  {Schema: &huma.Schema{Type: "string", Format: "binary"}},
				"image/jpeg": {Schema: &huma.Schema{Type: "string", Format: "binary"}},
			},
		}},
	}, func(ctx context.Context, opts *ScreenshotOptions) (*screenshotOutput, error) {
		data, scale, ct, err := a.ScreenshotScaled(ctx, *opts)
		if err != nil {
			return nil, toHuma(err)
		}
		return &screenshotOutput{
			ContentType:  ct,
			CacheControl: "no-store",
			Scale:        strconv.FormatFloat(scale, 'f', 4, 64),
			Body:         data,
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "uiHierarchy", Method: http.MethodGet, Path: "/v1/device/ui", Tags: tags,
		Description: "The native views on the screen with their bounds, ids and texts. Takes a second or two, and fails while the screen keeps animating.",
	}, func(ctx context.Context, _ *struct{}) (*body[UIHierarchy], error) {
		h, err := a.UIHierarchy(ctx)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[UIHierarchy]{h}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "systemBars", Method: http.MethodGet, Path: "/v1/device/insets", Tags: tags,
		Description: "How far the status and navigation bars reach in from each edge of each display.",
	}, func(ctx context.Context, _ *struct{}) (*body[SystemBars], error) {
		b, err := a.SystemBars(ctx)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[SystemBars]{b}, nil
	})
}

// AgentClient is for providers; browsers reach agents through the api proxy.
type AgentClient struct{ c client }

func NewAgentClient(baseURL string, hc *http.Client) *AgentClient {
	return &AgentClient{newClient(baseURL, hc)}
}

func (a *AgentClient) Tunnels(ctx context.Context) (Tunnels, error) {
	var t Tunnels
	err := a.c.do(ctx, http.MethodGet, "/v1/tunnels/current", nil, &t)
	return t, err
}

func (a *AgentClient) Network(ctx context.Context) (Network, error) {
	var n Network
	err := a.c.do(ctx, http.MethodGet, "/v1/network", nil, &n)
	return n, err
}

func (a *AgentClient) Status(ctx context.Context) (StatusEvent, error) {
	var s StatusEvent
	err := a.c.do(ctx, http.MethodGet, "/v1/state", nil, &s)
	return s, err
}

func (a *AgentClient) Install(ctx context.Context, req Install) error {
	return a.c.withTimeout(installTimeout).do(ctx, http.MethodPost, "/v1/install", req, nil)
}

// ExportAppData streams the app's data; ctx bounds the whole transfer.
func (a *AgentClient) ExportAppData(ctx context.Context, req AppDataExport) (AppDataInfo, io.ReadCloser, error) {
	resp, err := a.c.withTimeout(0).raw(ctx, http.MethodPost, "/v1/app-data/export", req)
	if err != nil {
		return AppDataInfo{}, nil, err
	}
	size, _ := strconv.ParseInt(resp.Header.Get(HeaderAppDataSize), 10, 64)
	cache, _ := strconv.ParseBool(resp.Header.Get(HeaderAppDataCache))
	return AppDataInfo{Size: size, Cache: cache}, resp.Body, nil
}

func (a *AgentClient) Recording(ctx context.Context) (RecordingState, error) {
	var r RecordingState
	err := a.c.do(ctx, http.MethodGet, "/v1/recording", nil, &r)
	return r, err
}

func (a *AgentClient) StartRecording(ctx context.Context, target RecordingTarget) (RecordingState, error) {
	var r RecordingState
	err := a.c.do(ctx, http.MethodPost, "/v1/recording", target, &r)
	return r, err
}

func (a *AgentClient) StopRecording(ctx context.Context) (RecordingState, error) {
	var r RecordingState
	err := a.c.withTimeout(recordingStopTimeout).do(ctx, http.MethodDelete, "/v1/recording", nil, &r)
	return r, err
}

type watchTunnelsInput struct {
	Probe bool `query:"probe" doc:"while this stream is open, check every few seconds whether a server answers behind each published port"`
}
