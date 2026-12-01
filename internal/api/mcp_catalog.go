package api

import (
	"fmt"
	"sort"
	"strings"
)

type mcpActionSpec struct {
	Name         string
	Tool         string // "inspect" | "act"
	Group        string
	NeedsSession bool
	Summary      string
	Params       string
	Example      string
}

var mcpCatalog = []mcpActionSpec{
	// Builds & apps
	{
		Name: "builds.list", Tool: "inspect", Group: "builds",
		Summary: "List APK builds filtered by query, package or source.",
		Params:  "{query?, package?, source?, limit?=10}",
		Example: `{"action":"builds.list","params":{"query":"chrome","limit":10}}`,
	},
	{
		Name: "apps.list", Tool: "inspect", Group: "builds",
		Summary: "List apps grouped by package with build counts and descriptions.",
		Params:  "{query?, limit?=20}",
		Example: `{"action":"apps.list","params":{"query":"webview"}}`,
	},
	{
		Name: "providers.list", Tool: "inspect", Group: "sessions",
		Summary: "List configured providers, free slots, Android versions, screens and VPN locations.",
		Params:  "{}",
		Example: `{"action":"providers.list"}`,
	},
	// Sessions
	{
		Name: "sessions.list", Tool: "inspect", Group: "sessions",
		Summary: "List active sessions with handles, owners, states and locations.",
		Params:  "{mineOnly?:bool}",
		Example: `{"action":"sessions.list","params":{"mineOnly":true}}`,
	},
	{
		Name: "sessions.status", Tool: "inspect", Group: "sessions", NeedsSession: true,
		Summary: "Detailed status of one session (state, appRunning, idle/TTL deadlines, WebView targets, recording link).",
		Params:  "{}",
		Example: `{"action":"sessions.status","session":"emulator/abc123"}`,
	},
	{
		Name: "scripts.list", Tool: "inspect", Group: "scripts",
		Summary: "List saved Frida scripts, traffic rules and DNS rewrites in the library (plus running session scripts when session is passed).",
		Params:  "{kind?:frida|mitm|dns, query?}",
		Example: `{"action":"scripts.list","params":{"kind":"frida"}}`,
	},
	{
		Name: "sessions.launch", Tool: "act", Group: "sessions",
		Summary: "Launch a build on a device; waits for ready by default and optionally snapshots the screen tree.",
		Params:  "{source, artifactId} OR {build:\"source/id\"|query} + {provider?, slot?, android?, screen?, location?, webview?, inspectHttps?, darkMode?, record?, saveAppData?, scripts?:[], wait?=true, timeoutSec?=120, observe?:none|tree}",
		Example: `{"action":"sessions.launch","params":{"build":"local/app.apk","inspectHttps":true,"wait":true}}`,
	},
	{
		Name: "sessions.install", Tool: "act", Group: "sessions", NeedsSession: true,
		Summary: "Install another build of the same package into a running session.",
		Params:  "{source, artifactId, keepData?=true}",
		Example: `{"action":"sessions.install","session":"emulator/abc123","params":{"source":"uploads","artifactId":"...","keepData":true}}`,
	},
	{
		Name: "sessions.extend", Tool: "act", Group: "sessions", NeedsSession: true,
		Summary: "Reset the session's idle timer.",
		Params:  "{}",
		Example: `{"action":"sessions.extend","session":"emulator/abc123"}`,
	},
	{
		Name: "sessions.stop", Tool: "act", Group: "sessions", NeedsSession: true,
		Summary: "Stop a session and release its device slot.",
		Params:  "{}",
		Example: `{"action":"sessions.stop","session":"emulator/abc123"}`,
	},
	// Native UI & App lifecycle (wired in Step 4)
	{
		Name: "ui.tree", Tool: "inspect", Group: "ui", NeedsSession: true,
		Summary: "Compact native accessibility tree with element refs (e1..eN) and focused package/activity.",
		Params:  "{find?, maxNodes?=150}",
		Example: `{"action":"ui.tree","session":"emulator/abc123","params":{"find":"Sign in"}}`,
	},
	{
		Name: "ui.shot", Tool: "inspect", Group: "ui", NeedsSession: true,
		Summary: "Downscaled JPEG screenshot with pixel scale factor (use only when ui.tree lacks visual/canvas details).",
		Params:  "{maxSize?=1024, quality?=70}",
		Example: `{"action":"ui.shot","session":"emulator/abc123","params":{"maxSize":800}}`,
	},
	{
		Name: "ui.selectors", Tool: "inspect", Group: "ui", NeedsSession: true,
		Summary: "Evaluate and rank unique Appium/Selenide locators (id, accessibility id, -android uiautomator, xpath) for an element on screen.",
		Params:  "{ref?, text?, id?, desc?, selector?, strategy?:id|accessibility id|xpath|-android uiautomator|class name|text}",
		Example: `{"action":"ui.selectors","session":"emulator/abc123","params":{"ref":"e12"}}`,
	},
	{
		Name: "ui.run", Tool: "act", Group: "ui", NeedsSession: true,
		Summary: "Execute a batch of native steps and settle, returning a compact UI diff by default.",
		Params:  "{steps:[{tap:\"e12\"|[x,y]}|{long:\"e12\"|[x,y]}|{swipe:\"up\"|\"down\"|\"left\"|\"right\"|[x1,y1,x2,y2,ms]}|{scroll:{in?,until,maxSwipes?}}|{type:\"text\",submit?,ref?}|{key:\"ENTER\"|\"BACK\"|...}|{wait:{text|id|gone|activity,timeoutMs?}}|{sleep:ms}], observe?:diff|tree|shot|none, timeoutMs?=20000}",
		Example: `{"action":"ui.run","session":"emulator/abc123","params":{"steps":[{"tap":"e4"},{"type":"user@example.com"},{"tap":"e8"}],"observe":"diff"}}`,
	},
	{
		Name: "app.control", Tool: "act", Group: "ui", NeedsSession: true,
		Summary: "Control app lifecycle or open a deep link: restart, reinstall, clear-data, clear-cache, clear-webview (keeps native login!), open.",
		Params:  "{op:restart|reinstall|clear-data|clear-cache|clear-webview|open, url?}",
		Example: `{"action":"app.control","session":"emulator/abc123","params":{"op":"clear-webview"}}`,
	},
	// WebView & Browser
	{
		Name: "web.targets", Tool: "inspect", Group: "web", NeedsSession: true,
		Summary: "List open Chrome/WebView DevTools targets (socket, process, title, url, id).",
		Params:  "{}",
		Example: `{"action":"web.targets","session":"emulator/abc123"}`,
	},
	{
		Name: "web.dom", Tool: "inspect", Group: "web", NeedsSession: true,
		Summary: "Compact WebView/Chrome AX+DOM tree with refs (w<backendNodeId>), or search matching elements.",
		Params:  "{target?, find?, maxNodes?=150}",
		Example: `{"action":"web.dom","session":"emulator/abc123","params":{"find":"Bet"}}`,
	},
	{
		Name: "web.run", Tool: "act", Group: "web", NeedsSession: true,
		Summary: "Run batched steps in a Chrome/WebView target: click, fill, navigate, wait, eval.",
		Params:  "{target?, steps:[{click:\"w12\"|selector}|{fill:{target,value}}|{navigate:url}|{wait:{selector|text|timeoutMs}}|{eval:js}], observe?:dom|none}",
		Example: `{"action":"web.run","session":"emulator/abc123","params":{"steps":[{"fill":{"target":"w15","value":"100"}},{"click":"w22"}]}}`,
	},
	{
		Name: "web.clear", Tool: "act", Group: "web", NeedsSession: true,
		Summary: "Clear cookies and/or localStorage for the active WebView/Chrome target (or use app.control clear-webview for full WebView isolation).",
		Params:  "{target?, cookies?=true, storage?=true}",
		Example: `{"action":"web.clear","session":"emulator/abc123"}`,
	},
	// Logs, MITM, DNS, Device, Scripts, Recording, Connect
	{
		Name: "logs.logcat", Tool: "inspect", Group: "logs", NeedsSession: true,
		Summary: "Read filtered Android logcat lines with cursor pagination and repeat collapsing.",
		Params:  "{level?:V|D|I|W|E|F, grep?, packageOnly?:bool, cursor?, limit?=50}",
		Example: `{"action":"logs.logcat","session":"emulator/abc123","params":{"level":"W","grep":"WebView"}}`,
	},
	{
		Name: "logs.crash", Tool: "inspect", Group: "logs", NeedsSession: true,
		Summary: "Read crash logcat lines and fatal exceptions.",
		Params:  "{limit?=40}",
		Example: `{"action":"logs.crash","session":"emulator/abc123"}`,
	},
	{
		Name: "logs.console", Tool: "inspect", Group: "logs", NeedsSession: true,
		Summary: "Recent WebView/Chrome JS console and page errors captured by cdpwatch.",
		Params:  "{target?, grep?, limit?=40}",
		Example: `{"action":"logs.console","session":"emulator/abc123","params":{"limit":30}}`,
	},
	{
		Name: "logs.network", Tool: "inspect", Group: "logs", NeedsSession: true,
		Summary: "Recent WebView/Chrome requests captured via CDP (use mitm.flows when MITM proxy is active).",
		Params:  "{target?, grep?, failedOnly?:bool, limit?=40}",
		Example: `{"action":"logs.network","session":"emulator/abc123","params":{"failedOnly":true}}`,
	},
	{
		Name: "mitm.flows", Tool: "inspect", Group: "mitm", NeedsSession: true,
		Summary: "List HTTP(S) traffic flows captured by the session's MITM proxy.",
		Params:  "{host?, path?, failedOnly?:bool, limit?=40}",
		Example: `{"action":"mitm.flows","session":"emulator/abc123","params":{"failedOnly":true}}`,
	},
	{
		Name: "mitm.flow", Tool: "inspect", Group: "mitm", NeedsSession: true,
		Summary: "Inspect one MITM flow's request/response headers and truncated body.",
		Params:  "{id, maxBodyBytes?=4096}",
		Example: `{"action":"mitm.flow","session":"emulator/abc123","params":{"id":"req-12"}}`,
	},
	{
		Name: "mitm.set", Tool: "act", Group: "mitm", NeedsSession: true,
		Summary: "Toggle HTTPS decryption or replace/update live traffic rules (block, mock, redirect, headers, replace, delay).",
		Params:  "{inspectHttps?:bool, rules?:MITMRule[]}",
		Example: `{"action":"mitm.set","session":"emulator/abc123","params":{"inspectHttps":true}}`,
	},
	{
		Name: "dns.log", Tool: "inspect", Group: "dns", NeedsSession: true,
		Summary: "Read DNS queries and current DNS rewrites on the session.",
		Params:  "{after?, grep?, limit?=50}",
		Example: `{"action":"dns.log","session":"emulator/abc123"}`,
	},
	{
		Name: "connections.log", Tool: "inspect", Group: "dns", NeedsSession: true,
		Summary: "Read active and recent TCP/UDP connections through the VPN sidecar.",
		Params:  "{limit?=50}",
		Example: `{"action":"connections.log","session":"emulator/abc123"}`,
	},
	{
		Name: "dns.set", Tool: "act", Group: "dns", NeedsSession: true,
		Summary: "Set DNS rewrites, TTL limit, or flush Android's DNS cache.",
		Params:  "{rewrites?:[], ttl?:int, flush?:bool}",
		Example: `{"action":"dns.set","session":"emulator/abc123","params":{"flush":true}}`,
	},
	{
		Name: "device.state", Tool: "inspect", Group: "device", NeedsSession: true,
		Summary: "Read VPN location, external IP, network profile, region, GPS, clipboard, dark mode and rotation.",
		Params:  "{clipboard?:bool}",
		Example: `{"action":"device.state","session":"emulator/abc123","params":{"clipboard":true}}`,
	},
	{
		Name: "device.set", Tool: "act", Group: "device", NeedsSession: true,
		Summary: "Change VPN location, network profile/region, GPS, clipboard, dark mode, rotation, locale or press hardware action.",
		Params:  "{location?, networkProfile?, networkRegion?, darkMode?, rotation?, clipboard?, geo?:{latitude,longitude}, resetGeo?, action?:back|home|recents|notifications|quick-settings|rotate-left|rotate-right|lock|unlock|volume-up|volume-down|mute}",
		Example: `{"action":"device.set","session":"emulator/abc123","params":{"location":"pl","networkProfile":"lte"}}`,
	},
	{
		Name: "scripts.run", Tool: "act", Group: "scripts", NeedsSession: true,
		Summary: "Run an inline Frida script now or on restart (or read recent script logs with op:\"log\").",
		Params:  "{name?, source?, params?:{}, restart?:bool, keep?:bool, op?:run|clear}",
		Example: `{"action":"scripts.run","session":"emulator/abc123","params":{"name":"trace-url","source":"Java.perform(() => { console.log('ready'); })"}}`,
	},
	{
		Name: "recording.get", Tool: "inspect", Group: "recording", NeedsSession: true,
		Summary: "Get active/latest session recording state, portal URL, public share URL and markers.",
		Params:  "{share?:bool}",
		Example: `{"action":"recording.get","session":"emulator/abc123","params":{"share":true}}`,
	},
	{
		Name: "recording.mark", Tool: "act", Group: "recording", NeedsSession: true,
		Summary: "Start/stop recording or place a timeline marker at the current time.",
		Params:  "{op:start|stop|mark, label?, icon?:pin|bug|flag|star|alert|check}",
		Example: `{"action":"recording.mark","session":"emulator/abc123","params":{"op":"mark","label":"Login reached WebView","icon":"flag"}}`,
	},
	{
		Name: "adb.run", Tool: "act", Group: "adb", NeedsSession: true,
		Summary: "Run an adb shell command directly on the session device (pm, dumpsys, settings, getprop, wm, ls, cat, etc.; reboot/usb refused).",
		Params:  "{cmd, timeoutMs?=15000}",
		Example: `{"action":"adb.run","session":"emulator/abc123","params":{"cmd":"getprop ro.product.cpu.abi"}}`,
	},
	{
		Name: "connect.setup", Tool: "act", Group: "connect",
		Summary: "Get or set up local ADB serial, published ports, or chrome-devtools-mcp DevTools handoff.",
		Params:  "{need:adb|ports|devtools|client, publish?:int[], unpublish?:int[], target?}",
		Example: `{"action":"connect.setup","session":"emulator/abc123","params":{"need":"devtools"}}`,
	},
}

var mcpPlaybooks = map[string]string{
	"use-android": `Playbook — Interactive Android & Browser Usage
1. Find an app or browser build: inspect builds.list {query:"chrome"} or {query:"myapp"}.
2. Launch a device: act sessions.launch {build:"...", location?:"pl", wait:true}. Keep the returned session handle ("provider/id") and watchUrl.
3. Let the user watch live: send watchUrl to the user or open it in a compact ~420x860 browser window (shows just the phone screen with no login required).
4. Observe before acting: inspect ui.tree (or web.targets + web.dom inside Chromium/WebView). Only call ui.shot when ui.tree is empty (games/Flutter/canvas) or visual layout matters.
5. Combine obvious sequences into one act ui.run / web.run batch with observe:"diff" (e.g. tap field, type text, tap Submit, wait for text).
6. Always call act sessions.stop when finished so the device slot returns to the pool.`,

	"debug-app": `Playbook — App Debugging, Traffic & Frida Verification
1. Launch with MITM decryption ready: act sessions.launch {build:"...", inspectHttps:true, record:true, wait:true} — or toggle live via act mitm.set {inspectHttps:true}. Share or open the returned watchUrl in a compact window so the user can follow along live.
2. Reproduce the bug with act ui.run / web.run, tagging key points via act recording.mark {op:"mark", label:"..."}.
3. Gather evidence without flooding context:
   - inspect logs.crash (fatal stack traces) & inspect logs.logcat {level:"W", packageOnly:true}
   - inspect mitm.flows {failedOnly:true} -> inspect mitm.flow {id:"..."} for request/response headers & body
   - inspect logs.console & logs.network for WebView JS/XHR issues
   - inspect dns.log / connections.log for routing & CDN paths
4. Test hypotheses live:
   - Mock/block/replace/delay HTTP endpoints via act mitm.set {rules:[...]}
   - Emulate poor networks via act device.set {networkProfile:"subway"} or switch VPN via {location:"de"}
   - Hook Java/WebView methods live via act scripts.run {name:"probe", source:"Java.perform(...)"}
   - Inspect packages, permissions, windows or files directly via act adb.run {cmd:"..."}.`,

	"investigate-for-tests": `Playbook — Investigating an App to Author Automated Tests (Native -> WebView)
1. Launch cleanly with MITM enabled (inspectHttps:true) so you see API/WebView URLs and login screens cleanly.
2. Explore login / onboarding variants with inspect ui.tree and act ui.run:
   - Watch for multiple welcome/sign-in layouts (e.g. modal vs inline button) and record exact resource-ids / accessibility-ids.
   - For each element your test must click/read, call inspect ui.selectors {ref:"e12"} to verify selector uniqueness and grab ready Appium/Selenide locators (prefer id > accessibility id > -android uiautomator > short xpath).
3. When a flow opens an embedded WebView or browser:
   - Check inspect web.targets to learn the WebView process & URL, then inspect web.dom to capture stable DOM selectors and check logs.console / mitm.flows.
4. Preserve native login between WebView tests:
   - Verify whether act app.control {op:"clear-webview"} clears WebView cookies/cache while keeping the native account logged in (unlike clear-data).
5. Export findings using Holtdroid WebDriver capabilities:
   - Native + context switching: holtdroid:options {target:"native"} (UiAutomator2 + NATIVE_APP / WEBVIEW_<proc> contexts) or target:"app" / "webview" / "chrome".
   - Group tests per class on one session using markers and clear-webview / clear-data resets between tests.`,
}

func formatDiscover(topic, action string) string {
	if action != "" {
		for _, spec := range mcpCatalog {
			if spec.Name == action {
				var b strings.Builder
				fmt.Fprintf(&b, "%s (%s, group=%s", spec.Name, spec.Tool, spec.Group)
				if spec.NeedsSession {
					b.WriteString(", requires session")
				}
				b.WriteString(")\n")
				b.WriteString(spec.Summary + "\n")
				fmt.Fprintf(&b, "params: %s\n", spec.Params)
				fmt.Fprintf(&b, "example: %s", spec.Example)
				return b.String()
			}
		}
		return unknownActionHint("discover", action, "discover")
	}

	if topic != "" && topic != "all" {
		if pb, ok := mcpPlaybooks[topic]; ok {
			return pb
		}
		var matches []mcpActionSpec
		for _, s := range mcpCatalog {
			if s.Group == topic {
				matches = append(matches, s)
			}
		}
		if len(matches) == 0 {
			return unknownTopicHint(topic)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Group %q (%d actions):\n", topic, len(matches))
		for _, s := range matches {
			req := ""
			if s.NeedsSession {
				req = " [session]"
			}
			fmt.Fprintf(&b, "- holtdroid_%s action=%q%s\n  %s\n  params: %s\n", s.Tool, s.Name, req, s.Summary, s.Params)
		}
		return strings.TrimRight(b.String(), "\n")
	}

	groups := map[string][]string{}
	for _, s := range mcpCatalog {
		groups[s.Group] = append(groups[s.Group], fmt.Sprintf("%s(%s)", s.Name, s.Tool))
	}
	var names []string
	for g := range groups {
		names = append(names, g)
	}
	sort.Strings(names)

	var b strings.Builder
	b.WriteString("Holtdroid MCP — 3 tools: holtdroid_discover, holtdroid_inspect (read-only), holtdroid_act (mutations).\n\nGroups:\n")
	for _, g := range names {
		fmt.Fprintf(&b, "- %-10s %s\n", g+":", strings.Join(groups[g], ", "))
	}
	b.WriteString("\nPlaybooks (pass as discover topic): use-android, debug-app, investigate-for-tests.\n")
	b.WriteString("Tip: pass topic=\"<group>\" for full params, or action=\"<name>\" for an example call.")
	return b.String()
}

func findSpec(name string) (mcpActionSpec, bool) {
	for _, s := range mcpCatalog {
		if s.Name == name {
			return s, true
		}
	}
	return mcpActionSpec{}, false
}

func unknownTopicHint(topic string) string {
	return fmt.Sprintf("unknown topic %q. Available groups: builds, sessions, ui, web, logs, mitm, dns, device, scripts, recording, connect, adb. Playbooks: use-android, debug-app, investigate-for-tests.", topic)
}

func unknownActionHint(tool, action, wantTool string) string {
	if spec, ok := findSpec(action); ok && spec.Tool != wantTool {
		return fmt.Sprintf("action %q belongs to holtdroid_%s, not holtdroid_%s.\nparams: %s\nexample: %s",
			spec.Name, spec.Tool, tool, spec.Params, spec.Example)
	}
	var names []string
	for _, s := range mcpCatalog {
		if wantTool == "discover" || s.Tool == wantTool {
			names = append(names, s.Name)
		}
	}
	return fmt.Sprintf("unknown action %q for holtdroid_%s. Available actions: %s\nCall holtdroid_discover for schemas and examples.",
		action, tool, strings.Join(names, ", "))
}
