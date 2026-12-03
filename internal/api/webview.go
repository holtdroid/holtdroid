package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/holtdroid/internal/contract"
	"github.com/holtdroid/holtdroid/internal/rules"
	"github.com/holtdroid/holtdroid/internal/source"
	"github.com/holtdroid/holtdroid/internal/storage"
)

// WebViewConfig points at the WebView catalog: com.android.webview builds
// from holtdroid-webview-sync and, tagged with their package, builds of
// other WebView providers such as com.google.android.webview. Sidecar tags
// carry the version, milestone, channels, SDK levels and DevTools frontend.
type WebViewConfig struct {
	Storage storage.Config
	// Catalogs are more catalogs listed next to Storage, one per job that
	// fills one, since each job prunes its own prefix.
	Catalogs []storage.Config
	// DefaultPackage is the kind of WebView a launch starts on, when the
	// catalog has builds of it.
	DefaultPackage string
	BuiltIn        bool
}

type WebViewCatalogView struct {
	DefaultPackage string        `json:"defaultPackage" doc:"the kind of WebView a launch starts on, when the catalog has builds of it"`
	BuiltIn        bool          `json:"builtIn" doc:"a launch may keep the device's built-in WebView; when false, a device that takes catalog builds starts on one"`
	Items          []WebViewView `json:"items"`
}

type WebViewView struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Version   string    `json:"version"`
	Milestone int       `json:"milestone"`
	Package   string    `json:"package" doc:"the WebView provider: com.android.webview (Chromium builds) or com.google.android.webview (Google's, with proprietary codecs)"`
	Channels  []string  `json:"channels" doc:"Android release channels this milestone is on now: stable, beta, dev, canary"`
	MinSDK    int       `json:"minSdk" doc:"the oldest Android API level it works on: the APK's minSdk, or the catalog's requiresSdk when that is higher"`
	MaxSDK    int       `json:"maxSdk,omitempty" doc:"the newest Android API level it installs on; empty when there is no limit"`
	ABIs      []string  `json:"abis" doc:"the ABIs it has native code for, from the sidecar's abis tag; empty when the catalog doesn't say"`
	Released  time.Time `json:"released"`
	Size      int64     `json:"size"`
}

type webviewCatalog struct {
	srcs []*source.Source
}

func newWebViewCatalog(ctx context.Context, cfg WebViewConfig, s *Server) (*webviewCatalog, error) {
	var srcs []*source.Source
	for i, c := range append([]storage.Config{cfg.Storage}, cfg.Catalogs...) {
		if c.Type == "" {
			continue
		}
		store, err := storage.New(ctx, c, s.secrets)
		if err != nil {
			if i == 0 {
				return nil, fmt.Errorf("webview.storage: %w", err)
			}
			return nil, fmt.Errorf("webview.catalogs[%d]: %w", i-1, err)
		}
		srcs = append(srcs, source.New(store, true, rules.Rules{}))
	}
	if len(srcs) == 0 {
		return nil, nil
	}
	return &webviewCatalog{srcs: srcs}, nil
}

// webviewKey prefixes the keys of every catalog but the first with its
// index, so the first one's IDs stay as they were.
func webviewKey(i int, key string) string {
	if i == 0 {
		return key
	}
	return strconv.Itoa(i) + ":" + key
}

type webviewBuild struct {
	view     WebViewView
	frontend string
}

const (
	chromiumWebView = "com.android.webview"
	googleWebView   = "com.google.android.webview"
)

func webviewOf(id string, a source.Artifact) (webviewBuild, bool) {
	t := a.Meta.Tags
	version := t["version"]
	if version == "" {
		return webviewBuild{}, false
	}
	milestone, _ := strconv.Atoi(t["milestone"])
	minSDK, _ := strconv.Atoi(t["minSdk"])
	requires, _ := strconv.Atoi(t["requiresSdk"])
	channels, abis := tagList(t["channel"]), tagList(t["abis"])
	target, _ := strconv.Atoi(t["targetSdk"])
	if target > 0 && target < minWebViewTarget {
		return webviewBuild{}, false
	}
	return webviewBuild{
		view: WebViewView{
			ID: id, Title: cmp.Or(a.Meta.Title, "WebView "+version), Version: version, Milestone: milestone,
			Package:  cmp.Or(t["package"], chromiumWebView),
			Channels: channels, MinSDK: max(minSDK, requires), MaxSDK: maxSDKOf(abis, target), ABIs: abis, Released: a.UploadedAt(), Size: a.Size,
		},
		frontend: t["frontend"],
	}, true
}

// minWebViewTarget is the lowest targetSdk any Android version here accepts
// from a WebView. Below it, the update installs and the device is left
// without a WebView.
const minWebViewTarget = 31

// maxSDKOf limits a build with only 32-bit libraries, which Android 15 and
// later refuse as a multiArch APK, and one that targets Android 12, which
// Android 13 and later reject as a WebView provider.
func maxSDKOf(abis []string, target int) int {
	switch {
	case target > 0 && target < 33:
		return 32
	case len(abis) == 0 || slices.ContainsFunc(abis, is64Bit):
		return 0
	}
	return 34
}

func is64Bit(abi string) bool { return strings.Contains(abi, "64") }

// forcedABI names the ABI of a build with libraries for one 64-bit ABI only.
func forcedABI(abis []string) string {
	if len(abis) == 1 && is64Bit(abis[0]) {
		return abis[0]
	}
	return ""
}

func tagList(tag string) []string {
	out := []string{}
	for v := range strings.SplitSeq(tag, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (c *webviewCatalog) list(ctx context.Context) ([]WebViewView, error) {
	out := []WebViewView{}
	if c == nil {
		return out, nil
	}
	for i, src := range c.srcs {
		items, err := src.List(ctx)
		if err != nil {
			return nil, err
		}
		for _, a := range items {
			if b, ok := webviewOf(encodeID(webviewKey(i, a.ID)), a); ok {
				out = append(out, b.view)
			}
		}
	}
	slices.SortFunc(out, func(a, b WebViewView) int {
		return cmp.Or(cmp.Compare(b.Milestone, a.Milestone), strings.Compare(b.Version, a.Version))
	})
	return out, nil
}

func (c *webviewCatalog) get(ctx context.Context, id string) (*source.Source, string, webviewBuild, error) {
	if c == nil {
		return nil, "", webviewBuild{}, fmt.Errorf("%w: no WebView catalog is configured", contract.ErrInvalid)
	}
	key, err := decodeID(id)
	if err != nil || !utf8.ValidString(key) || strings.ContainsFunc(key, isControlRune) {
		return nil, "", webviewBuild{}, fmt.Errorf("%w: WebView %q", contract.ErrNotFound, id)
	}
	src := c.srcs[0]
	if n, rest, ok := strings.Cut(key, ":"); ok {
		if i, err := strconv.Atoi(n); err == nil && i > 0 && i < len(c.srcs) {
			src, key = c.srcs[i], rest
		}
	}
	a, err := src.Get(ctx, key)
	if err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			return nil, "", webviewBuild{}, fmt.Errorf("%w: WebView %q", contract.ErrNotFound, id)
		}
		return nil, "", webviewBuild{}, fmt.Errorf("WebView %q: %w", id, err)
	}
	b, ok := webviewOf(id, a)
	if !ok {
		return nil, "", webviewBuild{}, fmt.Errorf("%w: WebView %q", contract.ErrNotFound, id)
	}
	return src, key, b, nil
}

func isControlRune(r rune) bool { return r < 0x20 || r == 0x7f }

// apiLevels are the Android versions virtual devices offer.
var apiLevels = map[string]int{"11": 30, "12": 31, "13": 33, "14": 34, "15": 35, "16": 36}

// webviewFor resolves a launch's WebView choice (by catalog ID, release channel
// like "stable"/"beta", milestone, or version) and keeps only the providers
// that can install it.
func (s *Server) webviewFor(ctx context.Context, id, android string, candidates []string) (*contract.WebViewInstall, []string, error) {
	if id == "" {
		if s.cfg.WebView.BuiltIn || s.webviews == nil {
			return nil, candidates, nil
		}
		if w, able, err := s.webviewFor(ctx, "stable", android, candidates); err == nil {
			return w, able, nil
		}
		return nil, candidates, nil
	}
	_, _, b, err := s.webviews.get(ctx, id)
	if errors.Is(err, contract.ErrNotFound) {
		b, err = s.resolveWebViewAlias(ctx, id, android, candidates)
	}
	if err != nil {
		return nil, nil, err
	}
	if err := checkWebViewSDK(b.view, android); err != nil {
		return nil, nil, err
	}
	var able []string
	for _, name := range candidates {
		if caps, err := s.providers[name].Capabilities(ctx); err == nil && takesWebView(caps, b.view) {
			able = append(able, name)
		}
	}
	if len(able) == 0 {
		return nil, nil, fmt.Errorf("%w: no provider here can install %s %s (%s)", contract.ErrInvalid, b.view.Title, b.view.Version, b.view.Package)
	}
	return &contract.WebViewInstall{
		URL:      strings.TrimRight(s.cfg.InternalURL, "/") + "/internal/webview/" + b.view.ID,
		Version:  b.view.Version,
		Package:  b.view.Package,
		Frontend: validFrontend(b.frontend),
		ABI:      forcedABI(b.view.ABIs),
	}, able, nil
}

func checkWebViewSDK(v WebViewView, android string) error {
	level, ok := apiLevels[android]
	if !ok {
		return nil
	}
	if v.MinSDK > level {
		return fmt.Errorf("%w: %s needs Android API level %d, Android %s is %d", contract.ErrInvalid, v.Title, v.MinSDK, android, level)
	}
	if v.MaxSDK > 0 && level > v.MaxSDK {
		return fmt.Errorf("%w: %s %s doesn't install on Android %s: the newest it takes is API level %d", contract.ErrInvalid, v.Title, v.Version, android, v.MaxSDK)
	}
	return nil
}

func (s *Server) resolveWebViewAlias(ctx context.Context, query, android string, candidates []string) (webviewBuild, error) {
	items, err := s.webviews.list(ctx)
	if err != nil {
		return webviewBuild{}, fmt.Errorf("WebView %q: %w", query, err)
	}
	var compatible, compatibleFallback, anyMatch []WebViewView
	for _, v := range items {
		if !matchesWebViewAlias(v, query) {
			continue
		}
		anyMatch = append(anyMatch, v)
		if checkWebViewSDK(v, android) != nil {
			continue
		}
		for _, name := range candidates {
			if caps, cerr := s.providers[name].Capabilities(ctx); cerr == nil && takesWebView(caps, v) {
				if s.cfg.WebView.DefaultPackage != "" && v.Package == s.cfg.WebView.DefaultPackage {
					compatible = append(compatible, v)
				} else {
					compatibleFallback = append(compatibleFallback, v)
				}
				break
			}
		}
	}
	for _, list := range [][]WebViewView{compatible, compatibleFallback, anyMatch} {
		if len(list) > 0 {
			_, _, b, gerr := s.webviews.get(ctx, list[0].ID)
			return b, gerr
		}
	}
	return webviewBuild{}, fmt.Errorf("%w: WebView %q not found (%s)", contract.ErrNotFound, query, formatAvailableWebViews(items))
}

func matchesWebViewAlias(v WebViewView, q string) bool {
	q = strings.TrimSpace(q)
	if q == "" {
		return false
	}
	if strings.EqualFold(v.Version, q) || strconv.Itoa(v.Milestone) == q {
		return true
	}
	return slices.ContainsFunc(v.Channels, func(ch string) bool { return strings.EqualFold(ch, q) })
}

func formatAvailableWebViews(items []WebViewView) string {
	if len(items) == 0 {
		return "no WebViews in catalog"
	}
	channels := []string{}
	seenCh := map[string]bool{}
	var builds []string
	for _, v := range items {
		for _, ch := range v.Channels {
			if !seenCh[ch] {
				seenCh[ch] = true
				channels = append(channels, ch)
			}
		}
		if len(builds) < 6 {
			builds = append(builds, fmt.Sprintf("%s (%s)", v.ID, v.Version))
		}
	}
	var parts []string
	if len(channels) > 0 {
		parts = append(parts, "channels: "+strings.Join(channels, ", "))
	}
	parts = append(parts, "ids: "+strings.Join(builds, ", "))
	if len(items) > 6 {
		parts = append(parts, fmt.Sprintf("+%d more", len(items)-6))
	}
	return strings.Join(parts, "; ")
}

// takesWebView: a WebView has to be one of the provider's WebView packages
// and run natively there, since WebView crashes under ARM translation.
func takesWebView(caps contract.Capabilities, w WebViewView) bool {
	return caps.WebView && (len(caps.WebViewPackages) == 0 || slices.Contains(caps.WebViewPackages, w.Package)) && runsNatively(caps.ABIs, w.ABIs)
}

func abiFamily(abi string) string {
	switch {
	case strings.HasPrefix(abi, "x86"):
		return "x86"
	case strings.HasPrefix(abi, "arm"):
		return "arm"
	}
	return abi
}

// runsNatively: one of the APK's ABIs is the device's, of the same family as
// its preferred (first) one.
func runsNatively(device, apk []string) bool {
	if len(apk) == 0 || len(device) == 0 {
		return true
	}
	own := abiFamily(device[0])
	return slices.ContainsFunc(apk, func(abi string) bool { return slices.Contains(device, abi) && abiFamily(abi) == own })
}

func validFrontend(rev string) string {
	if len(rev) != 40 || strings.Trim(rev, "0123456789abcdef") != "" {
		return ""
	}
	return rev
}

func (s *Server) serveInternalWebView(w http.ResponseWriter, r *http.Request) {
	src, key, _, err := s.webviews.get(r.Context(), r.PathValue("id"))
	if err != nil {
		code := http.StatusNotFound
		if !errors.Is(err, contract.ErrNotFound) && !errors.Is(err, contract.ErrInvalid) {
			code = http.StatusBadGateway
		}
		http.Error(w, err.Error(), code)
		return
	}
	rc, size, err := src.Open(r.Context(), key)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	_, _ = io.Copy(w, rc)
}
