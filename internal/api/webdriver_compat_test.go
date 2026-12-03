package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/internal/contract"
)

func TestVendorOptions(t *testing.T) {
	for _, tc := range []struct {
		name  string
		caps  map[string]any
		check func(wdOptions, vendorHints) bool
		err   string
	}{
		{
			name: "bstack",
			caps: map[string]any{
				"platformName": "android", "appium:app": "bs://abc",
				"bstack:options": map[string]any{
					"buildName": "nightly", "sessionName": "login", "video": false, "timezone": "New_York", "gpsLocation": "52.23,21.01",
					"geoLocation": "PL", "osVersion": "14.0", "deviceName": "Samsung Galaxy S23", "deviceOrientation": "landscape", "networkLogs": "true",
				},
			},
			check: func(o wdOptions, h vendorHints) bool {
				return o.Name == "nightly · login" && o.Record != nil && !*o.Record && o.HTTPS && o.Device != nil &&
					*o.Device.TimeZone == "America/New_York" && o.Device.Geo.Latitude == 52.23 && *o.Device.Rotation == 1 &&
					h == vendorHints{country: "pl", android: "14", device: "Samsung Galaxy S23", app: "bs://abc"}
			},
		},
		{
			name: "appium caps",
			caps: map[string]any{"appium:platformVersion": "13", "appium:deviceName": "Pixel 6", "bstack:options": map[string]any{"timezone": "Europe/Berlin"}},
			check: func(o wdOptions, h vendorHints) bool {
				return *o.Device.TimeZone == "Europe/Berlin" && h.android == "13" && h.device == "Pixel 6" && o.Name == ""
			},
		},
		{
			name: "moon",
			caps: map[string]any{"moon:options": map[string]any{"name": "cart", "enableVideo": true, "timeZone": "Asia/Tokyo", "hosts": []string{"api.example.com:10.0.0.5"}}},
			check: func(o wdOptions, _ vendorHints) bool {
				return o.Name == "cart" && *o.Record && *o.Device.TimeZone == "Asia/Tokyo" && len(o.DNS.Rewrites) == 1 &&
					o.DNS.Rewrites[0].Pattern == "api.example.com" && o.DNS.Rewrites[0].Addresses[0] == "10.0.0.5"
			},
		},
		{
			name:  "selenoid",
			caps:  map[string]any{"selenoid:options": map[string]any{"name": "search"}},
			check: func(o wdOptions, _ vendorHints) bool { return o.Name == "search" && o.Device == nil && o.DNS == nil },
		},
		{name: "unknown zone", caps: map[string]any{"bstack:options": map[string]any{"timezone": "Atlantis"}}, check: func(o wdOptions, _ vendorHints) bool { return o.Device == nil }},
		{name: "ios", caps: map[string]any{"platformName": "iOS"}, err: "Holtdroid runs Android"},
		{name: "bad hosts", caps: map[string]any{"selenoid:options": map[string]any{"hosts": []string{"api.example.com"}}}, err: "name:IPv4"},
		{name: "bad bstack", caps: map[string]any{"bstack:options": "nope"}, err: "bstack:options"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, hints, err := vendorOptions(tc.caps)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil || !tc.check(opts, hints) {
				t.Fatalf("opts = %+v, hints = %+v, err %v", opts, hints, err)
			}
		})
	}
}

func TestScreenFor(t *testing.T) {
	screens := []contract.Display{
		{ID: "classic", Label: "Classic 16:9", Like: "Galaxy S5"},
		{ID: "pixel-6", Brand: "Google", Label: "Pixel 6"},
		{ID: "pixel-6a", Brand: "Google", Label: "Pixel 6a"},
		{ID: "s23", Brand: "Samsung", Label: "Galaxy S23", Like: "Galaxy S23 FE"},
		{ID: "s23u", Brand: "Samsung", Label: "Galaxy S23 Ultra"},
	}
	for device, want := range map[string]string{
		"Google Pixel 6a": "pixel-6a", "Google Pixel 6": "pixel-6", "Samsung Galaxy S23 Ultra": "s23u", "Samsung Galaxy S23 FE": "s23",
		"Galaxy S5": "", "iPhone 15": "",
	} {
		if got := screenFor(screens, device); got != want {
			t.Errorf("%s = %q, want %q", device, got, want)
		}
	}
}

func (h *harness) appAutomateUpload(user, name string, content []byte, fields map[string]string) *httptest.ResponseRecorder {
	h.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if content != nil {
		part, _ := w.CreateFormFile("file", name)
		_, _ = part.Write(content)
	}
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	_ = w.Close()
	r := httptest.NewRequest(http.MethodPost, appAutomatePrefix+"/upload", &buf)
	r.Header.Set("Content-Type", w.FormDataContentType())
	r.Header.Set("Remote-User", user)
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, r)
	return rec
}

func TestWebDriverBrowserStack(t *testing.T) {
	h := newWebDriverHarness(t, "", func(c *Config) {
		c.Recordings.Enabled, c.Recordings.MinDuration = true, 0
		c.PublicURL = "https://android.example.com"
	})
	apk, err := os.ReadFile("../apk/testdata/helloworld.apk")
	if err != nil {
		t.Fatal(err)
	}

	if rec := h.appAutomateUpload("ada", "app.apk", nil, map[string]string{"url": "https://example.com/app.apk"}); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "url isn't supported") {
		t.Fatalf("upload by url: %d %s", rec.Code, rec.Body)
	}
	if rec := h.appAutomateUpload("ada", "app.apk", []byte("nope"), nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("not an APK: %d %s", rec.Code, rec.Body)
	}
	if rec := h.appAutomateUpload("ada", "app.apk", apk, map[string]string{"custom_id": "a/b"}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("custom_id with a slash: %d %s", rec.Code, rec.Body)
	}
	rec := h.appAutomateUpload("ada", "shop.apk", apk, map[string]string{"custom_id": "ShopApp"})
	if rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	up := decode[map[string]string](t, rec)
	if !strings.HasPrefix(up["app_url"], "bs://") || up["custom_id"] != "ShopApp" || up["shareable_id"] != "ada/ShopApp" {
		t.Fatalf("upload = %v", up)
	}
	h.clock.Advance(time.Minute)
	newer := decode[map[string]string](t, h.appAutomateUpload("ada", "shop-2.apk", apk, map[string]string{"custom_id": "ShopApp"}))

	recent := decode[[]appAutomateApp](t, h.do(http.MethodGet, appAutomatePrefix+"/recent_apps/ShopApp", "ada", "", nil))
	if len(recent) != 2 || recent[0].AppURL != newer["app_url"] || recent[0].AppName != "shop-2.apk" || recent[0].AppVersion == "" {
		t.Fatalf("recent apps = %+v", recent)
	}
	if got := h.do(http.MethodGet, appAutomatePrefix+"/recent_apps/ShopApp", "bob", "", nil).Body.String(); !strings.Contains(got, "No results found") {
		t.Fatalf("someone else's apps: %s", got)
	}

	newSession := func(user string, caps map[string]any) (*httptest.ResponseRecorder, wdID) {
		rec := h.do(http.MethodPost, "/wd/hub/session", user, "", map[string]any{"capabilities": map[string]any{"alwaysMatch": caps}})
		var v struct{ Value struct{ SessionID string } }
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		id, _ := parseWDID(v.Value.SessionID)
		return rec, id
	}
	if rec, _ := newSession("bob", map[string]any{"appium:app": up["app_url"]}); rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "no such upload") {
		t.Fatalf("someone else's app: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := newSession("ada", map[string]any{"appium:app": "https://example.com/app.apk"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("app by url: %d %s", rec.Code, rec.Body)
	}

	rec, id := newSession("ada", map[string]any{
		"platformName": "Android", "appium:app": "ShopApp", "appium:platformVersion": "14",
		"bstack:options": map[string]any{"sessionName": "checkout", "geoLocation": "DE", "osVersion": "14.0", "timezone": "Kolkata"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("custom_id session: %d %s", rec.Code, rec.Body)
	}
	sess, _ := h.provider.Get(context.Background(), id.id)
	start, _ := h.provider.LastWebDriverStart(id.id)
	if start.Target != contract.WebDriverNative || !strings.Contains(sess.ArtifactRef, "shop-2.apk") || sess.Location != "de" || start.Capabilities["bstack:options"] != nil || start.Capabilities["appium:app"] != nil {
		t.Fatalf("session %+v, start %+v", sess, start)
	}
	if dev := decode[contract.DeviceState](t, h.do(http.MethodGet, "/wd/hub/session/"+id.String()+"/holtdroid/device", "ada", "", nil)); dev.TimeZone != "Asia/Kolkata" {
		t.Fatalf("time zone = %q", dev.TimeZone)
	}

	exec := func(script string) *httptest.ResponseRecorder {
		return h.do(http.MethodPost, "/wd/hub/session/"+id.String()+"/execute/sync", "ada", "", map[string]any{"script": script, "args": []any{}})
	}
	time.Sleep(300 * time.Millisecond)
	for _, script := range []string{
		`browserstack_executor: {"action": "annotate", "arguments": {"data": "cart filled", "level": "info"}}`,
		`browserstack_executor: {"action": "setSessionStatus", "arguments": {"status": "failed", "reason": "total is wrong"}}`,
	} {
		if rec := exec(script); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", script, rec.Code, rec.Body)
		}
	}
	details := decode[struct{ Value string }](t, exec(`browserstack_executor: {"action": "getSessionDetails"}`)).Value
	if !strings.Contains(details, `"browser_url":"https://android.example.com/session/fake/`) || !strings.Contains(details, `"video_url":"https://android.example.com/recordings/`) {
		t.Fatalf("session details = %s", details)
	}
	if rec := exec(`browserstack_executor: {"action": "setSessionStatus", "arguments": {"status": "maybe"}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad status: %d %s", rec.Code, rec.Body)
	}
	if rec := exec(`browserstack_executor: {"action": "fileUpload"}`); rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "unsupported operation") {
		t.Fatalf("unknown action: %d %s", rec.Code, rec.Body)
	}
	var markers []string
	for _, e := range h.events(id.id) {
		if strings.HasPrefix(e, "recording.marker|ok") {
			markers = append(markers, e)
		}
	}
	if len(markers) != 3 {
		t.Fatalf("marker events = %v", h.events(id.id))
	}
	rec2 := h.do(http.MethodGet, "/wd/hub/session/"+id.String()+"/holtdroid/recording", "ada", "", nil)
	recID := decode[WebDriverRecording](t, rec2).ID
	detail := decode[RecordingDetail](t, h.do(http.MethodGet, "/api/v1/recordings/"+recID, "ada", "", nil))
	var icons []string
	for _, m := range detail.Markers {
		icons = append(icons, m.Icon+":"+m.Label)
	}
	if strings.Join(icons, ",") != "flag:checkout,star:cart filled,bug:total is wrong" {
		t.Fatalf("markers = %v", icons)
	}

	rec, id = newSession("ada", map[string]any{"appium:app": newer["app_url"], "moon:options": map[string]any{"name": "moon run"}, "holtdroid:options": map[string]any{"name": "explicit"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("bs:// session: %d %s", rec.Code, rec.Body)
	}
	if ev := h.events(id.id); len(ev) == 0 || !strings.Contains(ev[0], "shop-2.apk") {
		t.Fatalf("events = %v", ev)
	}
}
