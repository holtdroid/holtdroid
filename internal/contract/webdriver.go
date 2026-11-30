package contract

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// AgentWebDriverPath prefixes chromedriver's own W3C routes on the agent
// (…/session/{id}/…) and the browser's DevTools WebSocket (…/cdp/{id});
// only the api's WebDriver gateway may reach them.
const AgentWebDriverPath = "/webdriver"

const webDriverStartTimeout = 5 * time.Minute

type WebDriverStart struct {
	ChromedriverURL string         `json:"chromedriverUrl" format:"uri" doc:"api-internal; {major} is replaced by the major version of the app under test"`
	Capabilities    map[string]any `json:"capabilities" doc:"W3C alwaysMatch capabilities; the agent adds the device and the package to goog:chromeOptions"`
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
}

func (a *AgentClient) StartWebDriver(ctx context.Context, in WebDriverStart) (WebDriverSession, error) {
	var s WebDriverSession
	err := a.c.withTimeout(webDriverStartTimeout).do(ctx, http.MethodPost, "/v1/webdriver", in, &s)
	return s, err
}

func (a *AgentClient) StopWebDriver(ctx context.Context) error {
	return a.c.do(ctx, http.MethodDelete, "/v1/webdriver", nil, nil)
}
