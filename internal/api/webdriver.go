package api

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httputil"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"golang.org/x/sync/singleflight"

	"github.com/holtdroid/holtdroid/agentproxy"
	"github.com/holtdroid/holtdroid/audit"
	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/source"
	"github.com/holtdroid/holtdroid/storage"
)

// WebDriverConfig turns on the W3C WebDriver gateway at /wd/hub
// (decision #196).
type WebDriverConfig struct {
	Enabled      bool
	StartTimeout time.Duration
	// Chromedriver is a JSON index in Chrome for Testing's
	// latest-versions-per-milestone-with-downloads format.
	Chromedriver string
	// ChromeSource is the source whose Chromium builds target chrome
	// launches, chosen by their milestone and channel tags.
	ChromeSource string
	// WebViewSource is the source with Holtdroid WebView releases for
	// target webview launches.
	WebViewSource string
}

func defaultWebDriverConfig() WebDriverConfig {
	return WebDriverConfig{
		StartTimeout:  5 * time.Minute,
		Chromedriver:  "https://googlechromelabs.github.io/chrome-for-testing/latest-versions-per-milestone-with-downloads.json",
		ChromeSource:  "chromium",
		WebViewSource: "github",
	}
}

const (
	wdPrefix         = "/wd/hub"
	chromedriverPath = "/internal/chromedriver/"
	maxDriverZip     = 64 << 20
)

var milestone = regexp.MustCompile(`^[0-9]{2,4}$`)

type wdError struct {
	status int
	code   string
	msg    string
}

func (e *wdError) Error() string { return e.msg }

func wdErr(status int, code, format string, args ...any) *wdError {
	return &wdError{status, code, fmt.Sprintf(format, args...)}
}

func writeWD(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"value": value})
}

func writeWDError(w http.ResponseWriter, err error) {
	var we *wdError
	if !errors.As(err, &we) {
		we = wdErr(http.StatusInternalServerError, "unknown error", "%s", err.Error())
	}
	writeWD(w, we.status, map[string]string{"error": we.code, "message": we.msg, "stacktrace": ""})
}

func (s *Server) registerWebDriver(mux *http.ServeMux) {
	mux.HandleFunc("GET "+wdPrefix+"/status", func(w http.ResponseWriter, _ *http.Request) {
		writeWD(w, http.StatusOK, map[string]any{"ready": true, "message": "Holtdroid WebDriver gateway"})
	})
	mux.HandleFunc("POST "+wdPrefix+"/session", s.newWebDriverSession)
	s.registerAppAutomate(mux)
	mux.HandleFunc(wdPrefix+"/session/{sid}", s.webDriverCommand)
	mux.HandleFunc(wdPrefix+"/session/{sid}/{rest...}", s.webDriverCommand)
	mux.HandleFunc(wdPrefix+"/", func(w http.ResponseWriter, r *http.Request) {
		writeWDError(w, wdErr(http.StatusNotFound, "unknown command", "%s %s is not a WebDriver command", r.Method, r.URL.Path))
	})
}

type wdOptions struct {
	Target   string                          `json:"target"`
	Build    string                          `json:"build"`
	Source   string                          `json:"source"`
	Artifact string                          `json:"artifact"`
	WebView  string                          `json:"webview"`
	URL      string                          `json:"url"`
	Preset   string                          `json:"preset"`
	Settings map[string]any                  `json:"webviewSettings"`
	Process  string                          `json:"process"`
	Provider string                          `json:"provider"`
	Android  string                          `json:"android"`
	Screen   string                          `json:"screen"`
	Location string                          `json:"location"`
	DarkMode *bool                           `json:"darkMode"`
	HTTPS    bool                            `json:"inspectHttps"`
	Record   *bool                           `json:"record"`
	Queue    *bool                           `json:"queue"`
	Name     string                          `json:"name"`
	Network  string                          `json:"network"`
	Region   *contract.NetworkRegionSettings `json:"region"`
	DNS      *contract.DNSSettings           `json:"dns"`
	Device   *contract.DeviceSettings        `json:"device"`
	Scripts  []ScriptChoice                  `json:"scripts"`
}

type wdID struct{ provider, id, driver string }

func (w wdID) String() string {
	return "hd-" + base64.RawURLEncoding.EncodeToString([]byte(w.provider+"/"+w.id+"/"+w.driver))
}

func parseWDID(raw string) (wdID, bool) {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(raw, "hd-"))
	if err != nil || !strings.HasPrefix(raw, "hd-") {
		return wdID{}, false
	}
	parts := strings.SplitN(string(b), "/", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return wdID{}, false
	}
	return wdID{parts[0], parts[1], parts[2]}, true
}

// requestedCapabilities merges alwaysMatch with the first firstMatch, which
// is all a gateway with one kind of browser needs.
func requestedCapabilities(body []byte) (map[string]any, error) {
	var in struct {
		Capabilities struct {
			AlwaysMatch map[string]any   `json:"alwaysMatch"`
			FirstMatch  []map[string]any `json:"firstMatch"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, wdErr(http.StatusBadRequest, "invalid argument", "the body is not W3C new session JSON: %v", err)
	}
	caps := maps.Clone(in.Capabilities.AlwaysMatch)
	if caps == nil {
		caps = map[string]any{}
	}
	if len(in.Capabilities.FirstMatch) > 0 {
		for k, v := range in.Capabilities.FirstMatch[0] {
			if _, ok := caps[k]; !ok {
				caps[k] = v
			}
		}
	}
	return caps, nil
}

func resolveWebDriverTarget(opts wdOptions, caps map[string]any) contract.WebDriverTarget {
	if opts.Target != "" {
		return contract.WebDriverTarget(opts.Target)
	}
	for _, k := range []string{"appium:automationName", "automationName"} {
		if auto, _ := caps[k].(string); strings.EqualFold(auto, "uiautomator2") {
			return contract.WebDriverNative
		}
	}
	return contract.WebDriverChrome
}

func (s *Server) newWebDriverSession(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeWDError(w, wdErr(http.StatusBadRequest, "invalid argument", "%v", err))
		return
	}
	caps, err := requestedCapabilities(raw)
	if err != nil {
		writeWDError(w, err)
		return
	}
	opts, hints, err := vendorOptions(caps)
	if err != nil {
		writeWDError(w, err)
		return
	}
	if o, ok := caps["holtdroid:options"]; ok {
		b, _ := json.Marshal(o)
		if err := json.Unmarshal(b, &opts); err != nil {
			writeWDError(w, wdErr(http.StatusBadRequest, "invalid argument", "holtdroid:options: %v", err))
			return
		}
	}
	delete(caps, "holtdroid:options")
	for _, k := range vendorCaps {
		delete(caps, k)
	}
	if hints.app != "" && opts.Source == "" && opts.Artifact == "" {
		if opts.Source, opts.Artifact, err = s.vendorApp(r.Context(), hints.app); err != nil {
			writeWDError(w, err)
			return
		}
		if opts.Target == "" {
			opts.Target = string(contract.WebDriverNative)
		}
	}
	target := resolveWebDriverTarget(opts, caps)
	if !slices.Contains([]contract.WebDriverTarget{contract.WebDriverChrome, contract.WebDriverWebView, contract.WebDriverApp, contract.WebDriverNative}, target) {
		writeWDError(w, wdErr(http.StatusBadRequest, "invalid argument", "holtdroid:options.target %q: chrome, webview, app or native", target))
		return
	}
	if name, _ := caps["browserName"].(string); name != "" {
		if target == contract.WebDriverNative {
			writeWDError(w, wdErr(http.StatusInternalServerError, "session not created", "browserName %q: native sessions drive an app, not a browser", name))
			return
		}
		if !strings.EqualFold(name, "chrome") {
			writeWDError(w, wdErr(http.StatusInternalServerError, "session not created", "browserName %q: Holtdroid runs chrome", name))
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.WebDriver.StartTimeout)
	defer cancel()
	who, _ := auth.FromContext(ctx)
	providers := s.webDriverProviders(ctx, opts.Provider)
	if len(providers) == 0 {
		writeWDError(w, wdErr(http.StatusInternalServerError, "session not created", "no provider runs WebDriver sessions"))
		return
	}
	s.applyVendorHints(ctx, &opts, hints, providers)
	var src, id string
	switch target {
	case contract.WebDriverChrome:
		src, id, err = s.chromeBuild(ctx, who, opts, providers)
	case contract.WebDriverWebView:
		src, id, err = s.webViewApp(ctx, who, opts)
	default:
		src, id, err = explicitArtifact(opts)
		if err == nil && src == "" {
			err = wdErr(http.StatusBadRequest, "invalid argument", "target %s needs holtdroid:options source and artifact", target)
		}
	}
	if err != nil {
		writeWDError(w, err)
		return
	}
	v, err := s.createSession(ctx, who, launchRequest{
		source: src, artifactID: encodeID(id), provider: opts.Provider, screen: opts.Screen, android: opts.Android, webview: opts.WebView,
		location: opts.Location, record: opts.Record, darkMode: opts.DarkMode, queue: opts.Queue == nil || *opts.Queue, client: "webdriver", name: opts.Name,
		providers: providers, scripts: opts.Scripts, inspectHTTPS: opts.HTTPS,
	})
	if err != nil {
		writeWDError(w, wdErr(http.StatusInternalServerError, "session not created", "%s", err.Error()))
		return
	}
	fail := func(err error) {
		_ = s.stopSession(context.WithoutCancel(ctx), v.Provider, v.ID)
		writeWDError(w, wdErr(http.StatusInternalServerError, "session not created", "%s", err.Error()))
	}
	if err := s.waitReady(ctx, v.Provider, v.ID); err != nil {
		fail(err)
		return
	}
	c, err := s.agentClient(ctx, v.Provider, v.ID)
	if err != nil {
		fail(err)
		return
	}
	if err := applyLaunchSettings(ctx, c, opts); err != nil {
		fail(err)
		return
	}
	start := contract.WebDriverStart{
		Target:          target,
		Capabilities:    caps,
		Process:         opts.Process,
		ChromedriverURL: s.rebase(v.Provider, strings.TrimRight(s.cfg.InternalURL, "/")+chromedriverPath+"{major}"),
	}
	if target == contract.WebDriverApp || target == contract.WebDriverNative {
		start.Link = opts.URL
	}
	if target == contract.WebDriverWebView {
		start.Open = &contract.WebViewOpen{URL: cmp.Or(opts.URL, "about:blank"), Preset: opts.Preset, Settings: map[string]string{}}
		for k, v := range opts.Settings {
			start.Open.Settings[k] = fmt.Sprint(v)
		}
	}
	ds, err := c.StartWebDriver(ctx, start)
	if err != nil {
		fail(err)
		return
	}
	out := maps.Clone(ds.Capabilities)
	if out == nil {
		out = map[string]any{}
	}
	if target != contract.WebDriverNative {
		if cdp, ok := s.cdpURL(ctx, who, wdID{v.Provider, v.ID, ds.SessionID}); ok {
			out["se:cdp"] = cdp
			if version, ok := ds.Capabilities["browserVersion"].(string); ok {
				out["se:cdpVersion"] = version
			}
		}
	}
	if opts.Name != "" {
		in := &sessionMarkerInput{Provider: v.Provider, ID: v.ID}
		in.Body.Label, in.Body.Icon = opts.Name[:min(len(opts.Name), 120)], "flag"
		ev := audit.Event{Action: audit.RecordingMarker, Provider: v.Provider, Session: v.ID}
		if _, err := s.addSessionMarker(ctx, in, &ev); err == nil {
			s.emit(ctx, ev)
		}
	}
	if rec, _, err := s.recordingLink(ctx, c, v.Provider, v.ID); err == nil && rec.ID != "" {
		out["holtdroid:recording"] = map[string]string{"id": rec.ID, "url": rec.URL}
	}
	out["holtdroid:session"] = map[string]string{
		"provider": v.Provider, "id": v.ID, "url": strings.TrimRight(s.cfg.PublicURL, "/") + "/session/" + v.Provider + "/" + v.ID,
	}
	writeWD(w, http.StatusOK, map[string]any{"sessionId": wdID{v.Provider, v.ID, ds.SessionID}.String(), "capabilities": out})
}

// chromeBuild picks the Chromium build a chrome session runs: the one named
// in the options, or the newest of ChromeSource matching build (a milestone,
// a channel tag such as stable, or latest; stable by default) that a
// provider can run.
// webDriverProviders are the providers, in order, whose agents run
// chromedriver; only the named one when given.
func (s *Server) webDriverProviders(ctx context.Context, only string) []string {
	var out []string
	for _, name := range s.provOrder {
		if only != "" && name != only {
			continue
		}
		if caps, err := s.providers[name].Capabilities(ctx); err == nil && caps.WebDriver {
			out = append(out, name)
		}
	}
	return out
}

// explicitArtifact is the build named in the options, or none.
func explicitArtifact(opts wdOptions) (string, string, error) {
	if opts.Source == "" && opts.Artifact == "" {
		return "", "", nil
	}
	if opts.Source == "" || opts.Artifact == "" {
		return "", "", wdErr(http.StatusBadRequest, "invalid argument", "holtdroid:options needs both source and artifact")
	}
	key, err := decodeID(opts.Artifact)
	if err != nil {
		key = opts.Artifact
	}
	return opts.Source, key, nil
}

var holtdroidWebView = regexp.MustCompile(`^holtdroid-webview-(\d+)\.(\d+)\.(\d+)\.apk$`)

// webViewApp picks the newest Holtdroid WebView release (the WebView build,
// not the GeckoView one) from WebViewSource, unless the options name one.
func (s *Server) webViewApp(ctx context.Context, who auth.Identity, opts wdOptions) (string, string, error) {
	if src, id, err := explicitArtifact(opts); err != nil || src != "" {
		return src, id, err
	}
	name := s.cfg.WebDriver.WebViewSource
	src, err := s.source(name)
	if err != nil {
		return "", "", wdErr(http.StatusInternalServerError, "session not created", "no source %q with Holtdroid WebView; set webdriver.webviewSource or pass source and artifact", name)
	}
	all, err := src.List(ctx)
	if err != nil {
		return "", "", wdErr(http.StatusInternalServerError, "session not created", "%s: %v", name, err)
	}
	var best string
	var bestVersion [3]int
	for _, a := range all {
		m := holtdroidWebView.FindStringSubmatch(path.Base(a.ID))
		if m == nil || !a.VisibleTo(who.User, who.Admin) {
			continue
		}
		var v [3]int
		for i := range v {
			v[i], _ = strconv.Atoi(m[i+1])
		}
		if best == "" || slices.Compare(v[:], bestVersion[:]) > 0 {
			best, bestVersion = a.ID, v
		}
	}
	if best == "" {
		return "", "", wdErr(http.StatusInternalServerError, "session not created", "no Holtdroid WebView release in %s", name)
	}
	return name, best, nil
}

func (s *Server) chromeBuild(ctx context.Context, who auth.Identity, opts wdOptions, names []string) (string, string, error) {
	if src, id, err := explicitArtifact(opts); err != nil || src != "" {
		return src, id, err
	}
	name := s.cfg.WebDriver.ChromeSource
	src, err := s.source(name)
	if err != nil {
		return "", "", wdErr(http.StatusInternalServerError, "session not created", "no source %q with Chromium builds; set webdriver.chromeSource or pass source and artifact", name)
	}
	all, err := src.List(ctx)
	if err != nil {
		return "", "", wdErr(http.StatusInternalServerError, "session not created", "%s: %v", name, err)
	}
	build := strings.ToLower(cmp.Or(opts.Build, "stable"))
	var deviceABIs []string
	for _, n := range names {
		if caps, err := s.providers[n].Capabilities(ctx); err == nil {
			deviceABIs = append(deviceABIs, caps.ABIs...)
		}
	}
	rank := func(abis string) int {
		best := len(deviceABIs)
		for abi := range strings.SplitSeq(abis, ",") {
			if i := slices.Index(deviceABIs, strings.TrimSpace(abi)); i >= 0 && i < best {
				best = i
			}
		}
		return best
	}
	var best *source.Artifact
	bestMilestone, bestRank := 0, 0
	for i, a := range all {
		tags := a.Meta.Tags
		m, _ := strconv.Atoi(tags["milestone"])
		switch {
		case !a.VisibleTo(who.User, who.Admin), m == 0:
			continue
		case build == "latest":
		case milestone.MatchString(build):
			if tags["milestone"] != build {
				continue
			}
		case tags["channel"] != build:
			continue
		}
		r := 0
		if abis := tags["abis"]; abis != "" {
			if r = rank(abis); r == len(deviceABIs) {
				continue
			}
		}
		better := best == nil || m > bestMilestone ||
			(m == bestMilestone && (r < bestRank || (r == bestRank && a.UploadedAt().After(best.UploadedAt()))))
		if better {
			best, bestMilestone, bestRank = &all[i], m, r
		}
	}
	if best == nil {
		return "", "", wdErr(http.StatusInternalServerError, "session not created", "no Chromium build in %s matches %q", name, build)
	}
	return name, best.ID, nil
}

func (s *Server) waitReady(ctx context.Context, provider, id string) error {
	p, err := s.provider(provider)
	if err != nil {
		return err
	}
	for {
		sess, err := p.Get(ctx, id)
		if err != nil {
			return err
		}
		switch sess.State {
		case contract.StateReady:
			return nil
		case contract.StateFailed, contract.StateStopping:
			return fmt.Errorf("the device %s: %s", sess.State, sess.Reason)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the device was not ready within webdriver.startTimeout (%s)", s.cfg.WebDriver.StartTimeout)
		case <-time.After(time.Second):
		}
	}
}

// applyLaunchSettings sets the network conditions, region, device settings
// and DNS rewrites asked for at launch, before the browser opens a page.
func applyLaunchSettings(ctx context.Context, c *contract.AgentClient, opts wdOptions) error {
	var settings contract.DeviceSettings
	if opts.Device != nil {
		settings = *opts.Device
	}
	if opts.Network != "" {
		settings.NetworkProfile = new(contract.NetworkProfile(opts.Network))
	}
	if opts.Region != nil {
		settings.NetworkRegion = opts.Region
	}
	if opts.Device != nil || opts.Network != "" || opts.Region != nil {
		if _, err := c.UpdateDevice(ctx, settings); err != nil {
			return fmt.Errorf("holtdroid:options device settings: %w", err)
		}
	}
	if opts.DNS != nil {
		if _, err := c.SetDNS(ctx, *opts.DNS); err != nil {
			return fmt.Errorf("holtdroid:options.dns: %w", err)
		}
	}
	return nil
}

// markerKinds give test markers their icons in the recording player.
var markerKinds = map[string]string{"": "", "start": "flag", "pass": "check", "fail": "bug", "skip": "alert", "end": "pin", "note": "star"}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// addTestMarker pins a marker of a kind from markerKinds on the session's
// recording.
func (s *Server) addTestMarker(ctx context.Context, id wdID, kind, label string) (SessionMarker, error) {
	return s.addMarker(ctx, id, label, markerKinds[kind])
}

func (s *Server) addMarker(ctx context.Context, id wdID, label, icon string) (SessionMarker, error) {
	in := &sessionMarkerInput{Provider: id.provider, ID: id.id}
	in.Body.Label, in.Body.Icon = truncateRunes(label, 120), icon
	ev := audit.Event{Action: audit.RecordingMarker, Provider: id.provider, Session: id.id}
	m, err := s.addSessionMarker(ctx, in, &ev)
	s.emitResult(ctx, ev, err)
	return m, err
}

// WebDriverMarker is a pinned marker with links that open the recording at
// it: the portal's page and, once the recording is shared, the public one.
type WebDriverMarker struct {
	SessionMarker
	URL   string `json:"url"`
	Share string `json:"share,omitempty"`
}

func markerHash(m RecordingMarker) string {
	return "#t=" + strconv.FormatFloat(float64(m.T)/1000, 'f', 1, 64) + "&marker=" + m.ID
}

func (s *Server) markerLinks(ctx context.Context, id wdID, m SessionMarker) WebDriverMarker {
	base := strings.TrimRight(s.cfg.PublicURL, "/")
	v := WebDriverMarker{SessionMarker: m, URL: base + "/recordings/" + m.Recording + markerHash(m.Marker)}
	if _, sess, err := s.ownedSession(ctx, id.provider, id.id); err == nil {
		if e, err := s.recordingEntry(ctx, recordingRef{userDir(sess.Owner), m.Recording}); err == nil && e.share != "" {
			v.Share = base + "/r/" + e.share + markerHash(m.Marker)
		}
	}
	return v
}

// WebDriverRecording is the recording of a WebDriver session: the portal's
// page for it (signed in) and, once shared, a public link.
type WebDriverRecording struct {
	Active bool   `json:"active"`
	ID     string `json:"id,omitempty"`
	URL    string `json:"url,omitempty"`
	Share  string `json:"share,omitempty"`
}

func (s *Server) recordingLink(ctx context.Context, c *contract.AgentClient, provider, id string) (WebDriverRecording, *recordingEntry, error) {
	if s.recordings == nil {
		return WebDriverRecording{}, nil, errRecordingsDisabled
	}
	_, sess, err := s.ownedSession(ctx, provider, id)
	if err != nil {
		return WebDriverRecording{}, nil, err
	}
	st, err := c.Recording(ctx)
	if err != nil || st.ID == "" {
		return WebDriverRecording{}, nil, err
	}
	e, err := s.recordingEntry(ctx, recordingRef{userDir(sess.Owner), st.ID})
	if err != nil {
		return WebDriverRecording{}, nil, err
	}
	v := WebDriverRecording{Active: st.Active, ID: st.ID, URL: strings.TrimRight(s.cfg.PublicURL, "/") + "/recordings/" + st.ID}
	if e.share != "" {
		v.Share = strings.TrimRight(s.cfg.PublicURL, "/") + "/r/" + e.share
	}
	return v, e, nil
}

// webDriverRecording answers GET with the session's recording and POST
// {"share": true} with a public link to it.
func (s *Server) webDriverRecording(w http.ResponseWriter, r *http.Request, id wdID) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "recording takes GET, POST")
		return
	}
	c, err := s.agentClient(r.Context(), id.provider, id.id)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "device agent unavailable: "+err.Error())
		return
	}
	v, e, err := s.recordingLink(r.Context(), c, id.provider, id.id)
	if err == nil && r.Method == http.MethodPost {
		var body struct {
			Share bool `json:"share"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&body)
		switch {
		case e == nil:
			err = fmt.Errorf("%w: nothing is being recorded", contract.ErrInvalid)
		case body.Share:
			if err = s.shareRecording(r.Context(), e); err == nil {
				v.Share = strings.TrimRight(s.cfg.PublicURL, "/") + "/r/" + e.share
			}
		}
	}
	if err != nil {
		writeJSONError(w, httpStatus(err), err.Error())
		return
	}
	writeExtJSON(w, v)
}

type wdExtension struct {
	path    string
	methods []string
}

// wdExtensions are the Agent API routes a WebDriver client reaches under
// /wd/hub/session/{sid}/holtdroid/…, as plain JSON.
var wdExtensions = map[string]wdExtension{
	"network":          {"/v1/network", []string{http.MethodGet}},
	"network/location": {"/v1/network/location", []string{http.MethodPut}},
	"device":           {"/v1/device", []string{http.MethodGet, http.MethodPatch}},
	"dns":              {"/v1/dns", []string{http.MethodGet, http.MethodPut}},
	"dns/flush":        {"/v1/dns/flush", []string{http.MethodPost}},
	"dns/log":          {"/v1/dns/log", []string{http.MethodGet}},
	"screenshot":       {"/v1/device/screenshot", []string{http.MethodGet}},
	"ui":               {"/v1/device/ui", []string{http.MethodGet}},
	"clipboard":        {"/v1/clipboard", []string{http.MethodGet, http.MethodPost}},
}

func httpStatus(err error) int {
	if se, ok := errors.AsType[huma.StatusError](httpError(err)); ok {
		return se.GetStatus()
	}
	return http.StatusInternalServerError
}

// writeExtJSON writes an extension's answer; links keep their & as is, so
// a client can take them out of the JSON without a JSON parser.
func writeExtJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": status, "detail": msg})
}

// webDriverExtension serves /wd/hub/session/{sid}/holtdroid/{name}: the
// session's network, DNS, connections and device, for tests that check
// what the app did or change conditions mid-test.
func (s *Server) webDriverExtension(w http.ResponseWriter, r *http.Request, id wdID, p contract.Provider, name string) {
	key := sessionKey{id.provider, id.id}
	switch name {
	case "markers":
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "POST a marker")
			return
		}
		var body struct {
			Label string `json:"label"`
			Icon  string `json:"icon"`
			Kind  string `json:"kind"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&body); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		icon, ok := markerKinds[body.Kind]
		if !ok {
			writeJSONError(w, http.StatusBadRequest, "kind must be start, pass, fail, skip, end or note")
			return
		}
		m, err := s.addMarker(r.Context(), id, body.Label, cmp.Or(body.Icon, icon))
		if err != nil {
			writeJSONError(w, httpStatus(err), err.Error())
			return
		}
		writeExtJSON(w, s.markerLinks(r.Context(), id, m))
		return
	case "recording":
		s.webDriverRecording(w, r, id)
		return
	case "app/restart", "app/clear-data", "app/clear-cache", "app/clear-webview", "app/reinstall":
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "POST an app action")
			return
		}
		action := contract.AppAction(strings.TrimPrefix(name, "app/"))
		c, err := s.agentClient(r.Context(), id.provider, id.id)
		if err == nil {
			_, err = c.ResetWebDriverApp(r.Context(), action)
		}
		if err != nil {
			writeJSONError(w, httpStatus(err), err.Error())
			return
		}
		writeExtJSON(w, map[string]string{"action": string(action)})
		return
	case "connections":
		if r.Method != http.MethodGet {
			writeJSONError(w, http.StatusMethodNotAllowed, "GET the connections")
			return
		}
		s.webDriverConnections(w, r, id)
		return
	}
	ext, ok := wdExtensions[name]
	if !ok {
		writeJSONError(w, http.StatusNotFound, "no such Holtdroid extension: "+name)
		return
	}
	if !slices.Contains(ext.methods, r.Method) {
		writeJSONError(w, http.StatusMethodNotAllowed, name+" takes "+strings.Join(ext.methods, ", "))
		return
	}
	target, err := s.agents.get(r.Context(), key, p)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "device agent unavailable: "+err.Error())
		return
	}
	ev := s.proxyAudit(r, ext.path)
	if ev != nil {
		ev.Provider, ev.Session = id.provider, id.id
	}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path, pr.Out.URL.RawPath = agentproxy.Join(target.Path, ext.path), ""
			pr.Out.Header.Del("Authorization")
		},
		Transport: s.agentTransport,
		ModifyResponse: func(resp *http.Response) error {
			if ev != nil {
				s.emitResult(r.Context(), *ev, statusError(resp))
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			if ev != nil {
				s.emitResult(r.Context(), *ev, err)
			}
			s.agents.forget(key)
			writeJSONError(w, http.StatusBadGateway, "device agent unavailable")
		},
	}
	rp.ServeHTTP(w, r)
}

// WebDriverConnections is the device's connections with where their
// servers are, as the Routes tab shows them.
type WebDriverConnections struct {
	Items     []contract.Connection `json:"items"`
	Database  string                `json:"database,omitempty"`
	Addresses []contract.IPInfo     `json:"addresses"`
}

func (s *Server) webDriverConnections(w http.ResponseWriter, r *http.Request, id wdID) {
	var since time.Time
	if raw := r.URL.Query().Get("since"); raw != "" {
		t, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "since: "+err.Error())
			return
		}
		since = t
	}
	c, err := s.agentClient(r.Context(), id.provider, id.id)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "device agent unavailable: "+err.Error())
		return
	}
	l, err := c.ConnectionsLog(r.Context(), since)
	if err != nil {
		writeJSONError(w, httpStatus(err), err.Error())
		return
	}
	var addrs []string
	for _, conn := range l.Items {
		if conn.Address != "" && !slices.Contains(addrs, conn.Address) {
			addrs = append(addrs, conn.Address)
		}
	}
	info := s.ipInfo(addrs)
	writeExtJSON(w, WebDriverConnections{Items: l.Items, Database: info.Database, Addresses: info.Addresses})
}

func (s *Server) webDriverCommand(w http.ResponseWriter, r *http.Request) {
	id, ok := parseWDID(r.PathValue("sid"))
	if !ok {
		writeWDError(w, wdErr(http.StatusNotFound, "invalid session id", "unknown session %q", r.PathValue("sid")))
		return
	}
	p, _, err := s.ownedSession(r.Context(), id.provider, id.id)
	switch {
	case errors.Is(err, errForbidden):
		writeWDError(w, wdErr(http.StatusNotFound, "invalid session id", "the session belongs to someone else"))
		return
	case err != nil:
		writeWDError(w, wdErr(http.StatusNotFound, "invalid session id", "the device is gone: %v", err))
		return
	}
	key := sessionKey{id.provider, id.id}
	s.activity.Mark(key)
	rest := r.PathValue("rest")
	if name, ok := strings.CutPrefix(rest, "holtdroid/"); ok {
		s.webDriverExtension(w, r, id, p, name)
		return
	}
	if s.browserStackExecutor(w, r, id, rest) {
		return
	}
	if rest == "" && r.Method == http.MethodDelete {
		if c, err := s.agentClient(r.Context(), id.provider, id.id); err == nil {
			_ = c.StopWebDriver(r.Context())
		}
		if err := s.stopSession(r.Context(), id.provider, id.id); err != nil {
			writeWDError(w, err)
			return
		}
		writeWD(w, http.StatusOK, nil)
		return
	}
	target, err := s.agents.get(r.Context(), key, p)
	if err != nil {
		writeWDError(w, wdErr(http.StatusNotFound, "invalid session id", "the device agent is unavailable: %v", err))
		return
	}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			out := contract.AgentWebDriverPath + "/session/" + id.driver
			if rest != "" {
				out += "/" + rest
			}
			pr.Out.URL.Path, pr.Out.URL.RawPath = agentproxy.Join(target.Path, out), ""
			pr.Out.Header.Del("Authorization")
		},
		Transport: s.agentTransport,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			s.agents.forget(key)
			writeWDError(w, wdErr(http.StatusInternalServerError, "unknown error", "device agent unavailable: %v", err))
		},
	}
	rp.ServeHTTP(w, r)
}

type chromedrivers struct {
	sf singleflight.Group
}

// serveChromedriver hands agents chromedriver-linux64.zip for a milestone,
// fetched once from the index into the api's storage.
func (s *Server) serveChromedriver(w http.ResponseWriter, r *http.Request) {
	major := r.PathValue("major")
	if !milestone.MatchString(major) {
		http.NotFound(w, r)
		return
	}
	key := "chromedriver/" + major + ".zip"
	rc, size, err := s.store.Get(r.Context(), key)
	if errors.Is(err, storage.ErrNotExist) {
		_, err, _ = s.drivers.sf.Do(major, func() (any, error) { return nil, s.fetchChromedriver(r.Context(), major, key) })
		if err == nil {
			rc, size, err = s.store.Get(r.Context(), key)
		}
	}
	if errors.Is(err, contract.ErrNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		s.log.Warn("chromedriver", "milestone", major, "err", err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	_, _ = io.Copy(w, rc)
}

type cftDownload struct {
	Platform string `json:"platform"`
	URL      string `json:"url"`
}

func (s *Server) fetchChromedriver(ctx context.Context, major, key string) error {
	ctx = context.WithoutCancel(ctx)
	var index struct {
		Milestones map[string]struct {
			Version   string `json:"version"`
			Downloads struct {
				Chromedriver []cftDownload `json:"chromedriver"`
			} `json:"downloads"`
		} `json:"milestones"`
	}
	if err := s.getJSON(ctx, s.cfg.WebDriver.Chromedriver, &index); err != nil {
		return fmt.Errorf("chromedriver index: %w", err)
	}
	m, ok := index.Milestones[major]
	i := slices.IndexFunc(m.Downloads.Chromedriver, func(d cftDownload) bool { return d.Platform == "linux64" })
	if !ok || i < 0 {
		return fmt.Errorf("%w: no chromedriver for Chromium %s in %s", contract.ErrNotFound, major, s.cfg.WebDriver.Chromedriver)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.Downloads.Chromedriver[i].URL, nil)
	if err != nil {
		return err
	}
	resp, err := s.webdriverHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("chromedriver %s: %s", m.Version, resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxDriverZip+1))
	if err != nil {
		return err
	}
	if len(raw) > maxDriverZip {
		return fmt.Errorf("chromedriver %s: larger than %d bytes", m.Version, maxDriverZip)
	}
	s.log.Info("chromedriver cached", "milestone", major, "version", m.Version)
	return s.store.Put(ctx, key, bytes.NewReader(raw), int64(len(raw)))
}

func (s *Server) getJSON(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := s.webdriverHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}

type cdpGrant struct {
	Provider string `json:"p"`
	Session  string `json:"s"`
	Driver   string `json:"d"`
	User     string `json:"u"`
	Admin    bool   `json:"a,omitempty"`
	Expires  int64  `json:"e"`
}

// cdpURL is se:cdp: Selenium connects to it on its own, without the hub's
// credentials, so the URL carries a grant signed with a key derived from
// auth.sessionKey, valid as long as the session may live.
func (s *Server) cdpURL(ctx context.Context, who auth.Identity, id wdID) (string, bool) {
	key, ok := s.auth.DataKey("webdriver-cdp")
	if !ok {
		return "", false
	}
	raw, _ := json.Marshal(cdpGrant{
		Provider: id.provider, Session: id.id, Driver: id.driver, User: who.User, Admin: who.Admin,
		Expires: s.now().Add(s.limits(ctx, who.User).MaxSessionTTL).Unix(),
	})
	payload := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payload))
	base := strings.TrimRight(s.cfg.PublicURL, "/")
	base = strings.Replace(strings.Replace(base, "https://", "wss://", 1), "http://", "ws://", 1)
	return base + "/wd/cdp/" + payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), true
}

func (s *Server) cdpGrant(token string) (cdpGrant, bool) {
	key, ok := s.auth.DataKey("webdriver-cdp")
	payload, sig, found := strings.Cut(token, ".")
	if !ok || !found {
		return cdpGrant{}, false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payload))
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, mac.Sum(nil)) {
		return cdpGrant{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	var g cdpGrant
	if err != nil || json.Unmarshal(raw, &g) != nil || s.now().Unix() >= g.Expires {
		return cdpGrant{}, false
	}
	return g, true
}

// serveWebDriverCDP connects se:cdp to the browser's DevTools through the
// session's agent.
func (s *Server) serveWebDriverCDP(w http.ResponseWriter, r *http.Request) {
	g, ok := s.cdpGrant(strings.TrimPrefix(r.URL.Path, "/wd/cdp/"))
	if !ok {
		http.Error(w, "invalid or expired DevTools link", http.StatusUnauthorized)
		return
	}
	p, err := s.provider(g.Provider)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	sess, err := p.Get(r.Context(), g.Session)
	if err != nil || (sess.Owner != g.User && !g.Admin) {
		http.NotFound(w, r)
		return
	}
	key := sessionKey{g.Provider, g.Session}
	target, err := s.agents.get(r.Context(), key, p)
	if err != nil {
		http.Error(w, "device agent unavailable", http.StatusBadGateway)
		return
	}
	s.activity.Mark(key)
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path, pr.Out.URL.RawPath = agentproxy.Join(target.Path, contract.AgentWebDriverPath+"/cdp/"+g.Driver), ""
			pr.Out.URL.RawQuery = ""
		},
		FlushInterval: -1,
		Transport:     s.agentTransport,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			s.agents.forget(key)
			http.Error(w, "device agent unavailable", http.StatusBadGateway)
		},
	}
	rp.ServeHTTP(w, r)
}
