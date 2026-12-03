package contract

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// AgentWebDriverPath prefixes chromedriver's own W3C routes on the agent
// (…/session/{id}/…) and the browser's DevTools WebSocket (…/cdp/{id});
// only the api's WebDriver gateway may reach them.
const AgentWebDriverPath = "/webdriver"

const webDriverStartTimeout = 5 * time.Minute

type WebDriverTarget string

const (
	WebDriverChrome  WebDriverTarget = "chrome"
	WebDriverWebView WebDriverTarget = "webview"
	WebDriverApp     WebDriverTarget = "app"
	WebDriverNative  WebDriverTarget = "native"
)

type WebDriverStart struct {
	Target          WebDriverTarget `json:"target,omitempty" enum:"chrome,webview,app,native" doc:"chrome: the app is the browser; webview, app: chromedriver attaches to the running app's WebView; native: UiAutomator2 drives the app's native UI; chrome when empty"`
	ChromedriverURL string          `json:"chromedriverUrl,omitempty" format:"uri" doc:"api-internal; {major} is replaced by the major version of the browser (chrome) or of the WebView provider (webview, app); unused for native"`
	Capabilities    map[string]any  `json:"capabilities" doc:"W3C alwaysMatch capabilities; the agent adds the device and package (goog:chromeOptions for chrome/webview/app, UiAutomator2 capabilities for native)"`
	Process         string          `json:"process,omitempty" maxLength:"200" doc:"the app's process with the WebView, the package when empty"`
	Open            *WebViewOpen    `json:"open,omitempty" doc:"webview only: the page Holtdroid WebView opens first, with a preset and settings"`
	Link            string          `json:"link,omitempty" maxLength:"4096" doc:"app and native: a deep link the agent opens in the app (am start -a VIEW -p) before attaching"`
}

// WebViewOpen is Holtdroid WebView's am start: a page, a preset and settings
// (docs: Tools → Holtdroid WebView → Control from adb).
type WebViewOpen struct {
	URL      string            `json:"url" maxLength:"4096"`
	Preset   string            `json:"preset,omitempty" maxLength:"100"`
	Settings map[string]string `json:"settings,omitempty" doc:"extras, each passed with --es; the app converts them to each setting's type"`
}

type WebDriverSession struct {
	SessionID    string         `json:"sessionId" doc:"chromedriver's session id"`
	Capabilities map[string]any `json:"capabilities"`
}

type webDriverStartInput struct {
	Body WebDriverStart
}

func registerWebDriver(api huma.API, a Agent, tags []string) {
	huma.Register(api, huma.Operation{
		OperationID: "startWebDriver", Method: http.MethodPost, Path: "/v1/webdriver", Tags: tags,
		Description: "Starts chromedriver for the app's major version, downloading it once, and opens a WebDriver session on the app. " +
			"One session per device: 423 while one is open. Commands then go to " + AgentWebDriverPath + "/session/{id}/…. " +
			"Called by the api; the proxy refuses it from browsers.",
	}, func(ctx context.Context, in *webDriverStartInput) (*body[WebDriverSession], error) {
		s, err := a.StartWebDriver(ctx, in.Body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[WebDriverSession]{s}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "stopWebDriver", Method: http.MethodDelete, Path: "/v1/webdriver", Tags: tags, DefaultStatus: http.StatusNoContent,
		Description: "Closes the WebDriver session, if any.",
	}, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		return nil, toHuma(a.StopWebDriver(ctx))
	})
	registerWebDriverApp(api, a, tags)
}

type webDriverAppInput struct {
	Action AppAction `path:"action" enum:"restart,reinstall,clear-data,clear-cache,clear-webview"`
}

func registerWebDriverApp(api huma.API, a Agent, tags []string) {
	huma.Register(api, huma.Operation{
		OperationID: "resetWebDriverApp", Method: http.MethodPost, Path: "/v1/webdriver/app/{action}", Tags: tags,
		Description: "Runs an app action (as POST /v1/app/{action}) and waits for it, then reattaches the open WebDriver session to the " +
			"restarted app under the same session id: chrome is started again by chromedriver, Holtdroid WebView opens its first page again, " +
			"an app's WebView is waited for. 400 without an open WebDriver session or, for clear-cache / clear-webview, without root.",
	}, func(ctx context.Context, in *webDriverAppInput) (*body[WebDriverSession], error) {
		s, err := a.ResetWebDriverApp(ctx, in.Action)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[WebDriverSession]{s}, nil
	})
}

func (a *AgentClient) ResetWebDriverApp(ctx context.Context, action AppAction) (WebDriverSession, error) {
	var s WebDriverSession
	err := a.c.withTimeout(webDriverStartTimeout).do(ctx, http.MethodPost, "/v1/webdriver/app/"+string(action), nil, &s)
	return s, err
}

func (a *AgentClient) StartWebDriver(ctx context.Context, in WebDriverStart) (WebDriverSession, error) {
	var s WebDriverSession
	err := a.c.withTimeout(webDriverStartTimeout).do(ctx, http.MethodPost, "/v1/webdriver", in, &s)
	return s, err
}

func (a *AgentClient) StopWebDriver(ctx context.Context) error {
	return a.c.do(ctx, http.MethodDelete, "/v1/webdriver", nil, nil)
}

func (a *AgentClient) UpdateDevice(ctx context.Context, in DeviceSettings) (DeviceState, error) {
	var d DeviceState
	err := a.c.do(ctx, http.MethodPatch, "/v1/device", in, &d)
	return d, err
}

func (a *AgentClient) SetDNS(ctx context.Context, in DNSSettings) (DNSState, error) {
	var d DNSState
	err := a.c.do(ctx, http.MethodPut, "/v1/dns", in, &d)
	return d, err
}

func (a *AgentClient) ConnectionsLog(ctx context.Context, since time.Time) (ConnectionsLog, error) {
	p := "/v1/connections/log"
	if !since.IsZero() {
		p += "?since=" + url.QueryEscape(since.UTC().Format(time.RFC3339Nano))
	}
	var l ConnectionsLog
	err := a.c.do(ctx, http.MethodGet, p, nil, &l)
	return l, err
}
