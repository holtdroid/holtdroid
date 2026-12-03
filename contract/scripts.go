package contract

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/sse"
)

// LaunchScripts is what a launch resolved from the script library
// (decision #198, #202): the agent applies DNS first, then the traffic
// rules, then loads the Frida scripts into every app start, and runs
// automation lifecycle hooks/watchers.
type LaunchScripts struct {
	Frida      []UserScript       `json:"frida"`
	MITM       []MITMRule         `json:"mitm"`
	DNS        []DNSRewrite       `json:"dns"`
	Automation []AutomationScript `json:"automation,omitempty"`
}

type AutomationScript struct {
	Name   string         `json:"name" minLength:"1" maxLength:"100"`
	Source string         `json:"source" maxLength:"262144"`
	Params map[string]any `json:"params,omitempty"`
}

type AutomationState struct {
	Available      bool               `json:"available"`
	Running        bool               `json:"running"`
	Paused         bool               `json:"paused,omitempty"`
	Scripts        []AutomationScript `json:"scripts"`
	ActiveWatchers []string           `json:"activeWatchers,omitempty"`
}

type RunAutomation struct {
	Name     string         `json:"name" minLength:"1" maxLength:"100"`
	Source   string         `json:"source" maxLength:"262144"`
	Params   map[string]any `json:"params,omitempty"`
	Keep     bool           `json:"keep,omitempty" doc:"keep active across restarts and maintain registered watchers"`
	Restart  bool           `json:"restart,omitempty" doc:"restart the app before running onStart"`
	Watchers *bool          `json:"watchers,omitempty" doc:"optional override to start or pause watchers"`
}

type MITMAction string

const (
	MITMBlock    MITMAction = "block"
	MITMMock     MITMAction = "mock"
	MITMRedirect MITMAction = "redirect"
	MITMHeaders  MITMAction = "headers"
	MITMReplace  MITMAction = "replace"
	MITMDelay    MITMAction = "delay"
)

type MITMSide string

const (
	SideRequest  MITMSide = "request"
	SideResponse MITMSide = "response"
	SideSSE      MITMSide = "sse"
)

type MITMMatch struct {
	Host    string   `json:"host,omitempty" maxLength:"255" doc:"a host name, *.example.com for every name under it, or empty for any"`
	Path    string   `json:"path,omitempty" maxLength:"1024" doc:"a pattern on the path and query, * matching anything (also /): /api/*, */config.json; empty for any"`
	Methods []string `json:"methods,omitempty" maxItems:"10" doc:"GET, POST, …; empty for any"`
}

// MITMRule changes the device's traffic in the agent's proxy. HTTPS needs
// decryption; without it a block by host still refuses the tunnel.
type MITMRule struct {
	ID          string            `json:"id,omitempty" doc:"set by the agent, stable while the session runs"`
	Name        string            `json:"name,omitempty" maxLength:"100"`
	Script      string            `json:"script,omitempty" doc:"the library script it came from, by name"`
	Enabled     bool              `json:"enabled"`
	Match       MITMMatch         `json:"match,omitzero"`
	Action      MITMAction        `json:"action" enum:"block,mock,redirect,headers,replace,delay"`
	Status      int               `json:"status,omitempty" minimum:"0" maximum:"599" doc:"block (403 by default) and mock (200 by default)"`
	Body        string            `json:"body,omitempty" maxLength:"1048576" doc:"block and mock: the response body"`
	ContentType string            `json:"contentType,omitempty" maxLength:"200" doc:"mock: the Content-Type, text/plain by default"`
	To          string            `json:"to,omitempty" maxLength:"2048" doc:"redirect: scheme and host (and path, when given) that replace the request's, unseen by the app"`
	Side        MITMSide          `json:"side,omitempty" enum:"request,response,sse" doc:"headers, replace and delay: the request, the response, or each SSE event"`
	Set         map[string]string `json:"set,omitempty" doc:"headers: values to set"`
	Remove      []string          `json:"remove,omitempty" maxItems:"50" doc:"headers: names to remove"`
	Find        string            `json:"find,omitempty" maxLength:"4096" doc:"replace: the text (or regular expression) to find in the body or event"`
	Replace     string            `json:"replace,omitempty" maxLength:"1048576" doc:"replace: what it becomes; $1 refers to a group with regex"`
	Regex       bool              `json:"regex,omitempty"`
	DelayMs     int               `json:"delayMs,omitempty" minimum:"0" maximum:"60000" doc:"delay: milliseconds before the request goes out or the response comes back"`
}

type MITMRules struct {
	Rules []MITMRule `json:"rules"`
}

type RunScript struct {
	Name    string         `json:"name" minLength:"1" maxLength:"100"`
	Source  string         `json:"source" maxLength:"262144"`
	Params  map[string]any `json:"params,omitempty"`
	Restart bool           `json:"restart,omitempty" doc:"restart the app and load it from the start, with the session's other scripts; otherwise it is loaded into the running app now"`
	Keep    bool           `json:"keep,omitempty" doc:"also load it at every later app start of this session"`
}

type ScriptRun struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty" doc:"the syntax or runtime error the script threw while loading"`
}

type ScriptsState struct {
	Available bool         `json:"available" doc:"the app runs under Frida, so scripts can be loaded"`
	Running   bool         `json:"running" doc:"the app is running now"`
	Scripts   []UserScript `json:"scripts" doc:"what every app start of this session loads"`
}

// ScriptLog is one line a user script printed or an error it threw.
type ScriptLog struct {
	At      time.Time `json:"at"`
	Script  string    `json:"script"`
	Level   string    `json:"level" enum:"i,w,e"`
	Message string    `json:"message"`
}

type ScriptsAgent interface {
	Scripts(ctx context.Context) ScriptsState
	RunScript(ctx context.Context, in RunScript) (ScriptRun, error)
	SetScripts(ctx context.Context, in []UserScript) (ScriptsState, error)
	Automation(ctx context.Context) AutomationState
	SetAutomation(ctx context.Context, in []AutomationScript, paused *bool) (AutomationState, error)
	RunAutomation(ctx context.Context, in RunAutomation) (ScriptRun, error)
	ScriptLogs(ctx context.Context, limit int) ([]ScriptLog, error)
	WatchScriptLog(ctx context.Context, send func(ScriptLog) error) error
	MITMRules(ctx context.Context) MITMRules
	SetMITMRules(ctx context.Context, in MITMRules) (MITMRules, error)
}

type runScriptInput struct {
	Body RunScript
}

type setScriptsInput struct {
	Body struct {
		Scripts []UserScript `json:"scripts" maxItems:"20"`
	}
}

type setAutomationInput struct {
	Body struct {
		Scripts []AutomationScript `json:"scripts" maxItems:"20"`
		Paused  *bool              `json:"paused,omitempty"`
	}
}

type runAutomationInput struct {
	Body RunAutomation
}

type scriptLogsQuery struct {
	Limit int `query:"limit" minimum:"1" maximum:"500"`
}

type ScriptLogs struct {
	Lines []ScriptLog `json:"lines"`
}

type setMITMRulesInput struct {
	Body MITMRules
}

func registerScripts(api huma.API, a ScriptsAgent, tags []string) {
	huma.Register(api, huma.Operation{
		OperationID: "getScripts", Method: http.MethodGet, Path: "/v1/scripts", Tags: tags,
		Description: "The Frida scripts every app start of this session loads (decision #198).",
	}, func(ctx context.Context, _ *struct{}) (*body[ScriptsState], error) {
		return &body[ScriptsState]{a.Scripts(ctx)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setScripts", Method: http.MethodPut, Path: "/v1/scripts", Tags: tags,
		Description: "Replaces the scripts later app starts load; the running app keeps what it loaded.",
	}, func(ctx context.Context, in *setScriptsInput) (*body[ScriptsState], error) {
		s, err := a.SetScripts(ctx, in.Body.Scripts)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[ScriptsState]{s}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "runScript", Method: http.MethodPost, Path: "/v1/scripts/run", Tags: tags,
		Description: "Loads a script into the running app now, or restarts the app with it; answers whether it loaded and the error it threw. Its output follows on /v1/scripts/log.",
	}, func(ctx context.Context, in *runScriptInput) (*body[ScriptRun], error) {
		r, err := a.RunScript(ctx, in.Body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[ScriptRun]{r}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getAutomation", Method: http.MethodGet, Path: "/v1/scripts/automation", Tags: tags,
		Description: "The JS automation scripts and modal watchers active on this session.",
	}, func(ctx context.Context, _ *struct{}) (*body[AutomationState], error) {
		return &body[AutomationState]{a.Automation(ctx)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setAutomation", Method: http.MethodPut, Path: "/v1/scripts/automation", Tags: tags,
		Description: "Replaces the session's automation scripts and watchers immediately.",
	}, func(ctx context.Context, in *setAutomationInput) (*body[AutomationState], error) {
		s, err := a.SetAutomation(ctx, in.Body.Scripts, in.Body.Paused)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[AutomationState]{s}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "runAutomation", Method: http.MethodPost, Path: "/v1/scripts/automation/run", Tags: tags,
		Description: "Runs a JS automation script against the live device right away (and optionally keeps its lifecycle hooks & watchers active).",
	}, func(ctx context.Context, in *runAutomationInput) (*body[ScriptRun], error) {
		r, err := a.RunAutomation(ctx, in.Body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[ScriptRun]{r}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getScriptLogs", Method: http.MethodGet, Path: "/v1/scripts/logs", Tags: tags,
		Description: "Recent log lines and errors from Frida and automation scripts.",
	}, func(ctx context.Context, in *scriptLogsQuery) (*body[ScriptLogs], error) {
		lines, err := a.ScriptLogs(ctx, in.Limit)
		if err != nil {
			return nil, toHuma(err)
		}
		if lines == nil {
			lines = []ScriptLog{}
		}
		return &body[ScriptLogs]{ScriptLogs{Lines: lines}}, nil
	})

	sse.Register(api, huma.Operation{
		OperationID: "watchScriptLog", Method: http.MethodGet, Path: "/v1/scripts/log", Tags: tags,
		Description: "SSE, event: log with ScriptLog: first the last 500 lines, then every line the session's scripts print or throw.",
	}, map[string]any{"log": ScriptLog{}}, func(ctx context.Context, _ *struct{}, send sse.Sender) {
		_ = a.WatchScriptLog(ctx, func(l ScriptLog) error { return send.Data(l) })
	})

	huma.Register(api, huma.Operation{
		OperationID: "getMITMRules", Method: http.MethodGet, Path: "/v1/mitm/rules", Tags: tags,
		Description: "The traffic rules the agent's proxy applies now (decision #202).",
	}, func(ctx context.Context, _ *struct{}) (*body[MITMRules], error) {
		return &body[MITMRules]{a.MITMRules(ctx)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setMITMRules", Method: http.MethodPut, Path: "/v1/mitm/rules", Tags: tags,
		Description: "Replaces the traffic rules; new requests follow them at once. 400 for a rule that doesn't make sense (a bad regex, a redirect without a target).",
	}, func(ctx context.Context, in *setMITMRulesInput) (*body[MITMRules], error) {
		r, err := a.SetMITMRules(ctx, in.Body)
		if err != nil {
			return nil, toHuma(err)
		}
		return &body[MITMRules]{r}, nil
	})
}
