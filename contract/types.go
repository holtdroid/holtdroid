package contract

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

var (
	ErrNotFound   = errors.New("not found")
	ErrNoCapacity = errors.New("no free slot")
	ErrInvalid    = errors.New("invalid request")
	ErrBusy       = errors.New("busy")
	ErrTooLarge   = errors.New("too large")
	// ErrUnsupported answers an optional part of a contract that an
	// implementation doesn't offer, such as Devices or snapshots.
	ErrUnsupported = errors.New("not supported")
	// ErrNoSpace refuses a write that would leave the host with less free
	// disk than its provider keeps in reserve.
	ErrNoSpace = errors.New("not enough free disk space")
)

type Health struct {
	OK bool `json:"ok"`
}

type DisplayKind string

const DisplayScrcpy DisplayKind = "scrcpy"

type Location struct {
	ID         string   `json:"id"`
	Label      string   `json:"label"`
	DefaultFor []string `json:"defaultFor,omitempty" doc:"packages (or package:label) that start in this location instead of the default one"`
}

type Capabilities struct {
	Kind            string      `json:"kind"`
	Display         DisplayKind `json:"display" enum:"scrcpy"`
	DevTools        bool        `json:"devtools"`
	Clipboard       bool        `json:"clipboard"`
	Locations       []Location  `json:"locations"`
	DefaultLocation string      `json:"defaultLocation,omitempty"`
	ABIs            []string    `json:"abis"`
	Screens         []Display   `json:"screens,omitempty" doc:"screens a session can be launched with (virtual devices); the first is the default"`
	RefreshRates    []int       `json:"refreshRates,omitempty" doc:"display refresh rates in Hz a session can be launched with (virtual devices); the first is the default"`
	Versions        []string    `json:"versions,omitempty" doc:"Android versions a session can be launched with (virtual devices), newest first"`
	WebView         bool        `json:"webview,omitempty" doc:"a session can start with a WebView build from the portal's catalog instead of the built-in one"`
	WebDriver       bool        `json:"webdriver,omitempty" doc:"the agent runs chromedriver for WebDriver sessions (decision #196)"`
	Scripts         bool        `json:"scripts,omitempty" doc:"the agent loads users' Frida scripts into the app (decision #198)"`
	MITM            bool        `json:"mitm,omitempty" doc:"sessions run behind the agent's traffic proxy, and inspectHttps can install its CA (decision #199)"`
	WebViewPackages []string    `json:"webviewPackages,omitempty" doc:"the WebView packages the catalog builds must be, e.g. com.google.android.webview for phones, whose Android takes only Google-signed WebViews; empty means any"`
	Devices         bool        `json:"devices,omitempty" doc:"the provider keeps persistent devices under /v1/devices"`
	ContractVersion int         `json:"contractVersion,omitempty" doc:"the contract.Version the provider was built with"`
}

// Display is a virtual device's screen: size, density and the emulated
// cutout (none, or one of Android's DisplayCutoutEmulation overlays).
type Display struct {
	ID     string       `json:"id" minLength:"1"`
	Brand  string       `json:"brand,omitempty" doc:"the maker of a real device's screen; empty for a generic screen"`
	Label  string       `json:"label" doc:"a short name: HD+, or the device's model"`
	Like   string       `json:"like,omitempty" doc:"phones with this screen, e.g. Galaxy A05, Redmi 13C"`
	Width  int          `json:"width" minimum:"1"`
	Height int          `json:"height" minimum:"1"`
	DPI    int          `json:"dpi" minimum:"1"`
	Radius float64      `json:"radius,omitempty" doc:"corner radius of the display in dp"`
	Cutout string       `json:"cutout,omitempty" enum:"none,corner,double,hole,tall,waterfall" doc:"the Android overlay that gives apps the cutout's insets; derived from shape when empty"`
	Shape  *CutoutShape `json:"shape,omitempty" doc:"what the UI draws over the stream; derived from cutout when empty"`
}

// CutoutShape is a camera cutout in dp, measured from the top edge.
type CutoutShape struct {
	Kind   string  `json:"kind" enum:"circle,pill,drop,notch" doc:"circle: a punch hole; pill: a rounded capsule; drop: a waterdrop or U notch; notch: a wide notch"`
	Align  string  `json:"align,omitempty" enum:"left,center,right" doc:"where on the top edge; center when empty"`
	Offset float64 `json:"offset,omitempty" doc:"for left and right: dp from that edge to the shape's center"`
	Top    float64 `json:"top" doc:"dp from the top edge to the shape's top"`
	Width  float64 `json:"width" minimum:"1"`
	Height float64 `json:"height,omitempty" doc:"defaults to width"`
}

var Cutouts = []string{"none", "corner", "double", "hole", "tall", "waterfall"}

type SlotState string

const (
	SlotFree        SlotState = "free"
	SlotBusy        SlotState = "busy"
	SlotOffline     SlotState = "offline"
	SlotMaintenance SlotState = "maintenance"
)

type Slot struct {
	ID           string            `json:"id"`
	Label        string            `json:"label"`
	Group        string            `json:"group,omitempty" doc:"the machine the slot runs on, such as an emulator's Kubernetes node; slots with the same group share it"`
	State        SlotState         `json:"state" enum:"free,busy,offline,maintenance"`
	Capabilities *SlotCapabilities `json:"capabilities,omitempty" doc:"what this slot's device can do, when it differs from device to device; empty means the provider's capabilities"`
	Maintenance  *Maintenance      `json:"maintenance,omitempty" doc:"set while the slot, or its whole provider, is held for maintenance: no new sessions start on it, a running one keeps going"`
}

type DevToolsScope string

const (
	DevToolsAll        DevToolsScope = "all"
	DevToolsDebuggable DevToolsScope = "debuggable"
)

// SlotCapabilities describe one physical device.
type SlotCapabilities struct {
	Model       string        `json:"model,omitempty"`
	Android     string        `json:"android,omitempty" doc:"Android version, e.g. 15"`
	ABIs        []string      `json:"abis"`
	Root        bool          `json:"root" doc:"the agent has root on the device"`
	DevTools    DevToolsScope `json:"devtools" enum:"all,debuggable" doc:"all WebViews, or only those of debuggable builds"`
	ADB         bool          `json:"adb" doc:"ADB tunnels (browser and holtdroid client) are available"`
	Screen      *Display      `json:"screen,omitempty" doc:"the device's screen when it is a virtual one chosen at launch: size, density and emulated cutout"`
	RefreshRate int           `json:"refreshRate,omitempty" doc:"the display refresh rate in Hz chosen at launch (virtual devices)"`
	Shell       bool          `json:"shell" doc:"ADB runs any shell command, so the Terminal tab is offered; otherwise only the allowlisted commands behind the other tabs"`
	AppData     bool          `json:"appData" doc:"app data can be saved and restored"`
}

type Capacity struct {
	Slots       []Slot       `json:"slots"`
	Maintenance *Maintenance `json:"maintenance,omitempty" doc:"the whole provider is held for maintenance"`
}

func (c Capacity) Free() int {
	n := 0
	for _, s := range c.Slots {
		if s.State == SlotFree {
			n++
		}
	}
	return n
}

// Pick returns the index of the free slot a session goes to: the slot with
// the given ID, or the first free one when id is empty.
func (c Capacity) Pick(id string) (int, error) {
	if id == "" {
		if i := slices.IndexFunc(c.Slots, func(s Slot) bool { return s.State == SlotFree }); i >= 0 {
			return i, nil
		}
		return -1, ErrNoCapacity
	}
	i := slices.IndexFunc(c.Slots, func(s Slot) bool { return s.ID == id })
	switch {
	case i < 0:
		return -1, fmt.Errorf("%w: unknown slot %q", ErrInvalid, id)
	case c.Slots[i].State != SlotFree:
		return -1, ErrNoCapacity
	}
	return i, nil
}

type SessionState string

const (
	StateProvisioning  SessionState = "provisioning"
	StateBooting       SessionState = "booting"
	StateInstalling    SessionState = "installing"
	StateRestoring     SessionState = "restoring"
	StateInstrumenting SessionState = "instrumenting"
	StateReady         SessionState = "ready"
	StateStopping      SessionState = "stopping"
	StateFailed        SessionState = "failed"
)

type CreateSession struct {
	ArtifactURL  string           `json:"artifactUrl,omitempty" format:"uri" doc:"the APK under test; empty together with artifactRef and package for a device-mode session, which installs nothing"`
	ArtifactRef  string           `json:"artifactRef,omitempty"`
	Package      string           `json:"package,omitempty"`
	Label        string           `json:"label,omitempty" doc:"app label from the APK manifest, used with package to pick a per-flavor default location"`
	Owner        string           `json:"owner" minLength:"1"`
	Location     string           `json:"location,omitempty"`
	Slot         string           `json:"slot,omitempty" doc:"run on this slot; empty picks any free one"`
	Screen       string           `json:"screen,omitempty" doc:"one of the provider's screens; empty takes the first"`
	Android      string           `json:"android,omitempty" doc:"one of the provider's Android versions; empty takes the newest"`
	RefreshRate  int              `json:"refreshRate,omitempty" minimum:"0" doc:"one of the provider's display refresh rates in Hz; 0 takes the first"`
	AppData      *AppDataRestore  `json:"appData,omitempty" doc:"app data to put back after installing the app and before it first starts"`
	SaveAppData  bool             `json:"saveAppData,omitempty" doc:"save the app's data when the session is stopped or reaped"`
	Scripts      string           `json:"scripts,omitempty" format:"uri" doc:"api-internal URL of the []UserScript the agent loads into the app at every start; needs Capabilities.Scripts (decision #198)"`
	WebView      *WebViewInstall  `json:"webview,omitempty" doc:"a WebView build to install over the built-in one before the app; needs the provider's webview capability"`
	Frontend     string           `json:"frontend,omitempty" pattern:"^[0-9a-f]{40}$" doc:"the Chromium commit whose DevTools frontend fits the app itself, from the build's frontend tag; for Chromium builds that report none of their own"`
	Recording    *RecordingTarget `json:"recording,omitempty" doc:"record the session from the moment it is first ready"`
	Route        *NetworkRoute    `json:"route,omitempty" doc:"the route last measured through the session's location, which the agent starts from"`
	DarkMode     *bool            `json:"darkMode,omitempty" doc:"turn the device's dark theme on or off before the app first starts; empty leaves it"`
	InspectHTTPS bool             `json:"inspectHttps,omitempty" doc:"install the session's CA and decrypt HTTPS in the traffic proxy from the start; needs the mitm capability"`
}

// DeviceMode reports a session without an APK under test: the agent installs
// nothing, leaves the home screen alone and keeps whatever /data holds.
func (c CreateSession) DeviceMode() bool {
	return c.ArtifactURL == "" && c.ArtifactRef == "" && c.Package == ""
}

func (c CreateSession) Validate() error {
	if !c.DeviceMode() && (c.ArtifactURL == "" || c.ArtifactRef == "" || c.Package == "") {
		return fmt.Errorf("%w: artifactUrl, artifactRef and package go together; leave all three empty for device mode", ErrInvalid)
	}
	return nil
}

// WebViewInstall is a WebView build that serves every app for the session:
// a com.android.webview build updates the built-in WebView, another package
// is installed next to it and made the device's WebView implementation.
type WebViewInstall struct {
	URL      string `json:"url" format:"uri"`
	Version  string `json:"version" minLength:"1" doc:"e.g. 158.0.8123.0"`
	Package  string `json:"package,omitempty" doc:"the build's package; empty means com.android.webview. Any other one (com.google.android.webview) must be a WebView provider the image allows"`
	Frontend string `json:"frontend,omitempty" pattern:"^[0-9a-f]{40}$" doc:"the Chromium commit whose DevTools frontend fits this build; Chromium snapshot builds report none of their own"`
	ABI      string `json:"abi,omitempty" doc:"the ABI to install it for, when the build has libraries for one 64-bit ABI only; Android 15 and later refuse such a multiArch APK otherwise"`
}

type AppDataKind string

const (
	AppDataData  AppDataKind = "data"
	AppDataCache AppDataKind = "cache"
)

type AppDataRestore struct {
	URL   string `json:"url" format:"uri" doc:"a zstd-compressed tar from the agent's app data export"`
	Cache bool   `json:"cache" doc:"also restore the cache directories, if the archive has them"`
}

func (r *AppDataRestore) Kind() AppDataKind {
	switch {
	case r == nil:
		return ""
	case r.Cache:
		return AppDataCache
	default:
		return AppDataData
	}
}

// AppDataExport asks the agent to stop the app and stream its private data.
type AppDataExport struct {
	Cache        bool  `json:"cache" doc:"include cache and code_cache"`
	MaxCacheSize int64 `json:"maxCacheSize,omitempty" minimum:"0" doc:"bytes; a bigger cache is left out, 0 means no limit"`
	MaxSize      int64 `json:"maxSize,omitempty" minimum:"0" doc:"bytes; the cache is left out when it would push the archive over this, and data bigger than this is refused; 0 means no limit"`
	Restart      bool  `json:"restart" doc:"start the app again once the archive is written"`
}

// AppDataInfo describes an export before its archive is streamed.
type AppDataInfo struct {
	Size  int64 `json:"size" doc:"bytes on the device, uncompressed"`
	Cache bool  `json:"cache" doc:"the archive includes the cache"`
}

type Session struct {
	ID           string            `json:"id"`
	Slot         string            `json:"slot"`
	SlotLabel    string            `json:"slotLabel,omitempty" doc:"what users see for the slot; empty means its id"`
	Owner        string            `json:"owner"`
	Package      string            `json:"package"`
	ArtifactRef  string            `json:"artifactRef"`
	Location     string            `json:"location,omitempty"`
	AppData      AppDataKind       `json:"appData,omitempty" enum:"data,cache" doc:"the app data restored at launch: data, or data with its cache; empty for a fresh install"`
	WebView      string            `json:"webview,omitempty" doc:"the version of the WebView build installed at launch; empty for the built-in WebView"`
	SaveAppData  bool              `json:"saveAppData,omitempty" doc:"the app's data is saved when the session is stopped or reaped"`
	State        SessionState      `json:"state" enum:"provisioning,booting,installing,restoring,instrumenting,ready,stopping,failed"`
	Reason       string            `json:"reason,omitempty"`
	Detail       string            `json:"detail,omitempty"`
	Capabilities *SlotCapabilities `json:"capabilities,omitempty" doc:"the capabilities of the slot the session runs on, when the provider reports them per slot"`
	AgentURL     string            `json:"agentUrl"`
	TunnelURL    string            `json:"tunnelUrl,omitempty" doc:"in-cluster base URL of the agent's tunnel endpoints, for the ssh-gateway only"`
	CreatedAt    time.Time         `json:"createdAt"`
	LastActivity time.Time         `json:"lastActivity"`
}

type SessionList struct {
	Items []Session `json:"items"`
}

type Touch struct {
	LastActivity time.Time `json:"lastActivity"`
}

type StatusEvent struct {
	State      SessionState `json:"state" enum:"provisioning,booting,installing,restoring,instrumenting,ready,stopping,failed"`
	Reason     string       `json:"reason,omitempty"`
	Detail     string       `json:"detail,omitempty"`
	AppRunning bool         `json:"appRunning" doc:"The app is running under instrumentation; once it is closed it stays closed until it is started again"`
	Recording  string       `json:"recording,omitempty" doc:"the recording in progress"`
	RecordedAt time.Time    `json:"recordedAt,omitzero" doc:"when the recording in progress started"`
	// ContractVersion is filled in by RegisterAgent.
	ContractVersion int `json:"contractVersion,omitempty" doc:"the contract.Version the agent was built with"`
}

// Install replaces the app in a running session with another build of the
// same package.
type Install struct {
	ArtifactURL string `json:"artifactUrl" format:"uri"`
	ArtifactRef string `json:"artifactRef" minLength:"1"`
	KeepData    bool   `json:"keepData" doc:"Install over the current build, upgrade or downgrade, keeping the app's data; otherwise uninstall it first"`
}

type DevToolsTarget struct {
	Socket      string `json:"socket"`
	PID         int    `json:"pid"`
	Process     string `json:"process"`
	ID          string `json:"id"`
	Type        string `json:"type"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	FrontendRev string `json:"frontendRev"`
}

type DevToolsTargets struct {
	Items []DevToolsTarget `json:"items"`
}

type Clipboard struct {
	Text string `json:"text" maxLength:"65536"`
}

type Vibration struct {
	Usage      string `json:"usage" doc:"VibrationAttributes usage: NOTIFICATION, ALARM, RINGTONE, COMMUNICATION_REQUEST, MEDIA, UNKNOWN, …"`
	Package    string `json:"package,omitempty"`
	DurationMS int64  `json:"durationMs" doc:"0 when the length isn't known yet (a running or repeating pattern)"`
}

type Screen struct {
	On     bool `json:"on" doc:"the display is awake; false while it is off or dozing"`
	Locked bool `json:"locked" doc:"the keyguard is showing"`
}

type Network struct {
	Location   string        `json:"location"`
	ExternalIP string        `json:"externalIp,omitempty"`
	Country    string        `json:"country,omitempty"`
	Route      *NetworkRoute `json:"route,omitempty" doc:"the route through the location as last measured; empty on devices that don't measure it"`
}

type SetLocation struct {
	Location string `json:"location" minLength:"1"`
}

type DeviceAction string

const (
	DeviceVolumeUp      DeviceAction = "volume-up"
	DeviceVolumeDown    DeviceAction = "volume-down"
	DeviceMute          DeviceAction = "mute"
	DeviceScreenOff     DeviceAction = "screen-off"
	DeviceLock          DeviceAction = "lock"
	DeviceUnlock        DeviceAction = "unlock"
	DeviceBack          DeviceAction = "back"
	DeviceHome          DeviceAction = "home"
	DeviceRecents       DeviceAction = "recents"
	DeviceNotifications DeviceAction = "notifications"
	DeviceQuickSettings DeviceAction = "quick-settings"
	DeviceRotateLeft    DeviceAction = "rotate-left"
	DeviceRotateRight   DeviceAction = "rotate-right"
)

type DeviceInputKind string

const (
	InputTap       DeviceInputKind = "tap"
	InputLongPress DeviceInputKind = "long-press"
	InputSwipe     DeviceInputKind = "swipe"
	InputText      DeviceInputKind = "text"
	InputKey       DeviceInputKind = "key"
)

type DeviceInput struct {
	Kind       DeviceInputKind `json:"kind" enum:"tap,long-press,swipe,text,key"`
	X          int             `json:"x,omitempty" minimum:"0" doc:"device pixels in the current rotation"`
	Y          int             `json:"y,omitempty" minimum:"0"`
	X2         int             `json:"x2,omitempty" minimum:"0" doc:"swipe end x"`
	Y2         int             `json:"y2,omitempty" minimum:"0" doc:"swipe end y"`
	DurationMS int             `json:"durationMs,omitempty" minimum:"0" maximum:"10000" doc:"long-press or swipe duration in ms"`
	Text       string          `json:"text,omitempty" maxLength:"4096"`
	Key        string          `json:"key,omitempty" maxLength:"64" doc:"Android key name (ENTER, BACK, DEL, …) or numeric keycode"`
}

// NetworkProfile names emulated network conditions, one of
// DeviceState.NetworkProfiles.
type NetworkProfile string

const NetworkFull NetworkProfile = "full"

// NetworkProfileInfo is an offered network profile: a link or a scenario
// that changes the link over time. The numbers describe the link (a
// scenario's are zero unless it has one base link).
type NetworkProfileInfo struct {
	ID          NetworkProfile `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Scenario    bool           `json:"scenario" doc:"conditions change over time"`
	RTT         int            `json:"rtt,omitempty" doc:"round trip added, ms"`
	Jitter      int            `json:"jitter,omitempty" doc:"round trip jitter, ms"`
	Down        int            `json:"down,omitempty" doc:"download kbit/s; empty is unlimited"`
	Up          int            `json:"up,omitempty" doc:"upload kbit/s; empty is unlimited"`
	Loss        float64        `json:"loss,omitempty" doc:"percent of packets lost in each direction"`
	Burst       int            `json:"burst,omitempty" doc:"mean length of a run of lost packets; empty for independent losses"`
	Steps       []NetworkStep  `json:"steps,omitempty" doc:"a scenario's steps, looped in order"`
}

// NetworkStep is one step of a scenario: a link held for a random time
// between min and max.
type NetworkStep struct {
	Profile NetworkProfile `json:"profile" doc:"the link held; empty is an outage, every packet dropped"`
	Min     int            `json:"min" doc:"shortest hold, ms"`
	Max     int            `json:"max" doc:"longest hold, ms"`
}

type NetworkLink struct {
	RTT    int     `json:"rtt" doc:"round trip, ms"`
	Jitter int     `json:"jitter,omitempty" doc:"round trip jitter, ms"`
	Down   int     `json:"down,omitempty" doc:"download kbit/s; empty is unlimited"`
	Up     int     `json:"up,omitempty" doc:"upload kbit/s; empty is unlimited"`
	Loss   float64 `json:"loss,omitempty" doc:"percent of packets lost in each direction"`
}

// NetworkRegionInfo is a country whose mobile users a session can stand in
// for: its typical mobile link and the round trips from its operators to
// the CDN edge serving them and to each server location.
type NetworkRegionInfo struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Country     string             `json:"country" doc:"ISO 3166-1 alpha-2"`
	Description string             `json:"description"`
	Access      NetworkLink        `json:"access" doc:"the typical mobile link, used while networkProfile is full"`
	Edge        string             `json:"edge" doc:"where CDN traffic is usually served from"`
	EdgeRTT     int                `json:"edgeRtt" doc:"round trip from the operator to that CDN edge, ms"`
	Servers     []NetworkServerRTT `json:"servers"`
}

type NetworkServerRTT struct {
	Server string `json:"server"`
	RTT    int    `json:"rtt" doc:"round trip from the operator to the server location, ms"`
}

// NetworkServerInfo is where the app's servers may run.
type NetworkServerInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type NetworkPathClass string

const (
	NetworkPathEdge   NetworkPathClass = "edge"
	NetworkPathOrigin NetworkPathClass = "origin"
)

// NetworkPath is one class of destinations and the round trip emulated to
// it on top of the access link: the region's path minus what the session's
// own route already takes.
type NetworkPath struct {
	Class    NetworkPathClass `json:"class" enum:"edge,origin" doc:"edge: CDN address ranges and DNS; origin: the backends and everything else"`
	Target   int              `json:"target" doc:"the region's round trip beyond the access link, ms"`
	Baseline int              `json:"baseline,omitempty" doc:"the round trip the session's own route takes there, ms; empty when it couldn't be measured"`
	Added    int              `json:"added" doc:"round trip added beyond the access link, ms: target minus baseline, never below 0"`
}

// NetworkRoute is the session's own route through its VPN location, which
// every emulated network comes on top of.
type NetworkRoute struct {
	Edge    int                `json:"edge,omitempty" doc:"round trip to the nearest Cloudflare edge, ms; empty when it couldn't be measured"`
	Servers []NetworkServerRTT `json:"servers,omitempty" doc:"round trips to the server locations that could be measured"`
	Down    int                `json:"down,omitempty" doc:"download kbit/s the route carried in a test; empty when it couldn't be measured"`
	At      time.Time          `json:"at" doc:"when the round trips were measured"`
	DownAt  time.Time          `json:"downAt,omitzero" doc:"when the bandwidth was measured"`
}

type NetworkRegionState struct {
	Region    string        `json:"region"`
	Server    string        `json:"server"`
	Backends  []string      `json:"backends,omitempty"`
	Addresses []string      `json:"addresses,omitempty" doc:"the backends' addresses so far: resolved by the agent, and what the device got when it looked one up"`
	Paths     []NetworkPath `json:"paths"`
}

type NetworkRegionSettings struct {
	Region   string   `json:"region" pattern:"^[a-z0-9-]{0,32}$" maxLength:"32" doc:"one of DeviceState.networkRegions; empty turns regional paths off"`
	Server   string   `json:"server,omitempty" pattern:"^[a-z0-9-]{0,32}$" maxLength:"32" doc:"one of DeviceState.networkServers; empty picks the first"`
	Backends []string `json:"backends,omitempty" maxItems:"16" doc:"host names, *.names or IPv4 addresses of the app's backend: their traffic takes the server's path even when a CDN fronts them"`
}

// UIHierarchy is the native view tree of the windows on the screen, read
// with uiautomator.
type UIHierarchy struct {
	Rotation   int      `json:"rotation" minimum:"0" maximum:"3" doc:"the display's rotation in quarter turns"`
	Generation int64    `json:"generation,omitempty" doc:"monotonic snapshot counter for resolving element refs"`
	Package    string   `json:"package,omitempty" doc:"the focused app's package"`
	Activity   string   `json:"activity,omitempty" doc:"the focused activity"`
	Nodes      []UINode `json:"nodes" doc:"depth first"`
}

// SystemBars are the insets of the status and navigation bars of each
// display, read from the window manager.
type SystemBars struct {
	Displays []DisplayBars `json:"displays" doc:"the default display first"`
}

type DisplayBars struct {
	ID     int `json:"id" doc:"the display's id; -1 when the window manager didn't say"`
	Width  int `json:"width" doc:"device pixels in the current rotation"`
	Height int `json:"height"`
	Top    int `json:"top" doc:"device pixels the bars cover from this edge"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
	Left   int `json:"left"`
}

type UINode struct {
	Parent        int    `json:"parent" doc:"index of the parent in nodes, -1 for a window's root"`
	Index         int    `json:"index,omitempty" doc:"child index among siblings"`
	Class         string `json:"class"`
	ResourceID    string `json:"resourceId,omitempty"`
	Text          string `json:"text,omitempty"`
	Description   string `json:"description,omitempty" doc:"content description"`
	Package       string `json:"package,omitempty"`
	Clickable     bool   `json:"clickable,omitempty"`
	Enabled       bool   `json:"enabled,omitempty"`
	Focused       bool   `json:"focused,omitempty"`
	Checked       bool   `json:"checked,omitempty"`
	Selected      bool   `json:"selected,omitempty"`
	Scrollable    bool   `json:"scrollable,omitempty"`
	LongClickable bool   `json:"longClickable,omitempty"`
	Password      bool   `json:"password,omitempty"`
	X             int    `json:"x" doc:"device pixels in the current rotation"`
	Y             int    `json:"y"`
	W             int    `json:"w"`
	H             int    `json:"h"`
}

type DeviceState struct {
	AirplaneMode       bool                 `json:"airplaneMode"`
	WiFi               bool                 `json:"wifi"`
	MobileData         bool                 `json:"mobileData"`
	BatterySaver       bool                 `json:"batterySaver"`
	BatteryLevel       int                  `json:"batteryLevel"`
	Charging           bool                 `json:"charging"`
	DarkMode           bool                 `json:"darkMode"`
	FontScale          float64              `json:"fontScale"`
	AnimationScale     float64              `json:"animationScale" doc:"Android's window, transition and animator duration scale; 0 turns animations off"`
	Density            int                  `json:"density"`
	DefaultDensity     int                  `json:"defaultDensity"`
	Brightness         int                  `json:"brightness" minimum:"0" maximum:"100" doc:"the screen brightness setting, percent of the brightest"`
	AutoBrightness     bool                 `json:"autoBrightness" doc:"Android picks the brightness from the light sensor"`
	Rotation           int                  `json:"rotation" minimum:"0" maximum:"3"`
	ScreenWidth        int                  `json:"screenWidth" doc:"the display's size in pixels as streamed (an override from wm size wins); 0 when unknown"`
	ScreenHeight       int                  `json:"screenHeight"`
	RefreshRate        int                  `json:"refreshRate" doc:"the display's highest refresh rate in Hz; 0 when the device doesn't report it"`
	Volume             int                  `json:"volume" doc:"the media volume step, 0 while muted"`
	VolumeMax          int                  `json:"volumeMax" doc:"the highest media volume step; 0 when the device doesn't report its volume"`
	Muted              bool                 `json:"muted" doc:"the media stream is muted"`
	Navigation         Navigation           `json:"navigation,omitempty" enum:"gestures,buttons" doc:"Android's system navigation: gestures or the back, home and recents buttons; empty where it can't be changed"`
	NetworkProfile     NetworkProfile       `json:"networkProfile,omitempty" doc:"empty when the device can't emulate network conditions"`
	NetworkProfiles    []NetworkProfileInfo `json:"networkProfiles,omitempty" doc:"the profiles networkProfile may be set to"`
	NetworkStep        *int                 `json:"networkStep,omitempty" doc:"the step of the networkProfile scenario running now, from 0; empty unless it is a scenario"`
	NetworkStepSince   *time.Time           `json:"networkStepSince,omitempty" doc:"when networkStep began"`
	NetworkRegion      *NetworkRegionState  `json:"networkRegion,omitempty" doc:"the region whose paths are emulated; empty while none is"`
	NetworkRegions     []NetworkRegionInfo  `json:"networkRegions,omitempty" doc:"the regions networkRegion may be set to"`
	NetworkServers     []NetworkServerInfo  `json:"networkServers,omitempty"`
	NetworkRoute       *NetworkRoute        `json:"networkRoute,omitempty" doc:"the session's own route, measured every minute; empty before the first measurement"`
	TimeZone           string               `json:"timeZone"`
	Locale             string               `json:"locale"`
	Locales            []string             `json:"locales" doc:"the system languages in order: the first is locale, the rest add their keyboard layouts"`
	LanguageScope      LanguageScope        `json:"languageScope" enum:"system,app" doc:"system: locales are the system languages; app: only the app under test's language can be set (phones without root)"`
	Geo                *GeoPoint            `json:"geo,omitempty" doc:"the faked GPS position; empty while the device reports its default one"`
	TimeZoneOverride   bool                 `json:"timeZoneOverride" doc:"the time zone is a session override set by the user; otherwise it follows the VPN location"`
	VPNTimeZone        string               `json:"vpnTimeZone,omitempty" doc:"the active VPN location's time zone; empty when it has none"`
	GeoOverride        bool                 `json:"geoOverride" doc:"the GPS is a session override set by the user; otherwise it follows the VPN location"`
	Route              *GeoRouteState       `json:"route,omitempty" doc:"the route geo is moving along; empty while it stands still"`
	CanFakeGeo         bool                 `json:"canFakeGeo"`
	CanSimulateBattery bool                 `json:"canSimulateBattery" doc:"the battery level and charging can be set; battery saver works everywhere"`
	CanSetTime         bool                 `json:"canSetTime" doc:"the device clock can be moved off real time; redroid shares the server's clock"`
	USBNetwork         bool                 `json:"usbNetwork" doc:"the device reaches the internet over USB through the host, so Wi-Fi and mobile data are off on purpose"`
	AutoTime           bool                 `json:"autoTime"`
	TimeOffset         int64                `json:"timeOffset" doc:"device clock minus real time, in milliseconds"`
}

type Navigation string

const (
	NavigationGestures Navigation = "gestures"
	NavigationButtons  Navigation = "buttons"
)

type LanguageScope string

const (
	LanguageSystem LanguageScope = "system"
	LanguageApp    LanguageScope = "app"
)

type GeoPoint struct {
	Latitude  float64 `json:"latitude" minimum:"-90" maximum:"90"`
	Longitude float64 `json:"longitude" minimum:"-180" maximum:"180"`
}

// DeviceSettings changes the fields that are set and leaves the rest alone.
type DeviceSettings struct {
	AirplaneMode   *bool                  `json:"airplaneMode,omitempty"`
	WiFi           *bool                  `json:"wifi,omitempty"`
	MobileData     *bool                  `json:"mobileData,omitempty"`
	BatterySaver   *bool                  `json:"batterySaver,omitempty"`
	BatteryLevel   *int                   `json:"batteryLevel,omitempty" minimum:"0" maximum:"100" doc:"0 is taken as 1: Android shuts down on an empty battery"`
	Charging       *bool                  `json:"charging,omitempty"`
	DarkMode       *bool                  `json:"darkMode,omitempty"`
	FontScale      *float64               `json:"fontScale,omitempty" minimum:"0.5" maximum:"3"`
	AnimationScale *float64               `json:"animationScale,omitempty" minimum:"0" maximum:"10" doc:"sets all three animation scales: 0 turns animations off, which saves CPU with software rendering"`
	Density        *int                   `json:"density,omitempty" minimum:"0" maximum:"1000" doc:"0 restores the default"`
	Brightness     *int                   `json:"brightness,omitempty" minimum:"0" maximum:"100" doc:"sets the screen brightness and turns autoBrightness off unless it is set too"`
	AutoBrightness *bool                  `json:"autoBrightness,omitempty"`
	Rotation       *int                   `json:"rotation,omitempty" minimum:"0" maximum:"3"`
	Volume         *int                   `json:"volume,omitempty" minimum:"0" maximum:"100" doc:"sets the media volume step, which also unmutes it above 0"`
	Muted          *bool                  `json:"muted,omitempty" doc:"true mutes the media stream, false brings back the volume it had"`
	Navigation     *Navigation            `json:"navigation,omitempty" enum:"gestures,buttons" doc:"switches Android's system navigation where DeviceState.navigation is set"`
	NetworkProfile *NetworkProfile        `json:"networkProfile,omitempty" pattern:"^[a-z0-9-]{1,32}$" maxLength:"32" doc:"one of DeviceState.networkProfiles"`
	NetworkRegion  *NetworkRegionSettings `json:"networkRegion,omitempty" doc:"emulates a region's paths to CDNs and servers on top of networkProfile"`
	TimeZone       *string                `json:"timeZone,omitempty" pattern:"^[A-Za-z][A-Za-z0-9_+/-]*$" maxLength:"64"`
	Locales        []string               `json:"locales,omitempty" minItems:"1" maxItems:"8" doc:"the system languages in order: the first sets the UI language, the rest add their keyboard layouts"`
	Geo            *GeoPoint              `json:"geo,omitempty" doc:"fakes the GPS position"`
	ResetGeo       bool                   `json:"resetGeo,omitempty" doc:"puts the default GPS position back"`
	Route          *GeoRoute              `json:"route,omitempty" doc:"moves the GPS from the first point along the rest; geo, resetGeo or stopRoute stop it"`
	StopRoute      bool                   `json:"stopRoute,omitempty" doc:"stops the route where it is and keeps that position"`
	ResetTimeZone  bool                   `json:"resetTimeZone,omitempty" doc:"goes back to the VPN location's time zone"`
	AutoTime       *bool                  `json:"autoTime,omitempty" doc:"true syncs the clock with real time and keeps it synced"`
	TimeOffset     *int64                 `json:"timeOffset,omitempty" minimum:"-3155760000000" maximum:"3155760000000" doc:"sets the device clock to real time plus this many milliseconds and turns autoTime off"`
}

// Tunnels is what the ssh-gateway and browsers have open into a session right now.
type Tunnels struct {
	ADB     []ADBTunnel     `json:"adb"`
	Reverse []ReverseTunnel `json:"reverse"`
}

type ADBTunnel struct {
	User   string    `json:"user"`
	Client string    `json:"client" enum:"ssh,browser" doc:"ssh: through the ssh-gateway, browser: the portal's own ADB connection"`
	Since  time.Time `json:"since"`
}

type ReverseTunnel struct {
	Port        int       `json:"port" doc:"device port published as localhost:{port}"`
	User        string    `json:"user"`
	Since       time.Time `json:"since"`
	Connections int       `json:"connections" doc:"device-side connections open right now"`
	State       PortState `json:"state" enum:"unknown,up,down" doc:"whether a server answers behind the port on the publisher's machine"`
}

type PortState string

const (
	PortUnknown PortState = "unknown"
	PortUp      PortState = "up"
	PortDown    PortState = "down"
)

// Metrics is one sample of a session's load. Rates are averaged since the
// previous sample; what a device can't measure is left out.
type Metrics struct {
	At       time.Time     `json:"at"`
	Interval float64       `json:"interval" doc:"seconds since the previous sample"`
	Device   DeviceLoad    `json:"device"`
	App      *AppLoad      `json:"app,omitempty" doc:"absent while the app isn't running"`
	Host     *HostLoad     `json:"host,omitempty" doc:"the container the device runs in, for emulators"`
	Thermal  []Temperature `json:"thermal"`
}

type DeviceLoad struct {
	Cores        int     `json:"cores"`
	CPU          float64 `json:"cpu" doc:"percent of all cores"`
	MemoryUsed   int64   `json:"memoryUsed"`
	MemoryTotal  int64   `json:"memoryTotal"`
	StorageUsed  int64   `json:"storageUsed" doc:"bytes used on /data"`
	StorageTotal int64   `json:"storageTotal"`
	RxRate       float64 `json:"rxRate" doc:"bytes per second received, all interfaces but loopback"`
	TxRate       float64 `json:"txRate" doc:"bytes per second sent"`
}

type AppLoad struct {
	Processes []ProcessLoad `json:"processes" doc:"the app's processes and its WebView renderers"`
	FPS       float64       `json:"fps" doc:"frames the app rendered per second; 0 while nothing changes on screen"`
	Jank      float64       `json:"jank" doc:"percent of those frames that missed their deadline"`
}

type ProcessLoad struct {
	PID    int     `json:"pid"`
	Name   string  `json:"name"`
	CPU    float64 `json:"cpu" doc:"percent of all device cores"`
	Memory int64   `json:"memory" doc:"proportional set size in bytes"`
}

type HostLoad struct {
	CPU         float64 `json:"cpu" doc:"cores in use"`
	CPULimit    float64 `json:"cpuLimit" doc:"cores the container may use: its limit, or every core of the node"`
	Throttled   float64 `json:"throttled" doc:"percent of the interval the container was CPU-throttled"`
	MemoryUsed  int64   `json:"memoryUsed" doc:"working set: usage without inactive page cache"`
	MemoryLimit int64   `json:"memoryLimit" doc:"the container's memory limit, or the node's memory"`
	SwapUsed    int64   `json:"swapUsed,omitempty" doc:"bytes of the container's memory in swap"`
	SwapLimit   int64   `json:"swapLimit,omitempty" doc:"swap the container may use: its limit capped at the node's swap; 0 when it may not swap, the node has none or the cgroup has no swap accounting"`
}

type TemperatureSource string

const (
	TemperatureDevice TemperatureSource = "device"
	TemperatureHost   TemperatureSource = "host"
)

type Temperature struct {
	Source  TemperatureSource `json:"source" enum:"device,host"`
	Type    string            `json:"type" doc:"cpu, gpu, battery, skin, npu, … or the host's thermal zone type"`
	Name    string            `json:"name" doc:"the sensor, or the host's thermal zone"`
	Celsius float64           `json:"celsius"`
}

type Maintenance struct {
	Reason string    `json:"reason,omitempty"`
	By     string    `json:"by,omitempty" doc:"the admin who set it"`
	Since  time.Time `json:"since"`
}

type SetMaintenance struct {
	Slot    string `json:"slot,omitempty" doc:"one slot; empty holds or releases the whole provider"`
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason,omitempty" maxLength:"500"`
	By      string `json:"by,omitempty"`
}

// MaintenanceState is what a provider keeps of its maintenance holds.
type MaintenanceState struct {
	Provider *Maintenance           `json:"provider,omitempty"`
	Slots    map[string]Maintenance `json:"slots,omitempty"`
}

func (m *MaintenanceState) Set(req SetMaintenance, now time.Time) {
	hold := Maintenance{Reason: req.Reason, By: req.By, Since: now.UTC()}
	switch {
	case req.Slot == "" && req.Enabled:
		m.Provider = &hold
	case req.Slot == "":
		m.Provider = nil
	case req.Enabled:
		if m.Slots == nil {
			m.Slots = map[string]Maintenance{}
		}
		m.Slots[req.Slot] = hold
	default:
		delete(m.Slots, req.Slot)
	}
}

// Apply marks the held slots: a slot's own hold wins over the provider's,
// and a busy slot stays busy until its session ends.
func (m MaintenanceState) Apply(c *Capacity) {
	c.Maintenance = m.Provider
	for i := range c.Slots {
		s := &c.Slots[i]
		if hold, ok := m.Slots[s.ID]; ok {
			s.Maintenance = &hold
		} else {
			s.Maintenance = m.Provider
		}
		if s.Maintenance != nil && s.State != SlotBusy {
			s.State = SlotMaintenance
		}
	}
}

type Inventory struct {
	Maintenance *Maintenance      `json:"maintenance,omitempty" doc:"the whole provider is held for maintenance"`
	Host        *HostInfo         `json:"host,omitempty" doc:"the machine the provider runs on, when its devices hang off it (phones over USB)"`
	Devices     []InventoryDevice `json:"devices"`
}

type InventoryDevice struct {
	Slot    Slot        `json:"slot"`
	Session string      `json:"session,omitempty" doc:"the session running on it"`
	Device  *DeviceInfo `json:"device,omitempty" doc:"the Android device, when it can be asked between sessions (phones, fake devices)"`
	Host    *HostInfo   `json:"host,omitempty" doc:"the machine the slot is (emulator nodes)"`
	Error   string      `json:"error,omitempty" doc:"why some details are missing"`
}

type DeviceInfo struct {
	Manufacturer  string        `json:"manufacturer,omitempty"`
	Model         string        `json:"model,omitempty"`
	Device        string        `json:"device,omitempty" doc:"the product's code name"`
	Android       string        `json:"android,omitempty"`
	SDK           int           `json:"sdk,omitempty"`
	Build         string        `json:"build,omitempty"`
	SecurityPatch string        `json:"securityPatch,omitempty"`
	ABIs          []string      `json:"abis"`
	Cores         int           `json:"cores,omitempty"`
	MemoryTotal   int64         `json:"memoryTotal,omitempty"`
	StorageUsed   int64         `json:"storageUsed,omitempty" doc:"bytes used on /data"`
	StorageTotal  int64         `json:"storageTotal,omitempty"`
	Uptime        float64       `json:"uptime,omitempty" doc:"seconds since boot"`
	Battery       *Battery      `json:"battery,omitempty"`
	Thermal       []Temperature `json:"thermal"`
}

type Battery struct {
	Level   int     `json:"level" doc:"percent"`
	Status  string  `json:"status" enum:"unknown,charging,discharging,not-charging,full"`
	Health  string  `json:"health" enum:"unknown,good,overheat,dead,over-voltage,failure,cold"`
	Plugged string  `json:"plugged,omitempty" enum:"ac,usb,wireless,dock"`
	Celsius float64 `json:"celsius"`
	Voltage float64 `json:"voltage,omitempty" doc:"volts"`
}

type HostInfo struct {
	Hostname        string        `json:"hostname,omitempty"`
	OS              string        `json:"os,omitempty"`
	Kernel          string        `json:"kernel,omitempty"`
	Arch            string        `json:"arch,omitempty"`
	CPU             string        `json:"cpu,omitempty" doc:"the CPU model"`
	Cores           int           `json:"cores,omitempty"`
	MemoryTotal     int64         `json:"memoryTotal,omitempty"`
	MemoryAvailable int64         `json:"memoryAvailable,omitempty"`
	SwapTotal       int64         `json:"swapTotal,omitempty" doc:"bytes of swap, zram included"`
	SwapFree        int64         `json:"swapFree,omitempty"`
	Zram            int64         `json:"zram,omitempty" doc:"bytes of swapTotal on zram devices (compressed memory)"`
	Load1           float64       `json:"load1"`
	Load5           float64       `json:"load5"`
	Load15          float64       `json:"load15"`
	Uptime          float64       `json:"uptime,omitempty" doc:"seconds since boot"`
	Runtime         string        `json:"runtime,omitempty" doc:"the container runtime, for Kubernetes nodes"`
	Kubelet         string        `json:"kubelet,omitempty"`
	Conditions      []string      `json:"conditions" doc:"problems the node reports: NotReady, MemoryPressure, DiskPressure, PIDPressure, Unschedulable, …"`
	Thermal         []Temperature `json:"thermal" doc:"thermal zones and hwmon sensors"`
}

// UserScript is a Frida script with its parameter values, resolved by the
// api for one launch (decision #198).
type UserScript struct {
	Name   string         `json:"name"`
	Source string         `json:"source"`
	Params map[string]any `json:"params"`
}
