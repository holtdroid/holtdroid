package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/contract"
	"github.com/holtdroid/holtdroid/internal/source"
)

// Capabilities and endpoints of BrowserStack, Moon and Selenoid that
// Holtdroid takes as they are, so suites move by changing the hub URL
// (decision #212).

const (
	appAutomatePrefix = "/wd/app-automate"
	appScheme         = "bs://"
	customIDTag       = "customId"
)

var vendorCaps = []string{"bstack:options", "moon:options", "selenoid:options", "appium:app", "app"}

// vendorHints are vendor choices that only apply when a provider offers
// them: an unknown country or device leaves Holtdroid's default.
type vendorHints struct {
	country, android, device, app string
}

type bstackOptions struct {
	SessionName       string `json:"sessionName"`
	BuildName         string `json:"buildName"`
	Video             *bool  `json:"video"`
	Timezone          string `json:"timezone"`
	GPSLocation       string `json:"gpsLocation"`
	GeoLocation       string `json:"geoLocation"`
	OSVersion         string `json:"osVersion"`
	DeviceName        string `json:"deviceName"`
	DeviceOrientation string `json:"deviceOrientation"`
	NetworkLogs       any    `json:"networkLogs"`
}

type moonOptions struct {
	Name        string   `json:"name"`
	EnableVideo *bool    `json:"enableVideo"`
	TimeZone    string   `json:"timeZone"`
	Hosts       []string `json:"hosts"`
}

func vendorOption(caps map[string]any, key string, into any) error {
	v, ok := caps[key]
	if !ok {
		return nil
	}
	b, _ := json.Marshal(v)
	if err := json.Unmarshal(b, into); err != nil {
		return wdErr(http.StatusBadRequest, "invalid argument", "%s: %v", key, err)
	}
	return nil
}

// vendorOptions reads bstack:options, moon:options, selenoid:options and the
// Appium capabilities BrowserStack suites set into Holtdroid's options;
// holtdroid:options is decoded over them, so it wins.
func vendorOptions(caps map[string]any) (wdOptions, vendorHints, error) {
	var opts wdOptions
	var hints vendorHints
	if p, _ := caps["platformName"].(string); p != "" && !strings.EqualFold(p, "android") {
		return opts, hints, wdErr(http.StatusInternalServerError, "session not created", "platformName %q: Holtdroid runs Android", p)
	}
	var bs bstackOptions
	if err := vendorOption(caps, "bstack:options", &bs); err != nil {
		return opts, hints, err
	}
	var device contract.DeviceSettings
	deviceSet := false
	opts.Name = strings.Join(slices.DeleteFunc([]string{strings.TrimSpace(bs.BuildName), strings.TrimSpace(bs.SessionName)}, func(s string) bool { return s == "" }), " · ")
	opts.Record = bs.Video
	if tz := browserStackZone(bs.Timezone); tz != "" {
		device.TimeZone, deviceSet = &tz, true
	}
	if geo, ok := parseGeo(bs.GPSLocation); ok {
		device.Geo, deviceSet = &geo, true
	}
	if strings.EqualFold(bs.DeviceOrientation, "landscape") {
		device.Rotation, deviceSet = new(1), true
	}
	if on, _ := strconv.ParseBool(fmt.Sprint(bs.NetworkLogs)); on {
		opts.HTTPS = true
	}
	hints.country = strings.ToLower(strings.TrimSpace(bs.GeoLocation))
	hints.android = majorVersion(firstString(bs.OSVersion, caps["appium:platformVersion"], caps["platformVersion"]))
	hints.device = firstString(bs.DeviceName, caps["appium:deviceName"], caps["deviceName"])
	hints.app = firstString(caps["appium:app"], caps["app"])

	for _, key := range []string{"moon:options", "selenoid:options"} {
		var m moonOptions
		if err := vendorOption(caps, key, &m); err != nil {
			return opts, hints, err
		}
		if m.Name != "" {
			opts.Name = m.Name
		}
		if m.EnableVideo != nil {
			opts.Record = m.EnableVideo
		}
		if m.TimeZone != "" {
			device.TimeZone, deviceSet = new(m.TimeZone), true
		}
		rewrites, err := hostsRewrites(key, m.Hosts)
		if err != nil {
			return opts, hints, err
		}
		if len(rewrites) > 0 {
			opts.DNS = &contract.DNSSettings{TTLMode: contract.DNSTTLKeep, Rewrites: rewrites}
		}
	}
	if deviceSet {
		opts.Device = &device
	}
	return opts, hints, nil
}

func firstString(values ...any) string {
	for _, v := range values {
		if s, _ := v.(string); strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func majorVersion(v string) string {
	major, _, _ := strings.Cut(v, ".")
	return major
}

func parseGeo(raw string) (contract.GeoPoint, bool) {
	lat, lon, ok := strings.Cut(raw, ",")
	if !ok {
		return contract.GeoPoint{}, false
	}
	la, err1 := strconv.ParseFloat(strings.TrimSpace(lat), 64)
	lo, err2 := strconv.ParseFloat(strings.TrimSpace(lon), 64)
	if err1 != nil || err2 != nil || la < -90 || la > 90 || lo < -180 || lo > 180 {
		return contract.GeoPoint{}, false
	}
	return contract.GeoPoint{Latitude: la, Longitude: lo}, true
}

// browserStackZone turns BrowserStack's city names (New_York, Kolkata) into
// IANA zones; full IANA names pass as they are.
func browserStackZone(name string) string {
	name = strings.ReplaceAll(strings.TrimSpace(name), " ", "_")
	if name == "" {
		return ""
	}
	if strings.Contains(name, "/") || strings.EqualFold(name, "UTC") {
		return name
	}
	for _, area := range []string{"America", "Europe", "Asia", "Africa", "Australia", "Pacific", "Atlantic", "Indian"} {
		if _, err := time.LoadLocation(area + "/" + name); err == nil {
			return area + "/" + name
		}
	}
	return ""
}

// hostsRewrites turns Moon's and Selenoid's /etc/hosts lines (name:address)
// into DNS rewrites.
func hostsRewrites(key string, hosts []string) ([]contract.DNSRewrite, error) {
	var out []contract.DNSRewrite
	for _, h := range hosts {
		name, addr, ok := strings.Cut(h, ":")
		if ip := net.ParseIP(strings.TrimSpace(addr)); !ok || ip == nil || ip.To4() == nil || strings.TrimSpace(name) == "" {
			return nil, wdErr(http.StatusBadRequest, "invalid argument", "%s.hosts %q: want name:IPv4", key, h)
		}
		out = append(out, contract.DNSRewrite{Pattern: strings.TrimSpace(name), Kind: contract.DNSRewriteAddress, Addresses: []string{strings.TrimSpace(addr)}, TTL: 60, Enabled: true})
	}
	return out, nil
}

// applyVendorHints fills the location, Android version and screen the
// vendor capabilities asked for when a WebDriver provider offers them.
func (s *Server) applyVendorHints(ctx context.Context, opts *wdOptions, h vendorHints, providers []string) {
	var screens []contract.Display
	for _, name := range providers {
		caps, err := s.providers[name].Capabilities(ctx)
		if err != nil {
			continue
		}
		if opts.Location == "" && h.country != "" && slices.ContainsFunc(caps.Locations, func(l contract.Location) bool { return l.ID == h.country }) {
			opts.Location = h.country
		}
		if opts.Android == "" && h.android != "" && slices.Contains(caps.Versions, h.android) {
			opts.Android = h.android
		}
		screens = append(screens, caps.Screens...)
	}
	if opts.Screen == "" && h.device != "" {
		opts.Screen = screenFor(screens, h.device)
	}
}

// screenFor is the real device's screen whose model is the longest one
// named in device ("Samsung Galaxy S23 Ultra" takes Galaxy S23 Ultra over
// Galaxy S23), or none.
func screenFor(screens []contract.Display, device string) string {
	device = strings.ToLower(device)
	best, bestLen := "", 0
	for _, d := range screens {
		if d.Brand == "" {
			continue
		}
		names := []string{d.Label}
		for l := range strings.SplitSeq(d.Like, ",") {
			names = append(names, l)
		}
		for _, n := range names {
			n = strings.ToLower(strings.TrimSpace(n))
			if len(n) >= 4 && len(n) > bestLen && strings.Contains(device, n) {
				best, bestLen = d.ID, len(n)
			}
		}
	}
	return best
}

// vendorApp finds the upload an appium:app names: bs://<id> from
// app-automate/upload, a custom_id, or a shareable id (user/custom_id).
func (s *Server) vendorApp(ctx context.Context, ref string) (string, string, error) {
	name := s.cfg.UploadSource()
	if name == "" {
		return "", "", wdErr(http.StatusInternalServerError, "session not created", "appium:app needs uploads (uploads.enabled)")
	}
	if id, ok := strings.CutPrefix(ref, appScheme); ok {
		if _, _, err := s.visibleArtifact(ctx, name, id); err != nil {
			return "", "", wdErr(http.StatusInternalServerError, "session not created", "appium:app %q: no such upload", ref)
		}
		return name, id, nil
	}
	if strings.Contains(ref, "://") {
		return "", "", wdErr(http.StatusBadRequest, "invalid argument", "appium:app %q: upload the APK to %s/upload and pass its app_url", ref, appAutomatePrefix)
	}
	a, err := s.customApp(ctx, name, ref)
	if err != nil {
		return "", "", wdErr(http.StatusInternalServerError, "session not created", "appium:app %q: no upload with this custom_id", ref)
	}
	return name, encodeID(a.ID), nil
}

// customApp is the newest upload the caller can see with a custom_id, given
// alone or as owner/custom_id.
func (s *Server) customApp(ctx context.Context, name, ref string) (source.Artifact, error) {
	apps, err := s.customApps(ctx, name, ref)
	if err != nil || len(apps) == 0 {
		return source.Artifact{}, cmp.Or(err, fmt.Errorf("%w: %s", contract.ErrNotFound, ref))
	}
	return apps[0], nil
}

// customApps are the uploads the caller can see, newest first; only those
// with the custom_id (or owner/custom_id) when one is given.
func (s *Server) customApps(ctx context.Context, name, ref string) ([]source.Artifact, error) {
	src, err := s.source(name)
	if err != nil {
		return nil, err
	}
	items, err := src.List(ctx)
	if err != nil {
		return nil, err
	}
	who, _ := auth.FromContext(ctx)
	owner, custom := who.User, ref
	if u, c, ok := strings.Cut(ref, "/"); ok {
		owner, custom = u, c
	}
	items = slices.DeleteFunc(items, func(a source.Artifact) bool {
		if ref != "" && a.Meta.Tags[customIDTag] != custom {
			return true
		}
		return a.Meta.Owner != owner || !a.VisibleTo(who.User, who.Admin)
	})
	slices.SortStableFunc(items, func(a, b source.Artifact) int { return b.UploadedAt().Compare(a.UploadedAt()) })
	return items, nil
}

// appAutomateApp is an upload as BrowserStack's app-automate API lists it.
type appAutomateApp struct {
	AppName     string    `json:"app_name"`
	AppVersion  string    `json:"app_version,omitempty"`
	AppURL      string    `json:"app_url"`
	AppID       string    `json:"app_id"`
	UploadedAt  time.Time `json:"uploaded_at"`
	CustomID    string    `json:"custom_id,omitempty"`
	ShareableID string    `json:"shareable_id,omitempty"`
}

func (s *Server) appAutomateView(ctx context.Context, name string, a source.Artifact) appAutomateApp {
	v := appAutomateApp{AppName: a.FileName, AppURL: appScheme + encodeID(a.ID), AppID: encodeID(a.ID), UploadedAt: a.UploadedAt(), CustomID: a.Meta.Tags[customIDTag]}
	if v.CustomID != "" {
		v.ShareableID = a.Meta.Owner + "/" + v.CustomID
	}
	if e, ok := s.cache.Lookup(ctx, name, a.ID, a.Revision); ok {
		v.AppVersion = e.Meta.VersionName
	}
	return v
}

func writeAppAutomateError(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus(err))
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func (s *Server) registerAppAutomate(mux *http.ServeMux) {
	mux.HandleFunc("POST "+appAutomatePrefix+"/upload", s.appAutomateUpload)
	mux.HandleFunc("GET "+appAutomatePrefix+"/recent_apps", s.appAutomateRecent)
	mux.HandleFunc("GET "+appAutomatePrefix+"/recent_apps/{custom}", s.appAutomateRecent)
}

// appAutomateUpload takes BrowserStack's multipart upload (file, custom_id)
// and answers with its app_url.
func (s *Server) appAutomateUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeAppAutomateError(w, fmt.Errorf("%w: %w", contract.ErrInvalid, err))
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	file, header, err := r.FormFile("file")
	if err != nil {
		if r.FormValue("url") != "" {
			err = fmt.Errorf("%w: url isn't supported, send the APK as file", contract.ErrInvalid)
		} else {
			err = fmt.Errorf("%w: send the APK as the file field", contract.ErrInvalid)
		}
		writeAppAutomateError(w, err)
		return
	}
	defer file.Close()
	custom := strings.TrimSpace(r.FormValue("custom_id"))
	if len(custom) > 100 || strings.ContainsAny(custom, "/ ") {
		writeAppAutomateError(w, fmt.Errorf("%w: custom_id: up to 100 characters, no slashes or spaces", contract.ErrInvalid))
		return
	}
	meta := source.Meta{Visibility: source.Private, Temporary: true}
	if custom != "" {
		meta.Tags = map[string]string{customIDTag: custom}
	}
	name, a, err := s.storeUpload(r.Context(), file, header.Filename, header.Size, meta)
	if err != nil {
		writeAppAutomateError(w, err)
		return
	}
	v := s.appAutomateView(r.Context(), name, a)
	writeExtJSON(w, map[string]string{"app_url": v.AppURL, "custom_id": v.CustomID, "shareable_id": v.ShareableID})
}

// appAutomateRecent lists the caller's uploads, or those with a custom_id.
func (s *Server) appAutomateRecent(w http.ResponseWriter, r *http.Request) {
	name := s.cfg.UploadSource()
	if name == "" {
		writeAppAutomateError(w, errUploadsDisabled)
		return
	}
	items, err := s.customApps(r.Context(), name, r.PathValue("custom"))
	if err != nil {
		writeAppAutomateError(w, err)
		return
	}
	if len(items) == 0 {
		writeExtJSON(w, map[string]string{"message": "No results found"})
		return
	}
	out := make([]appAutomateApp, 0, min(len(items), 50))
	for _, a := range items[:min(len(items), 50)] {
		out = append(out, s.appAutomateView(r.Context(), name, a))
	}
	writeExtJSON(w, out)
}

const executorPrefix = "browserstack_executor:"

type executorCommand struct {
	Action    string `json:"action"`
	Arguments struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
		Data   string `json:"data"`
		Level  string `json:"level"`
	} `json:"arguments"`
}

// browserStackExecutor answers BrowserStack's executeScript commands that a
// test sends about itself: its status and annotations become recording
// markers. It reports false for every other script.
func (s *Server) browserStackExecutor(w http.ResponseWriter, r *http.Request, id wdID, rest string) bool {
	if r.Method != http.MethodPost || (rest != "execute/sync" && rest != "execute/async") {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		writeWDError(w, wdErr(http.StatusBadRequest, "invalid argument", "%v", err))
		return true
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var body struct {
		Script string `json:"script"`
	}
	_ = json.Unmarshal(raw, &body)
	script, ok := strings.CutPrefix(strings.TrimSpace(body.Script), executorPrefix)
	if !ok {
		return false
	}
	var cmd executorCommand
	if err := json.Unmarshal([]byte(script), &cmd); err != nil {
		writeWDError(w, wdErr(http.StatusBadRequest, "invalid argument", "browserstack_executor: %v", err))
		return true
	}
	switch cmd.Action {
	case "setSessionStatus":
		kind := map[string]string{"passed": "pass", "failed": "fail"}[strings.ToLower(cmd.Arguments.Status)]
		if kind == "" {
			writeWDError(w, wdErr(http.StatusBadRequest, "invalid argument", "setSessionStatus: status must be passed or failed"))
			return true
		}
		if _, err := s.addTestMarker(r.Context(), id, kind, cmp.Or(strings.TrimSpace(cmd.Arguments.Reason), cmd.Arguments.Status)); err != nil {
			writeWDError(w, wdErr(httpStatus(err), "unknown error", "%s", err.Error()))
			return true
		}
	case "annotate":
		if _, err := s.addTestMarker(r.Context(), id, "note", cmd.Arguments.Data); err != nil {
			writeWDError(w, wdErr(httpStatus(err), "unknown error", "%s", err.Error()))
			return true
		}
	case "getSessionDetails":
		details := map[string]any{
			"hashed_id":   id.String(),
			"status":      "running",
			"browser_url": strings.TrimRight(s.cfg.PublicURL, "/") + "/session/" + id.provider + "/" + id.id,
		}
		if c, err := s.agentClient(r.Context(), id.provider, id.id); err == nil {
			if rec, _, err := s.recordingLink(r.Context(), c, id.provider, id.id); err == nil && rec.ID != "" {
				details["video_url"], details["public_url"] = rec.URL, rec.Share
			}
		}
		b, _ := json.Marshal(details)
		writeWD(w, http.StatusOK, string(b))
		return true
	default:
		writeWDError(w, wdErr(http.StatusInternalServerError, "unsupported operation", "browserstack_executor action %q isn't supported; setSessionStatus, annotate and getSessionDetails are", cmd.Action))
		return true
	}
	writeWD(w, http.StatusOK, nil)
	return true
}
