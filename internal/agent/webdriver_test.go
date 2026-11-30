package agent

import (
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
