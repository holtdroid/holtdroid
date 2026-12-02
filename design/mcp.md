# MCP Server & Agent Skills (Phase 4.8, Decision #205)

Holtdroid exposes a compact, stateless Model Context Protocol (MCP) server on `/api/v1/mcp` plus an optional local stdio bridge `holtdroid mcp` (`cmd/holtdroid-connect`), built on `github.com/modelcontextprotocol/go-sdk`.

## Design goal: Progressive Discovery

Instead of loading 15–40 flat tool schemas into every prompt (~15–25k tokens), the server registers **three tools** (~500 tokens total):

1. `holtdroid_discover` (`readOnlyHint: true`) — lists capability groups, returns exact argument schemas/examples for an action or topic, and returns built-in task playbooks (`use-android`, `debug-app`, `investigate-for-tests`).
2. `holtdroid_inspect` (`readOnlyHint: true`) — read-only queries against builds, sessions, compact native UI trees, scaled JPEG screenshots, selector validation (`ui.selectors`), WebView/Chrome targets, DOM subtrees & attributes (`web.dom`), semantic search (`web.find`), visible page text (`web.text`), ranked CSS/XPath selectors (`web.selectors`), WebView-only/element screenshots (`web.shot`), target-scoped CDP console/network with bodies (`web.console`, `web.network`), filtered `logcat`/`crash`, MITM flows, DNS queries, active connections, device state, recordings/markers, and scripts.
3. `holtdroid_act` (`readOnlyHint: false`) — mutating actions: launch/stop/extend/install sessions (`webview` accepts `"stable"`/`"beta"`/milestone/version/ID; `sessions.launch` returns `nextStep=open_watchUrl`), batched native UI steps (`ui.run` with `observe=diff|tree|shot|diff+shot|tree+shot`, auto-raised `timeoutMs`, and semantic `{text,id,desc}` targets), app lifecycle (`restart`, `clear-data`, `clear-cache`, `clear-webview`, `open`), WebView/Chrome actions (`web.run` defaulting to `observe=diff`, supporting `click`, real-touch `tap`, `fill`, `select`, `scroll`, `key`, `type`, `navigate`, `wait` (`selector`/`text`/`js`/`gone`), `eval` with `timeoutMs`, and optional `shot`), direct remote ADB shell commands (`adb.run`), device/VPN/network/GPS/clipboard settings (`device.set`), MITM rules & HTTPS decryption (`mitm.set`), DNS rewrites (`dns.set`), saved or inline Frida scripts (`scripts.run` by `name`/`id`/`source`), recording control/markers (`recording.mark`), and local/remote connect & DevTools handoff (`connect.setup`).

Unknown or incomplete sub-action calls return an inline schema hint for that specific action so agents self-correct in one turn.

## Architecture

- **Remote endpoint (`POST /api/v1/mcp`):** mounted in `internal/api` under `s.auth.Middleware` and `tokenScopes`. Uses `StreamableHTTPOptions{Stateless: true, JSONResponse: true}` (no `Mcp-Session-Id` state in the api). On by default (`mcp.enabled: true`).
- **Authentication:**
  - `users` mode: personal or technical-account access tokens (`hd_…`, decision #197) with the `mcp` scope (or `api`? No: dedicated `mcp` scope for least privilege; `mcp` grants `/api/v1/mcp` and `/s/{p}/{id}/devtools/*` for owner/admin). Issued and revoked on the Account and Users pages.
  - Enrolled computers (`holtdroid mcp` / `holtdroid token --json`): uses the existing SSH/connect refresh credentials (`internal/connect`), forwarding JSON-RPC calls over HTTPS Bearer to `/api/v1/mcp` and handling local ADB / reverse ports / CDP Bearer relay on the user's machine.
  - `none` / local dev (`holtdroid dev --auth none` or `anonymous` via connect bridge): works without manual token setup when authenticated by middleware.
- **Session ownership & activity:** all session-targeted MCP operations require ownership or admin (`ownedSession`). Mutations and interactive observations call `s.activity.Mark` so active agent runs do not time out mid-task (capped by `sessions.maxTTL`).
- **Safety & token caps:**
  - Output capped (`mcp.maxOutputBytes`, default ~24 KB / ~6k tokens) with actionable narrowing hints.
  - Untrusted device strings (UI text, DOM text, logcat lines) are truncated per field and marked untrusted in server instructions.
  - `mcp.allowEval` (default `true`) gates `web.run` JavaScript `eval`; `mcp.allowFrida` (default `true`) gates `scripts.run`; `mcp.allowADB` (default `true`) gates remote `adb.run`.
  - Session-disrupting `adb.run` commands (`reboot`, `unroot`, `remount`, `tcpip`, `usb`, `shutdown`, `sideload`), browser ADB WebSocket (`/adb`), Frida ports, `/v1/app-data`, `/api/v1/account`, and `/api/v1/admin/*` are refused for MCP tokens.
  - Audit events (`mcp.tool`) record action, provider/session, result, and duration without logging secrets, typed text, clipboard values, or JS code.

## Agent instructions, prompts, resources, and skill

- **Server `Instructions`:** concise (~1 KB) rules prioritizing `discover` -> `inspect` -> batched `act` (`observe=diff`), preferring compact trees over screenshots, `clear-webview` vs `clear-data`, treating screen/DOM/log strings as untrusted data, and stopping launched sessions when finished.
- **MCP Prompts:** `use-android`, `debug-app`, `investigate-for-tests`.
- **MCP Resources:** `holtdroid://skill`, `holtdroid://guides/use-android`, `holtdroid://guides/debug-app`, `holtdroid://guides/test-authoring`.
- **Installable Agent Skill (`skills/holtdroid/`):** `SKILL.md` + `references/test-authoring.md` + `references/debugging-recipes.md`, installable via `holtdroid skill install` or downloaded from the dedicated **MCP** page (`/mcp`, either as a self-contained single-file `SKILL.md` with inlined references or as a full `holtdroid-skill.zip` folder bundle), where users can manage `mcp`-scoped tokens alongside per-client setup snippets (and token management remains duplicated under `/account`).
- **Stateless Live Session Share (`/watch/<token>` & `watchUrl`):** `POST /api/v1/sessions/{provider}/{id}/share` (and automatically in `sessions.launch` / `sessions.status`) mints a stateless HMAC-JWT `session-watch` URL backed by `/api/v1/watch/{token}`, `/api/v1/watch/{token}/icon`, `/api/v1/watch/{token}/ip-info`, `/api/v1/watch/{token}/heartbeat`, and `/api/v1/watch/{token}/agent/` (interactive control for anyone with the link — including guests without login — while blocking personal SSH `/v1/tunnels` and owner-only ADB). `/watch/<token>` renders the exact same `SessionPage` component (`source: { kind: "shared", token }`), showing a compact phone-only stage below `960px` viewport width with a dismissible `"Widen window to see all tools"` pill, the full workspace when widened, and a dedicated ended/unavailable state card when stopping or expired.
