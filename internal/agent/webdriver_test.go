package agent

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/holtdroid/holtdroid/internal/contract"
)

func TestOpenCommand(t *testing.T) {
	got := openCommand("io.github.holtdroid.webview", contract.WebViewOpen{
		URL: "https://example.com/?q=it's", Preset: "unlocked", Settings: map[string]string{"userAgent": "desktop", "ssl": "ignore"},
	})
	want := `am start -W -n 'io.github.holtdroid.webview/.MainActivity' --es url 'https://example.com/?q=it'\''s' --es preset 'unlocked' --es 'ssl' 'ignore' --es 'userAgent' 'desktop'`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestWebViewVersion(t *testing.T) {
	for out, want := range map[string]string{
		"  Current WebView package (name, version): (com.android.webview, 133.0.6943.137)":     "133",
		"Current WebView package (name, version): (com.google.android.webview, 159.0.8154.33)": "159",
		"Current WebView package (name, version): (null)":                                      "",
	} {
		got := ""
		if m := webviewVersion.FindStringSubmatch(out); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", out, got, want)
		}
	}
}

func TestWebDriverAlias(t *testing.T) {
	var got []string
	chromedriver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		_, _ = w.Write([]byte(`{"value":null}`))
	}))
	t.Cleanup(chromedriver.Close)
	w := &WebDriver{log: slog.New(slog.DiscardHandler), addr: strings.TrimPrefix(chromedriver.URL, "http://"), alias: "first", session: "second"}
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/webdriver/session/first/url", http.StatusOK},
		{http.MethodPost, "/webdriver/session/first/element", http.StatusOK},
		{http.MethodGet, "/webdriver/session/second/url", http.StatusNotFound},
		{http.MethodGet, "/webdriver/session/firstx/url", http.StatusNotFound},
		{http.MethodDelete, "/webdriver/session/first", http.StatusOK},
		{http.MethodGet, "/webdriver/session/first/url", http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		w.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, rec.Code, c.want)
		}
	}
	if strings.Join(got, ",") != "GET /session/second/url,POST /session/second/element,DELETE /session/second" {
		t.Fatalf("chromedriver saw %v", got)
	}
}
