# Roadmap

Work top to bottom; phases are ordered by risk (the riskiest technical
unknowns are proven before building the platform around them). Tick items
when they are merged with tests. Add items when you discover work; do not
silently drop any.

## Phase 0 — Design (this directory)

- [x] Architecture, contracts, decisions, agent rules

## Phase 1 — Scaffold

- [x] Go module `github.com/holtdroid/holtdroid`, `cmd/holtdroid` with cobra subcommands (`api`, `provider-fake`, `agent`, `dev`, `openapi`; `source-dir` was removed by decision #27)
- [x] `contract`: Provider/Agent interfaces (Source removed by decision #27), huma registration, Go clients, round-trip tests
- [ ] `contract/conformance`: reusable suite for third-party implementations
- [x] `secrets` (env, file, openbao) with tests
- [x] `internal/auth` with tests (all modes: see Phase 1.5)
- [x] Config loading (koanf, YAML + `HOLTDROID_` env) shared helper
- [x] `web/`: Vite + React + TS 7 strict + Tailwind v4 + shadcn/ui + TanStack Router/Query, embedded via `embed`
- [x] `docs/`: Astro Starlight site (start, concepts, configuration, operations, extending) with mermaid
- [x] `Makefile`, `mise.toml`, `golangci-lint` v2 config, oxlint/oxfmt configs, `.gitignore`
- [x] `.editorconfig`
- [x] CI workflow (`make openapi` drift check, lint, test, build, docs) and GitHub Pages docs deploy
- [x] `helm lint` in CI
- [x] `CONTRIBUTING.md`, `SECURITY.md`

## Phase 1.5 — Sign-in, storage, delivery

- [x] Sign-in modes: anonymous (random animal names), shared password, OIDC (PKCE + userinfo), header, none — signed JWT cookie, stateless
- [x] Login screen, user menu, sign-out / new name in the UI
- [x] `users` mode (decisions #103, #245): user directory in the database, sign-in with Slack, GitLab or OIDC limited to one organization, connected accounts, an optional approval queue, admins from the configuration, per-user limits, Users and Account pages
- [ ] Stop a deleted user's devices
- [x] `storage`: filesystem and S3 (minio-go) backends; APK cache on top of it
- [x] `images/Dockerfile` (distroless, multi-arch) and release workflow: `ghcr.io/holtdroid/holtdroid:<sha>` on every push to `main`, chart to OCI on tags
- [x] Helm chart `deploy/helm/holtdroid` (api with a data PVC for the `local` source and uploads, provider-fake, ingress, extraObjects)
- [x] Live deployment tracking `main` (Argo CD, holtdroid.homelab.example)
- [x] Session image pre-pull and emulator provider values in the chart (with Phase 3)

## Phase 2 — Session prototype (highest risk)

Goal: one hand-written Pod on a KVM node proves the device side end to end.

- [x] `images/session.Dockerfile`: Ubuntu, emulator + platform-tools + `system-images;android-35;google_apis;x86_64` (pinned zips, no cmdline-tools), baked AVD, frida-server, scrcpy-server and agent devkit pinned together (decision #23)
- [x] `internal/agent/emulator`: process supervision (headless emulator), boot wait, `adb root`, frida-server start
- [x] APK install from a URL; spawn under frida-go with the instrumentation script (WebView debugging + clipboard RPC)
- [x] `internal/agent`: status SSE, screen bridge (`/display/scrcpy`)
- [x] DevTools: socket discovery, adb forwards, aggregated targets, CDP WS proxy with `Host: localhost`, frontend proxy + cache
- [x] Clipboard endpoints + SSE
- [x] Agent side of the VPN: `/network` (external IP via `ipInfoURL`) + location switch via the clash API
- [x] `vpn` sidecar with a static WireGuard config in the hand-written Pod
- [x] Manual check on a real cluster: ARM-only APK runs (`arm64-v8a` in `ro.product.cpu.abilist`), WebView DevTools socket appears, CDP `Runtime.evaluate` and the frontend work through the agent, clipboard both ways, external IP changes with location
- [x] DevTools frontend in the portal against a real WebView page (needs Phase 3 to launch a real session from the UI)
- [x] Record findings and surprises in `decisions.md` (#25, #26)

## Phase 3 — Provider, source, api

- [x] `vpn` (decision #28): locations as sing-box outbounds/endpoints (inline or secret ref), optional `direct`, selector + clash API, tun with `bypassCIDRs`, device DNS hijacked through the tunnel (`vpn.dns`, emulator `-dns-server`), `vpn.resolver` for `*.cluster.local`; golden tests checked with `sing-box check` 1.14.2; docs page "Shared VPN gateway" (one sing-box with a tunnel per location, SOCKS user = location)
- [x] `provider-emulator`: capacity from nodes + config, Pod/Secret rendering (golden tests), create/list/delete, state from annotations, `touch`; `vpn` config → capabilities `Offered()`, `vpn.Render` into the per-session Secret, `HOLTDROID_CLASHAPI` + `HOLTDROID_EMULATOR__DNSSERVER` when enabled, `Validate()` at startup
- [x] Artifact sources in the api (decision #27): filesystem/S3 stores, `.meta.json` sidecars, revisions keyed into the cache and `ArtifactRef`, polling + `event: artifacts`, uploads (`uploads.*`), public/private, delete by owner/admin, `readOnly` sources; UI upload dialog, drag & drop, changelog/tags, manage menu; temporary uploads deleted `uploads.temporaryTTL` after their last use (decision #42)
- [x] Slack sync job, independent of the api (decision #30, [holtdroid/holtdroid-sync](https://github.com/holtdroid/holtdroid-sync), job `slack`): channels, thread replies and forwards → `{channel}/{file id}/{name}.apk` + sidecar in an S3/folder source; optional reaction and thread reply with APK info and a launch link; fake Slack server in tests
- [x] Launch links `/?source=…&launch=…` open the launch dialog (`GET /api/v1/artifacts/{source}/{id}`)
- [x] Builds from S3 buckets ([holtdroid/holtdroid-sync](https://github.com/holtdroid/holtdroid-sync), job `s3`): copy mode and credentials broker, AWS IAM Identity Center device login with refresh and notifications through shoutrrr; `include` rules on sources and `s3.credentialsURL` in the api
- [x] Builds from GitHub releases ([holtdroid/holtdroid-sync](https://github.com/holtdroid/holtdroid-sync), job `github`): `.apk` assets of the newest releases → `{owner}/{repo}/{tag}/{asset}` with the release notes as changelog, `include` rules, announcements through shoutrrr
- [x] Chromium browser builds per milestone ([holtdroid/holtdroid-sync](https://github.com/holtdroid/holtdroid-sync), job `chromium`, decision #91): `ChromePublic.apk` from the x86_64 snapshots, channels + newest 10 + every 2nd, every 5th past the newest 24, pruned as they fall out
- [x] DevTools for Chromium browser builds from a source: the build's `frontend` tag reaches the agent as `CreateSession.Frontend`, the fallback for the app's own sockets
- [x] Builds from sources carry a launch limit: `minSdk` on artifacts (the APK's or the `requiresSdk` tag), greyed-out Android versions in the launch dialog (offering the newest build of the app that runs there), 422 from the api; Chromium 157+ is tagged `requiresSdk: 35`
- [x] `apk`: metadata + icon (densest bitmap or composed adaptive icon, re-rendered at 256 px, untrusted-input limits) + ABIs with a fixture; `x.apk.icon.png` sidecars override the extracted icon
- [x] `api`: registries, artifact merge, APK cache (LRU on disk, background warm-up), session create flow, `/s/{provider}/{id}` proxy, input-based activity + flush, reaper, UI API, SSE events, internal artifact endpoint
- [x] `provider/fake` (+ fake agent) for `holtdroid dev` and tests
- [ ] Conformance suite covers Provider and Agent; every implementation runs it (round-trip tests exist for fake)

## Phase 4 — Web UI

- [x] Generated OpenAPI clients for the UI API and the Agent API (`openapi-typescript` + `openapi-fetch`) wired into TanStack Query
- [x] Home: apps grouped by package as cards (latest version, build and version counts, sources, launch of the latest build), `/apps/$pkg` with the artifact list of one app (icon, label, version, package, ABIs, uploader, date, note, source filter, search), launch dialog (provider and location preselected from the last launch in `localStorage` — location per provider — falling back to the first free provider and its `defaultLocation`, ABI warning), quick-launch button that launches with those preselected settings without the dialog, sessions panel (slots, owner, uptime, idle progress, location, open/extend/stop), live via SSE
- [x] Builds of one version for different ABIs share a row on `/apps/$pkg`; the launch dialog, quick launch and Switch version take the variant the device runs natively, devices that run none are greyed out, and the api refuses a launch or install on a device that lists none of the APK's ABIs (decision #164)
- [x] App descriptions: plain text per package, editable by anyone signed in, shown above an app's builds and on its card (`apps/<package>.json` in `storage`, decision #129)
- [x] Session page: start stepper, resizable split (display | DevTools) that follows the screen's aspect by default (toggle on the divider, at most 70% for the screen), toolbar (target select, location select + IP badge, clipboard popover, restart/reinstall/stop), input-based heartbeat, toasts
- [x] Device controls (decision #31): rail next to the screen (lock/unlock, volume, rotate, back/home/recents, notifications, screenshot) and a non-modal settings sheet (airplane, Wi-Fi, mobile data, battery saver/charging/level, dark theme, font and display size, emulated network conditions, system language, time zone, clock presets ±5 s…±1 y and an exact moment in the user's time zone); `/v1/device` in the Agent API
- [x] Device controls in the rail (decision #58): network (airplane on click, VPN location), battery (saver on click, 65% at boot), display (theme cycle with "match the portal"), language and region (keyboard layouts as extra system languages, faked GPS through `geo fix`), date and time (clock shift stepper); amber dot and reset for changed sections
- [x] Device controls verified on the real emulator (2026-10-17): `cmd alarm set-time`/`set-timezone`, `date +%s%N`, battery saver after `dumpsys battery unplug`, airplane mode, `adb emu network speed/delay`, rotation, lock/unlock, notifications, locale switch through `app_process` (decision #59)
- [x] Screen over scrcpy instead of noVNC (decision #34): agent bridge `/display/scrcpy` (scrcpy-server 3.3.3 per connection), headless emulator without Xvfb/x11vnc/noVNC, canvas renderer with `@yume-chan/scrcpy` + WebCodecs (multi-touch, wheel, keyboard as text/key codes, Ctrl/Cmd+V paste), fake provider replays a recording over the same protocol
- [x] More from scrcpy and Tango (decision #36): clipboard through a control-only scrcpy server with autosync instead of Frida, every server as the shell user, stream options (H.264/H.265/AV1 checked against the device's encoders, resolution, frame rate, bitrate) in a "Stream and keyboard" popover, device audio (`/display/audio`, Opus, WebCodecs + `@yume-chan/pcm-player`), virtual USB keyboard (UHID) next to text input, screenshots from the decoded frame, key frame on tab return, rail keys/notifications/quick settings over the control socket
- [x] One scrcpy server per distinct stream settings shared by all viewers of a session, late joiners started at a fresh key frame, slow viewers resumed at the next key frame (decision #221)
- [x] App lifecycle and versions (decision #35): no automatic restart after the app is closed (`appRunning`, "Start app"), launcher starts instrumented through spawn gating, version switcher on the session page (builds of the same package, keep data or clean install) through `POST /api/v1/sessions/{provider}/{id}/install` → provider → agent
- [x] Origin links from sidecars accept only absolute `http(s)` URLs (api and UI), with a tooltip on the button
- [x] Metrics bar at the bottom of the session page (decision #40): device CPU and memory, app CPU/PSS per process (WebView renderers included), app fps and jank from `gfxinfo`, network, `/data`, device and node temperatures, the emulator container's CPU/memory/throttling from cgroup v2, and the browser's stream fps/bitrate; `GET /v1/metrics` in the Agent API, sampled only while watched
- [x] GPS map (decision #97): MapLibre map of keyless OpenFreeMap tiles in the GPS panel, proxied by the api (`map.*`, `/api/v1/map/tiles/…`); clicking or dragging the marker overrides the position
- [x] GPS routes (decision #98): walk, run or drive along points clicked on the map, in straight lines, optionally in a loop; the agent moves the test providers every second (`PATCH /v1/device` `route`, `stopRoute`)
- [x] GPS routes along roads (decision #99): the "Roads" tile asks Valhalla through the api (`routing.url`, `POST /api/v1/map/route`) and sends its path as the route
- [x] Realistic GPS route speed (decision #100): speeding up and slowing down, slower turns, a slow drift around the cruising speed, the current speed in the panel

## Phase 4.5 — SSH access (ADB and published ports)

Design: architecture.md "SSH access". Can start against the fake provider
(fake adb = echo server, fake reverse = synthetic device connections) before
the real agent exists.

- [x] Agent tunnel port `:8081`: `WS /tunnel/adb`, `WS /tunnel/reverse/{port}` (yamux, `adb reverse` add/remove); fake agent implementation
- [x] `Session.tunnelUrl` in the Provider contract; api internal `GET /internal/sessions/{slug}` and `POST …/activity`
- [x] `ssh-gateway` subcommand on `x/crypto/ssh`: host key from a secret ref, public-key auth against in-memory keys, slug routing, help text instead of shells, `direct-tcpip` only to `adb:5555`, `tcpip-forward` within `reversePorts`, flags `allowADB` / `allowReverse` / `clientIsolation`, `keyTTL`, per-connection tunnel limit
- [x] api: `GET /api/v1/ssh`, `PUT /api/v1/ssh/keys` (validation, duplicate-claim check, fan-out to all gateway replicas); gateway key API contract + in-memory `sshgateway.Keys` (TTL, claims), served in-process by `holtdroid dev`
- [x] UI: SSH keys page (IndexedDB per user, add/rename/remove with undo, live validation and fingerprints, sync status, periodic sync)
- [x] UI: "SSH" popover on the session page (decision #38): live tunnel status from the agent's `GET /v1/tunnels`, port list in `localStorage` (default 80, 443, 3000-3010; ranges and `device:local`), one copyable command for all ports plus optional ADB
- [x] Chart: ssh-gateway Deployment + headless Service + TCP exposure (LoadBalancer/NodePort or Traefik `IngressRouteTCP`), NetworkPolicy gateway → agent tunnel port
- [x] Tests: gateway refuses exec/shell/sftp/agent forwarding, refuses any `-L` target except adb, isolation on/off, key expiry and fan-out, end-to-end `-L`/`-R` against the fake agent with `x/crypto/ssh` as the client
- [x] Verify on the real emulator (2026-10-17, through `kubectl port-forward` to the gateway): `adb connect` through the tunnel gives `device` straight away (`ro.adb.secure=0`, root shell), `-R 3000` and `-R 80` answer on the device's `127.0.0.1`, `GET /v1/tunnels` shows both and the ADB client
- [x] Docs page "SSH access"
- [x] SSH keys page: the caller's open tunnels by device, a green count on the header's key button (`GET /api/v1/ssh/tunnels`); published ports probed and coloured, click copies the localhost URL (decision #52)
- [x] `user-{pseudonym}@host` publishes `-R` ports on all of the user's sessions, following new and ended ones by polling the api every 5 s; UI switch "All my devices" (decision #50). Later: push session changes to the gateway instead of polling
- [x] Banner with the logo after a verified login, a bare "Not found." for missing or forbidden sessions, OpenSSH's version string (decision #47)
- [x] Unknown keys from the terminal (decision #46): the gateway has the client prove the key, prints a portal link with a one-time code and waits; the `/ssh` page confirms and adds the key (`sshGateway.keyRequests`, on by default). `sshGateway.skipHostKeyCheck` (off by default) puts `-o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null` into the UI's commands
- [x] homelab (2026-10-17): gateway with its host key (`secret/holtdroid` `ssh_host_key`), Traefik `ssh` entrypoint and `IngressRouteTCP`, the rule for the entrypoint's port on the ingress VIP's node firewall, and the UniFi WAN port forward `homelab-holtdroid-ssh`; the gateway is reachable from the WAN address on a non-default port (`sshGateway.publicPort`; the Service stays on 2222) so scanners of the usual SSH ports don't find it
- [x] Auto-reconnect (decision #61): UI switch **Reconnect** wraps the command in a `while` loop with a 1 s pause, `ServerAliveInterval` and `ExitOnForwardFailure`; the gateway disconnects clients that stop answering keepalives (`keepaliveInterval`, 15 s)

## Phase 4.55 — ADB in the browser

Design: decision #51, architecture.md "ADB in the browser".

- [x] Agent `WS /adb` on the main port (fake agent too); api proxy rule with `adb.browser` / `adb.ownerOnly`, `X-Holtdroid-User` from the identity, `GET /api/v1/adb`, audit `adb.connect` / `adb.disconnect`
- [x] adb packet relay in the agent for `/adb` and `/tunnel/adb` that refuses `reboot:`, `unroot:`, `remount:`, `tcpip:`, `usb:`, `sideload:`, `*-verity:`; `/v1/tunnels` tells browser and SSH clients apart
- [x] Fake adbd in the fake provider: shell v1/v2 with a pty, exec, sync v1, binary logcat with a generator and `am crash`, `pm`/`am`/`dumpsys`/`settings`/`cmd`/`bugreportz`, a small file system
- [x] UI: one Tango connection per session page; tabs next to DevTools: Logcat, Files, Terminal, App, Device; crash toast; screen recording from the rail (framed phone or the whole tab under a details strip, MP4 streamed to disk, auto-record — decisions #66, #74; replaced by server recordings, #96)
- [x] Tests: `internal/adbproto`, the relay's filter, the fake adbd, the proxy end to end with audit; `bun test` for the dumpsys parsers
- [x] Device audio on by default; vibrations (`/v1/vibrations` from `dumpsys vibrator_manager`, fake agent every 45 s) as a toast plus a synthesized buzz (decision #54)
- [x] Screen off / locked badge over the device screen (`/v1/screen` from `dumpsys power` and the keyguard state)
- [x] Phone body around the screen with a volume rocker (media volume slider and Android mute through the agent, amber while muted; device audio on/off in the stream card) and a power key (lock modes, wake and unlock) on its side, handles above and below the phone for the system and navigation buttons, network, stream, clipboard, display (with brightness) and SSH cards with quick-settings-style shades (decision #94)
- [ ] Display shape: the agent reads rounded corners (`roundedCorners`, API 31+, radius and center per corner) and the cutout (`DisplayCutout` insets, bounding rects, path; API 28+, emulated cutout overlays included) from `dumpsys display` once per boot and serves them in physical pixels for the natural orientation through `/v1/screen`; unknown output or older Android falls back to a plain rectangle; fake agent serves a sample shape; `bun test`/Go tests on captured `dumpsys` from the emulator and a phone. UI scales it to the stream size and current rotation, clips the canvas to the real shape and uses it for the recording's device frame instead of guessed corners
- [x] Verify on the real emulator (2026-10-17, by the maintainer on the live deployment): several adbd connections at once (agent, SSH, tabs), logcat under load, pushes over 1 MiB, bugreportz streaming, the WebView provider switch

## Phase 4.6 — Database

Design: decisions.md #22. Compatibility: best effort, not a contract (#211).

- [x] `internal/db`: `database.type` config (`memory` default), `modernc.org/sqlite` in-memory, goose migrations embedded and run at startup, `sqlc` config + generated queries, `make sqlc` and a drift check in `make check` and CI
- [x] Wire it into the api and `holtdroid dev`; first table `session_events` (created/stopped/reaped, actor, artifact, reason), write-only for now; tests through `internal/api/api_test.go`
- [x] Read side for `session_events`: the Usage page (decision #195)
- [x] `sqlite` file driver with embedded Litestream (restore on start when the file is missing, replicate to `database.replica`: S3 or a directory), chart enforces `replicas: 1` and no surge; migrations append-only from now on (decision #102)
- [ ] Later: `postgres` driver (pgx), queries kept to the subset both engines accept, CI runs the db tests against both
- [x] Public docs: storage/architecture pages stop saying "no database"; configuration page for `database`

## Phase 4.11 — Connect client

Design: decision #64. Replaces the key-based parts of Phase 4.5.

- [x] api as SSH user CA (`sshGateway.caKey`, a secret ref): enrollment codes, refresh tokens with rotation, `POST /api/v1/connect/enroll`, `POST /api/v1/connect/refresh` → certificate; gateway trusts the CA public key instead of the key store
- [x] The `holtdroid` client (`cmd/holtdroid-connect`): key generation, enrollment, certificate refresh, reconnect, `holtdroid-control` subsystem (hello, local listening ports, sessions, settings)
- [x] Manual port mode in the client and the portal; settings changed from the portal through the gateway replica holding the connection
- [x] ADB per device on stable local ports, `adb connect`/`disconnect` when `adb` is on `PATH`
- [x] TUI (bubbletea): sections on the left (Overview, Devices, Ports, Log, Settings), published ports with toggles, version and paths, installing the `holtdroid` command, mouse clicks and wheel; status lines without a terminal (`--plain`)
- [x] Slim TUI (decision #75): no device tools in the client; Devices opens a session or `chrome://inspect` in the browser, **Launch a device** opens the portal
- [x] Publish modes on the client (decision #65): manual, dev servers, everything; `--publish-mode`, the TUI's Mode line with a warning, shown on the Computers page; adb server, emulators and other clients never published automatically
- [x] `GET /tunnel.sh` and the client binaries in the api image (darwin/linux, amd64/arm64), sha256 and host key rendered into the script
- [ ] Automatic port mode: agent iptables `LOG` for SYNs to unused loopback ports, port requests to the client, deny list, portal warning
- [x] Portal: "Computers" page (hostname, OS, ports, ADB) for connected computers; remove the SSH keys page, key requests, `skipHostKeyCheck`, `clientIsolation`, the reconnect loop
- [ ] Offline computers with last seen and the mode switch, once there is a database and an automatic mode
- [ ] Verify on the real emulator through the live gateway
- [ ] With a persistent database (Phase 4.6): `computers` table, rotation generation, reuse detection, revoke that drops the computer's connections
- [ ] Later: `connect.ps1` and a Windows build
- [x] Docs: rewrite "SSH access" around the client

## Phase 4.7 — Traffic inspection proxy (decision #199)

Inspect the HTTP(S) traffic of the app under test. The proxy is always in
the path of redroid sessions with the VPN sidecar (`vpn.mitm`, default on);
per session the user decides only whether HTTPS is decrypted, in the launch
dialog (remembered in `localStorage`) or live in the MITM tab.

- [x] Decide the engine: go-mitmproxy embedded in the agent (decision #199); whistle, goproxy and Bettercap rejected
- [x] Per-session CA made by the agent at start, memory only, installed into the system store as root on demand (tmpfs over `/system/etc/security/cacerts`, bound over the APEX conscrypt store in zygote's and apps' mount namespaces on Android 14+); CA download in the tab
- [x] Routing: sing-box sends the tun's TCP 80/443 to the agent's proxy and rejects UDP 443 (QUIC); the proxy's upstream goes through the location selector; HTTPS without the CA passes through as tunnels named from the DNS log
- [x] Agent API: `GET/PUT /v1/mitm`, `/v1/mitm/ca.pem`, flows list, flow detail with capped bodies, SSE, HAR; fake agent implementation; contracts.md updated
- [x] UI: launch-dialog **Decrypt HTTPS** (remembered, quick launch too), MITM tab with Requests, Cache and WebSockets views, switch, CA and HAR downloads; WebSockets and Cache tabs only without the proxy
- [x] Recordings: the proxy's flows in the `devtools` files under the target `mitm`; CDP stops writing requests and sockets while the proxy runs
- [x] Tests: CA, decrypt and pass-through over `httptest` TLS servers, plain HTTP, WebSocket frames, the agent's flow store and HAR, sing-box config goldens
- [x] Docs page "MITM" (Session tools)
- [x] Verified on the live deployment: decryption on Android 15 and 11, tunnels without the CA, recordings
- [x] Ring bounded by bytes (`vpn.mitmLimits`, per-flow body caps, binary bodies as sizes), numbered flows and `GET /v1/mitm/flows` filters with a `wait` long-poll for scripts and agents (decision #235)
- [ ] Verified on Android 12–14 and 16, with an app that pins, and QUIC fallback in Chrome
- [ ] Replay, rewrite rules and breakpoints
- [ ] Audit event and metrics for the decryption switch (it goes straight to the agent today)
- [ ] Optional Frida script that unpins certificates (decision #198), for testing your own builds
- [ ] Drop the CDP request and socket capture once the proxy has covered sessions with a VPN for a while (sessions without the sidecar still need it)

## Phase 4.8 — MCP server for AI agents (optional)

Let a user connect their own AI agent (Claude Code, Cursor, Codex, …) to Holtdroid:
discover capabilities lazily via 3 tools (`holtdroid_discover`, `holtdroid_inspect`,
`holtdroid_act`), use Android/browsers interactively, debug with logcat/MITM/DNS/Frida,
investigate apps to author automated tests, and bridge ADB/DevTools. Off by default
(`mcp.enabled`); when off, nothing is mounted and the UI shows nothing. Design: [mcp.md](mcp.md) (decision #204).

- [x] Decide the shape (decision #204): 3 progressive-discovery tools on `/api/v1/mcp` (`modelcontextprotocol/go-sdk`, Streamable HTTP stateless) + local `holtdroid mcp` stdio bridge + Agent Skill
- [x] Auth for non-browser clients: access tokens in the users mode, issued and revoked on the Account page (decision #197, supersedes the stateless plan)
- [x] Technical accounts for CI and WebDriver runs: no email or sign-in, access tokens issued, listed and revoked by admins on the Users page (decision #200)
- [x] `mcp` scope on access tokens (`api`, `webdriver`, `mcp`), `/api/v1/mcp` and `/s/{p}/{id}/devtools/*` gating
- [x] Platform & discovery: `discover`, `builds.list`, `apps.list`, `providers.list`, `sessions.list/status/launch/install/extend/stop`, audit events, activity
- [x] Agent primitives & `provider/fake`: `GET /v1/logcat`, compressed `GET /v1/device/screenshot`, `POST /v1/app/open`, batched `POST /v1/device/act` (session-keyed ref cache), `POST /v1/devtools/cdp`, `GET /v1/devtools/summary`, `/devtools/{socket}/json/{version,list}` & `WS /devtools/{socket}/browser`, scripted fake UI
- [x] UI formatter, diff & selector engine (`ui.tree`, `ui.shot`, `ui.selectors`, `ui.run`, `app.control`, unit tests in `mcpfmt`)
- [x] Web, debug & Frida in MCP (`web.targets/dom/run/clear`, `logs.*`, `mitm.*`, `dns.*`, `scripts.*`, `device.*`, `recording.*`)
- [x] Local client: `holtdroid mcp`, `holtdroid token [--json]`, `holtdroid skill install`, `tunnel.sh --install-only`, `connect.setup` (ADB, ports, CDP relay / `chrome-devtools-mcp` handoff)
- [x] Prompts, Resources, Agent Skill (`skills/holtdroid/`), UI ("AI agents" card & `mcp` token scope), tests (`mcp_test.go` + `go-sdk`), docs (`AI agents (MCP)` in EN/RU/UK)

## Phase 4.14 — WebDriver gateway (decision #196)

Selenium/Selenide suites drive Chrome, Holtdroid WebView or an app's WebView
on Holtdroid devices through `/wd/hub`, with Selenium DevTools, VPN
locations, emulated networks, DNS and connections. Off by default
(`webdriver.enabled`). Design: [webdriver.md](webdriver.md).

- [x] Decisions #196 and #197; access tokens with the `api` and `webdriver` scopes, Bearer and Basic
- [x] Agent: chromedriver by major from `/internal/chromedriver/{major}` (Chrome for Testing, cached in storage), `POST`/`DELETE /v1/webdriver`, `/webdriver/*` proxy, `target: chrome`; chromedriver's libraries in the session image
- [x] api: `/wd/hub/status`, `/wd/hub/session` (launch, wait for `ready`, `startTimeout`, queue, `build` by milestone/channel tags), command proxy with the encoded session id, activity, stop on `DELETE`, `webdriver` scope check; fake agent WebDriver; tests in `webdriver_test.go`
- [x] Manual check on the live deployment (2026-11-30, W3C over curl with an access token): Chromium 159 x86_64 on the emulator, session in 37 s, navigate, title, find and click, execute script, screenshot, quit stops the device. Selenium Java itself not run yet
- [x] `se:cdp` for Chrome: the agent's `/webdriver/cdp/{id}` to the browser target behind chromedriver's `debuggerAddress`, signed `/wd/cdp/{token}`, `se:cdpVersion`; checked live on 2026-11-30 (Browser.getVersion and Target.getTargets over the signed link, a tampered link 401)
- [ ] `/devtools/{socket}/json/version`, `/json/list` and `/devtools/{socket}/browser` for any socket (MCP handoff); no browser shim: Chromium's WebView has a browser target (checked live on WebView 133)
- [x] `target: webview` (Holtdroid WebView presets and settings through `am start`) and `target: app` (`androidUseRunningApp`, processes, chromedriver by the WebView provider's milestone); deep links and waiting for a WebView page for `app`. Checked live on 2026-11-30 on WebView 133: `webview` with the `unlocked` preset, and `app` (Holtdroid WebView launched as an app with a deep link) through WebDriver and `se:cdp`. DuckDuckGo attached but closed its first WebView page during first-run onboarding
- [x] Extensions under `/wd/hub/session/{sid}/holtdroid/`: network, location, device (network conditions), DNS, DNS log, connections with places, screenshot, ui, clipboard, markers; agent `GET /v1/dns/log` and `/v1/connections/log`; launch-time `network`, `region`, `dns`, `device`, `name`; checked live on 2026-11-30 (Chromium on the emulator: launch with `lte-good` and dark theme, switch to `pl`, `subway`, DNS log after example.com, connections with DB-IP places, a marker, a screenshot)
- [x] Recording links (`holtdroid:recording`, `GET`/`POST holtdroid/recording` with share links) and test markers (`kind` start/pass/fail/skip/end/note); several tests per device as one session per class bracketed by markers
- [x] Docs page "WebDriver (Selenium)" (`tools/webdriver`) in three languages with a JUnit 5 and Selenide example; contracts.md, architecture.md
- [x] Links to a marker (`#t=…&marker=…` in the player, returned by `holtdroid/markers`) for test reports; `clear-data` and `clear-cache` app actions (agent, session page, `holtdroid/app/{action}` with the WebDriver session reattached under the same id); checked live on 2026-11-30: recording link and share link, start/fail markers answering `#t=…&marker=…` links (portal and public), `app/clear-data` in 2 s with the same WebDriver session going on and cookies and `localStorage` gone, `app/clear-cache`
- [x] Native app automation (`target: native`, decision #203): bundled `appium-uiautomator2-server` APKs in the session image, Go W3C/Appium translator in the agent (`AndroidDriver` / `selenide-appium` compatible, auto-detected on `appium:automationName: UiAutomator2`, default `waitForIdleTimeout: 0`, `mobile:*` gestures/app/device commands, `app/clear-data` keeping instrumentation alive); **Inspector** session tool tab (manual snapshots with interactive bounds highlights, hierarchy tree, live selector verifier for `id`/`accessibility id`/`xpath`/`class name`/`-android uiautomator`/`text`, Appium/Selenide copy snippets, `POST /v1/device/input` action emulation); unit and api tests with fake server; not yet tried on a live redroid session
- [x] BrowserStack, Moon and Selenoid capabilities (decision #212): `bstack:options`, `moon:options`, `selenoid:options`, `appium:app` with `bs://`, `custom_id` and shareable ids, `POST /wd/app-automate/upload`, `recent_apps`, `browserstack_executor` (`setSessionStatus`, `annotate`, `getSessionDetails`); docs section "Moving from BrowserStack, Moon or Selenoid"
- [ ] BrowserStack upload by `url`, session and build REST (`/app-automate/sessions/{id}.json`), Playwright and Puppeteer over CDP for Moon users
- [ ] Integration in the first consumer's suite

## Phase 4.15 — Frida scripts (decision #198)

- [x] Library in the api's storage, personal and global (admins), typed parameters, `scripts.enabled` / `scripts.storage`, audit events
- [x] Launch option on `POST /api/v1/sessions` and WebDriver `holtdroid:options.scripts`, saved or inline, parameters checked and resolved into a launch list served to agents
- [x] Agent: `frida/user.ts` runner with the `Java` bridge, `params`, `console.*` to logcat; loaded into every app start before resume
- [x] UI: Scripts page with a CodeMirror editor, parameter editor and a "From tests" snippet; Frida scripts section in the launch dialog
- [x] Traffic rules (block, mock, redirect, headers, replace in bodies and SSE events, delay) and DNS rewrites as library kinds with `{{NAME}}` parameters, one launch bundle `{frida, mitm, dns}` (decision #202)
- [x] Session Scripts tab: run Frida code live or from a restart with its errors and a streamed log, edit the proxy's rules live, save both to the library; checked live on 2026-11-30: a launch with an inline replace rule (`{{T}}` filled) retitled example.com in Holtdroid WebView with the flow marked, a CNAME rewrite answered example.org, decryption turned on by itself, live Frida runs returned their output and syntax/runtime errors, and a live block rule answered 451
- [ ] JavaScript hooks on requests and responses (goja) and WebSocket message rewriting (needs go-mitmproxy to forward the hooked message)
- [ ] Phones in root mode (the provider must keep the URL across restarts)
- [x] Live check on 2026-11-30: a saved script with a required `MY_URL` rewrote Holtdroid WebView's `loadUrl` (example.com → example.org), its `console.log` in the agent's log and in logcat as `frida:url-check`. Found on the way: a second `frida-java-bridge` in the process crashes the app, Frida's `console` is read-only
- [x] Script library redesign & JS automations (decision #210): unique readable `slug` (409 on conflict, accepted across REST/WebDriver/MCP), optional `apps` package binding with `?package=` filtering, launch + in-session multi-select application across kinds, embedded `goja` `kind: "automation"` runner (`onStart`/`onReady` hooks + background `watch()` across `system`/`native`/`web` scopes over native UI & WebView CDP with back-off on active steps), live session Automation tab, and full MCP authoring/debugging tools (`scripts.get`, `scripts.save`, `scripts.delete`, `scripts.run` for `frida` & `automation`, `scripts.log`)

## Phase 4.9 — Audit log and telemetry

Make Holtdroid easy to plug into monitoring and log aggregation (Loki,
ELK, Datadog, …) and answer "who did what, when". Stays stateless: events
leave the process; the api only keeps a bounded, losable list of recent
ones for the admin page.

- [x] Audit events with a stable, versioned schema emitted as JSON lines through a dedicated `slog` logger (`"log":"audit"`), separate from debug logs, so collectors can route them: sign-in/out, session launch/stop/reap/extend, location switch, proxy on/off, clipboard writes (no content), artifact upload/delete/visibility, SSH key sync, SSH connect/disconnect and every tunnel opened (`-L`/`-R`, port), MCP token issue/revoke and tool calls. Actor, session, provider, client IP, user agent, result (decision #44; proxy and MCP events land with Phases 4.7 and 4.8)
- [x] Optional sinks besides stdout: OTLP logs, webhook (batched, retried); config `audit.*`, off except stdout by default
- [x] Metrics: Prometheus `/metrics` on a separate port (sessions active/launched/failed, slots, launch duration, APK cache hits, session-proxy and SSH connections; traffic-proxy and MCP metrics land with Phases 4.7 and 4.8), from api, provider, agent and ssh-gateway; `PodMonitor` in the chart behind a flag (decision #44)
- [x] Tracing: OpenTelemetry (`go.opentelemetry.io/otel`) across api → provider → agent with W3C trace context on the contract clients; exporter off by default
- [x] `session_events` (Phase 4.6) fed from the same audit events instead of a parallel path
- [x] Tests: audit event per action in `internal/api/api_test.go`, schema golden file; docs page "Monitoring and audit"
- [x] Audit log page for admins: bounded `audit.store` in the api (memory, optional JSON lines file; chart: data volume, tmpfs or none), ssh-gateway events forwarded to it, filters, live mode, JSON lines export (decision #48)
- [x] Names and links to the Users page for actors in the users mode
- [x] Usage page: launches, people, device time and session length from `session_events` (decision #195)
- [x] Inventory page for admins: every provider's slots with model, Android, battery, memory, storage and sensors (phones over adb, emulator nodes from the Node object plus a `node-info` DaemonSet reading `/proc` and `/sys`), maintenance holds per slot and per provider kept by the providers, `provider.maintenance` audit event (decision #79)

## Phase 4.10 — App data

Save an app's private data when a session stops and start the next session
of the same app from it (decision #49).

- [x] Agent: `/v1/app-data/export` (tar of `/data/data` and `/data/user_de`, zstd, cache optional within `maxCacheSize`/`maxSize`) and restore before the first start with uid remapping and the app's SELinux context; `CreateSession.appData`
- [x] api: save on Stop and on reap (only for sessions launched with `saveAppData`, decision #144), save on demand, `appData.storage` (default: the shared store under `app-data/`, safe from cache eviction), retention by count per user and app and by age since last use, private to the owner, `appData.export` switch, audit events and metrics
- [x] UI: App data page (list, download, delete), save choice, cache checkbox and a "Save app data when the session ends" switch (remembered, applies to quick launch too) in the launch dialog, quick launch menu on hover with the last choice remembered, "Save app data now" on the session page
- [x] Tests: api end to end with the fake provider, agent export/restore with a fake device, archive filter, pod golden
- [x] `restoring` session state with `Session.appData`, shown as its own step while the device starts
- [x] Launch queue: `queue: true` waits in a per-provider line while every slot is busy, the launch page shows it and leaving the page gives up the place (decision #57)
- [x] Launch target: **Any** provider by default (first free in `providers[]` order), or a provider and optionally one of its devices, busy ones included (they wait in line); `CreateSession.slot`; flags next to VPN locations (decision #76)
- [ ] Android Keystore keys of the app (keystore2), so apps that encrypt with them survive a restore
- [ ] External app storage (`/sdcard/Android/data/{pkg}`)

## Phase 4.12 — Server-side recordings

Record sessions on the server with what surrounds the screen, watch them in
the portal and download them as a video (decision #96).

- [x] Agent: `internal/recording` muxes the scrcpy H.264 stream into fragmented MP4 segments without re-encoding, taps the newest viewer's stream or runs its own; events (device info, WebView, status, metrics, device state, network) and logcat with recording times; thumbnail; uploads in order with retries; `/v1/recording`, `CreateSession.recording`, `StatusEvent.recording`; the fake provider records its looping screen
- [x] api: recordings in storage without a database (meta, state, keep and share markers), upload endpoint with a per-recording secret, retention by age unless kept, per-user quota that deletes the oldest unkept recordings first, share links without sign-in, logcat as one text file, audit events
- [x] UI: Recordings page (preview, keep, share, delete, storage), player with the scene (logcat, phone, app, time, device, network, load), timeline, speeds, Record in the session rail, the launch dialog's Record switch, video download rendered in the browser with a progress timeline, public `/r/{token}` page
- [x] Tests: recorder (segments start with key frames, epochs, chunks, quota), api end to end with the fake provider (record, share, keep, retention, quota, on demand, upload secret), web timeline helpers
- [x] Taps, swipes and navigation keys of the viewer in the events, drawn over the screen in the player and the video
- [x] The video download: 1296 px tall, wider for landscape and tablets with a turning phone body, the logo in a header, written straight to a file the user picks
- [x] Recording modes (always, auto, manual), the session page's recording card with markers, markers on the timeline, the coloured `.log` logcat
- [x] `.holtdroid` recording files: a streamed ZIP export, played on the `/open` page from disk without uploading or loading it whole into memory
- [x] Sound in recordings: Opus from the viewer's audio stream or a capture of its own, a track in the manifest, played in step with the video (1× only) and mixed into the rendered video and the `.holtdroid` file
- [x] Device audio and recorded sound on Android 11: AAC instead of the Opus encoder that fails there (decision #140)
- [x] Logcat in the player as selectable HTML with level and text filters, click to seek, hold while selecting; stats as HTML cards in an Android look, the video download keeps the canvas scene in the same style
- [x] The WebViews' DevTools in recordings (decision #112): the agent's own CDP client per page records requests with headers, bodies and timing, console messages and exceptions, WebSocket and EventSource frames (media streams counted, not stored); the player's Network, Console and WebSockets tabs follow the timeline, show JSON as trees and every time found in it against the device clock; HAR download; the video download leaves logcat out
- [x] Every DevTools target in recordings (decision #114): an always-on browser-level CDP connection auto-attaches tabs, iframes and workers paused until set up, knows sockets opened before the recording; Socket.IO, SignalR, SSE and JSON Lines messages parsed into trees
- [x] Recording links with the moment, the tab and the open item (decision #115); time chips against the playhead; text in binary frames
- [x] Live WebSockets tab on the session page with markers at a frame's time; recording page with the session's cards and a DevTools-style tools panel; video with an opening card and a compact column; preview before the nearest touch (decision #117)
- [x] Cache tab in the player and on the session page (decision #154): timestamps and changing values in URLs, missing or contradicting caching headers, Cloudflare and other CDNs' statuses checked against them, repeated downloads with the bytes they cost, Disable cache noticed; the agent streams finished requests live without bodies and merges the ExtraInfo headers
- [x] ~~Images and SVG tabs in the player and on the session page (decisions #156, #158, #159)~~: removed again (decision #183)
- [ ] Logcat filter for the app's own processes in the player

## Phase 4.13 — Pixel perfect

Lay design mockups over the screen and find where the app differs (decision #106).

- [x] api: references per user in storage (`pixel-perfect/`), upload with type and size checks, rename, placement and ignored areas, delete, per-user quota with role and user overrides, retention by last use, audit events
- [x] UI: the Pixel perfect tab (library with paste from the clipboard and drop, quota), overlay over the screen with opacity, difference and invert blends, Move with drag and arrow keys, freeze frame
- [x] Comparison in the browser: pixelmatch, regions, guesses (shift, colour, missing, extra), motion mask for video under the interface, ignored areas; side by side, swipe, onion skin, difference and per-region crops; PNG report with the logo
- [x] Tests: api end to end (upload, other users, update, quota, retention), web geometry and diff helpers
- [x] WebView pages through their own CDP connection (decision #107): the page placed on the screen by matching its screenshot, differences named by element with selector, CSS shift and styles, highlighted on the device; video, canvas and frames skipped
- [x] SVG references drawn at the size needed, Copy as SVG pasted as text, small thumbnails for the list (decision #109)
- [x] Native views from `uiautomator dump` through the agent (`GET /v1/device/ui`): differences named by view with resource id, text and size in dp, outlined over the screen (decision #138)
- [x] Figma import by frame link with the server's or the user's token: SVG or PNG 3×, layers with boxes, fills, fonts and auto layout; differences name the layer, its implementation and how far it is off in dp; update in place (decision #139)
- [x] New tab: toolbar with the reference list, Layout / Components / Differences tabs and a settings menu; work area (screen, insets in dp read from the app window, drawn) that the reference is fitted to and the comparison is limited to; column and baseline grids and guides on rulers with snapping; presets saved per user (decision #147)
- [x] Pixel perfect on recordings: the frame at the playhead, recordings keep the device's screen; session tool tabs get icons (decision #152)
- [x] Figma components keep instances, small parts and lists or grids whole; live hint only for large image or video fills (decision #149)
- [x] Figma frames always as PNG, no format to choose (decision #148)
- [x] Figma frames as PNG 4× by default, up to 20 components rendered on their own and redrawn in the browser without the hidden ones, which the comparison skips (decision #145)
- [x] Figma tokens saved with the account, encrypted with a key derived from `auth.sessionKey` (browser storage with an in-memory database); guide on the account and Pixel perfect pages; the Pixel perfect page for references, quota and the tab's defaults (decision #141)
- [x] Simplified (decision #201): pictures of the screen about once a second with pause, the reference fitted inside a padding that starts as the system bars (`GET /v1/device/insets`), opacity and blends, a loupe, marked areas, one large JPEG export; comparisons saved into the recording and shown on its Pixel perfect tab. Figma, the overlay, the work area, automatic differences and comparisons at the playhead removed
- [ ] Try it on a redroid session with an app over a video

## Phase 5 — Packaging and docs

- [x] Helm chart: add provider-emulator, RBAC, NetworkPolicy, prepull DaemonSet, values for nodeSelector/tolerations/slots/resources
- [x] Release workflow: amd64 session image
- [x] Docs site content: install with Helm, Slack app setup, VPN providers, secrets backends, forward-auth examples (Authelia, oauth2-proxy), architecture, publishing builds into a source, writing a provider, troubleshooting (KVM, ARM translation, Frida)
- [x] Docs deployed to GitHub Pages
- [x] WebView test browser with presets, unlocked DevTools and adb control ([holtdroid/holtdroid-webview](https://github.com/holtdroid/holtdroid-webview), decision #62), documented under Tools
- [x] Interactive guides for testers and developers in English, Russian and Ukrainian: a player over scenes drawn with the portal's components (decision #162)
- [x] API reference pages for the portal and the device agent in the docs, rendered from the OpenAPI documents (decision #226)
- [x] Docs overhaul (decision #225): English only, Get started with platform tabs and six months of Chromium in `compose.yaml`, Requirements and sizing, Use cases, Reference (CLI, client, REST API), CI recipes, Operations (exposing, upgrading, backup, disk usage, uninstall), FAQ and glossary

## Phase 6 — First deployment

- [x] Deploy to the maintainer's cluster via Argo CD + the Helm chart (portal with fake devices; see status.md)
- [x] Switch that deployment to `provider-emulator` + a Slack sync into an S3 source (2026-10-17; S3 and GitHub syncs too)
- [x] A shared VPN gateway for that deployment: the homelab `vpn-gateway` (namespace `downloads`) got SOCKS users `holtdroid-{bd,kz,lv,no,pl,ua}` (all its NordVPN endpoints; Bangladesh was added for Holtdroid) (see status.md)
- [x] Wire those locations into the deployment's `provider-emulator` values (outbounds with the password from `secret/vpn` → `socks_holtdroid_password`, `vpn.resolver`, `vpn.direct` as the maintainer wants)
- [ ] Fix whatever reality finds; feed it back into docs
- [x] Elastic slots for node autoscalers, scale from zero, arm64 session nodes on Kubernetes, a warm reserve and docs for EKS and GKE (decision #246)
- [ ] Run elastic mode on a live EKS and a live GKE cluster; confirm binder on GKE's Ubuntu image

## Phase 7 — Physical phones

Design: architecture.md "Physical devices" (threat model and
mitigations). A phone outlives its sessions, so protecting it is part of the
feature, not a follow-up. Record the final choices in decisions.md.

- [x] `provider-physical` without root (decision #67): inventory of USB phones from the config (serial, label, model from `getprop`), slots = phones with `SlotCapabilities`, one in-process agent per session, sessions and pending resets in a state file and resumed after a restart, reset after a session (uninstall, device settings, adb forwards)
- [x] Phone agent without root: scrcpy screen, audio and clipboard, install and other builds, DevTools for debuggable builds, launcher instead of Frida, phone boot that follows `adb get-state`; the session page reads `session.capabilities` (DevTools hint, no ADB, no app data save)
- [x] `images/physical.Dockerfile`: `ghcr.io/holtdroid/holtdroid-physical:<sha>` with adb (platform-tools), scrcpy-server, sing-box and the Holtdroid Tunnel APK pinned by checksum, distroless, non-root, `HOME` (adb keys) and the state file in `/var/lib/holtdroid` (decision #70)
- [x] Helm chart (decision #78): `providers.physical` pinned to the phones' node on its host network, privileged with `/dev/bus/usb`, a host directory for the state and adb's key, one Service for agents and tunnels, the api's `providers` entry
- [ ] `quarantined` state for phones that failed verification
- [x] Root mode per phone (decision #80, through Magisk `su`): Frida (DevTools for release builds), system language and clock, battery, app data, fake GPS and timezone that follow the VPN location, hide root from the app (Magisk DenyList), a transparent sing-box tun with an egress health-gate, and a calls lockdown; chosen by a `root` flag. Still open: the network-speed profile (the A05 kernel has no `sch_netem`)
- [x] VPN on phones over USB (decision #69): Holtdroid Tunnel (VpnService, own repository) to `adb reverse` to a per-session sing-box on the host with the `vpn` locations; radios off, tunnel re-checked every poll
- [x] Filtering ADB proxy on `/tunnel/adb` and `/adb` for phones (decision #68): device side of the adb protocol in the agent (`agent.ADBProxy`), every `OPEN` service checked and replayed through `host:transport:<serial>` with classic flow control; always refuse `reboot:` (any mode), `root:`, `unroot:`, `remount:`, `tcpip:`, `usb:`, `sideload:`, `*-verity:`, `reverse:`, forwards to frida-server (27042/27043); `adb.shell: full | allowlist | off` (phones default to `allowlist`); table-driven tests per service string, end-to-end with `adbproto.Client` and a real `adb` server (skipped without platform-tools) against the fake device
- [ ] Device-owner app (DPC): provisioning script, user restrictions (accounts, factory reset, safe boot, users/profiles, OEM unlock), allowed accessibility services and IMEs, enterprise FRP with the operator's account, reset-password token and `resetPasswordWithToken`; never `testOnly`, never `DISALLOW_DEBUGGING_FEATURES`
- [ ] Root kept from users: Magisk denies su to the shell uid, frida-server started by a Magisk boot script with token auth and reachable only through the agent; root watchdog re-asserts `adb_enabled`, USB functions and Developer options
- [x] Cleanup before and after sessions against a baseline recorded when the phone is first seen free (decision #71): uninstall new packages, `install-existing` removed ones, clear launcher apps' data, close recents, wipe `/sdcard`, restore changed settings, radios off and Wi-Fi networks forgotten with VPN, park after a session (battery saver, lowest brightness, screen off); no battery simulation on phones
- [x] Device owner in Holtdroid Tunnel (decision #77): restrictions (accounts, reset, users, calls/SMS, Wi-Fi/Bluetooth/VPN config, unknown sources), keyguard off + PIN reset token, always-on VPN with lockdown, system updates postponed and updaters hidden, dialer/SOS hidden, soft kiosk (lock task with home and recents, Settings/dialer/stores left out), adb watchdog; the agent drives it per session
- [ ] Verification after cleanup (no accounts, admins, users; device owner and watchdog alive; OEM unlock off; adb reachable); failure → `quarantined`, admin action to re-check or release
- [ ] Evaluate an ephemeral secondary user per session instead of in-place cleanup
- [ ] Host: USB hub with per-port power (`uhubctl`) for remote power-cycling, `fastboot reboot` for phones stuck in the bootloader; no wireless ADB in production
- [ ] Docs: phone preparation (OEM unlock off, Magisk, DPC provisioning, FRP account), `adb.shell` policy and residual risks for operators

## Phase 8 — Redroid sessions (decision #82)

Goal: several Android devices per node instead of one emulator per node.

- [x] Image `ghcr.io/holtdroid/holtdroid-redroid` (own repository): redroid 15 with Codec2 software encoders on gralloc BLOBs, `libndk_translation`, a cgroup init wrapper for privileged pods
- [x] `provider-emulator` renders redroid Pods (`android` + `agent` + `vpn`), `slotsPerNode` and per-node `slots`, slot ids `<node>-<n>`, Android and agent resources; AVD, VirtualGL and the emulator console removed
- [x] Agent: adb over TCP with reconnects, `adb root`, frida-server reached at `127.0.0.1:27042`, launches from the device found by polling instead of spawn gating (gating stops every process of the node), GPS and battery without a console, the `android` container's cgroup in the metrics bar, GPS and time zone that follow the VPN location
- [x] VPN without `auto_route`: policy routing added by the agent inside Android, root traffic direct, the agent's IP check through the sidecar's mixed inbound
- [x] Per-app default VPN location (`vpn.locations[].defaultFor`, decision #137)
- [x] Session image slimmed to the agent, adb, frida-server and scrcpy-server; the pre-pull DaemonSet pulls the redroid image as an image volume
- [x] Verified on a k3s node in a scratch namespace: boot in about 6 s, install, the app under Frida, VPN egress through the gateway
- [x] Isolation on dedicated session nodes (decision #83): egress NetworkPolicy (DNS, the api and the internet only; LAN, nodes and other Pods unreachable from Android), the agent container unprivileged, users' ADB behind `redroid.shell` (allowlist by default, no Terminal tab), Android init kept off the node's sysctls
- [x] Screens picked at launch (presets of popular budget phones; `redroid.screens`) with emulated display cutouts; Android version picked at launch (`redroid.versions`, one image tag per version)
- [x] Verified on the live deployment on 2026-10-25 (sessions on k3s-3: boot, install, Frida, DevTools target, screenshot, metrics, location switch, egress policy); clipboard, audio, app data and the ADB tabs still to be tried by hand in the browser
- [x] WebView versions at launch (decision #88): holtdroid-redroid re-signs the built-in WebView with Chromium's debug key, `holtdroid-webview-sync` keeps x86_64 Chromium snapshot builds per milestone in a catalog, the api offers them (`webview.storage`, `GET /api/v1/webviews`), the agent installs the chosen one before the app, DevTools fall back to the Canary commit's frontend
- [x] Network conditions through `tc netem` on the tun (decision #93): named networks and scenarios over time (`internal/netem`), `ifb` for downloads, offered with VPN locations
- [x] Network regions (decision #132): a Network tab next to DevTools; regions add round trips to CDN edges (Cloudflare, Fastly, Google ranges and DNS) and to a server location on top of the access link, minus the session's own route measured through the VPN sidecar; backends behind a CDN take the servers' path
- [x] The session's route is measured all the time (decision #134): round trips to the CDN edge and every server location each minute, the bandwidth at start and after a location change; the Network tab marks networks and regions the route spoils
- [x] Wildcard backends matched by the device's DNS answers (decision #135); the list is remembered per app in the browser
- [x] The route is measured from the agent's start and cached per provider and location in the api, seeding new sessions; backends are kept per user and app in a persistent database, else in the browser (decision #136)
- [x] Device controls checked on Android 11–15 (decision #101): lock screen through a fabricated overlay (PIN on 11), Wi-Fi and mobile data as virtual radios shown to the app through Frida, battery present, brightness on the shade's gamma curve, GPS for uid 0 and through `Geo.java` on 11, no clock changes on redroid
- [x] Android 16 on the nodes' mainline kernel (decision #171): holtdroid-redroid's `16` image with shims for netbpfload, netd's BPF map and ashmem on memfd; checked on the live deployment on 2026-10-29 (an ARM-only app under Frida, DevTools target, encoding, lock screen, battery, brightness, GPS, time zone, locale, Wi-Fi and mobile data toggles)
- [ ] Android 16: check screen rotation and the simulated Wi-Fi once the nodes load `mac80211_hwsim` again (it was loaded on none of them on 2026-10-29)
- [x] A real Wi-Fi on redroid (decision #105): `mac80211_hwsim` radios per session, the emulator's Wi-Fi HAL and wpa_supplicant in holtdroid-redroid, an access point in a router namespace, Ethernet hidden by an RRO, mobile data as a second uplink; status bar and quick settings show Wi-Fi
- [x] Gesture navigation on redroid by default, switchable to the three buttons in the display card (decision #110)
- [ ] redroid's status bar shows mobile data instead of Ethernet when only mobile data is on (no telephony stack)
- [ ] The session wallpaper on redroid: find why attaching to `system_server` after the install breaks frida-server
- [x] A quiet redroid home (decision #126): logo wallpaper and no search bar through holtdroid-redroid overlays, only the app under test on the home screen, browser clipboard without SystemUI's preview on 13+ (`Clip.java`, scrcpy as the fallback); checked on 11 to 15
- [x] Android container without `privileged` (decision #173): 22 capabilities, Docker's default seccomp profile plus `userfaultfd`, devices from the `holtdroid session-devices` NRI plugin, holtdroid-redroid's init files trimmed to the same capabilities; `redroid.privileged` for runtimes without NRI
- [ ] A session's root that can't reach the node: user namespaces were tried and dropped (decision #83), and the unprivileged container still holds `CAP_SYS_ADMIN` (decision #173); next candidates are token-authenticated frida-server and a non-root adbd for users
- [x] DNS tab (decision #133): the agent answers the device's DNS behind the sidecar, with a live log, rewrites (address, block, CNAME, NXDOMAIN; exact and `*.` names), a TTL limit, clearing Android's cache, `dns` events in recordings and per-user saved sets in the api's database
- [ ] DNS log and rewrites on physical phones (their sing-box runs on the host, `RenderProxy`)
- [x] Routes tab (decision #151): the device's connections from the sidecar's clash API, live and as `connection` events in recordings; servers placed by country and ASN (DB-IP Lite in the api image) with CDN edges marked; flags for a far server, no connection reuse, traffic past the VPN and plain HTTP; DNS answers placed and far ones marked; WebView timings per name in recordings
- [x] Connections as they open and close from sing-box's `api` service on redroid, so short ones aren't missed; phones read the clash API every 250 ms (decision #153)
- [x] CDN addresses show anycast and the site that answered (Cloudflare's /cdn-cgi/trace from the agent, CDN headers in recordings) instead of the registered country (decision #157)
- [ ] Trace a server's path from the session's exit through an outside measurement service (RIPE Atlas, Globalping), off by default (decision #151)
- [x] A replaced microphone on redroid (decision #146): `Mic.java` routes every recording to a remote submix through an AudioPolicy; the agent feeds it a line-up tone, beeps, pink noise, a file from the user's media library (`media.quota`, 5 GiB) or the browser's microphone; checked on Android 11 and 15
- [x] A camera on redroid 13–15 (decision #155): holtdroid-redroid's own AIDL camera HAL (lazy on 15), fed by the agent over `@holtdroid-camera` with a test card, black, an image or a video from the media library, or the browser's camera; nothing renders while no app has the camera open
- [ ] A camera on Android 11 and 12 (a HIDL camera provider)
- [x] Spike: hardware H.264 encoding on redroid through VA-API (redroid-hwenc) — measured on 2026-12-03, no-go for now (decision #223)
- [x] Session Pods start from pre-pulled `repo:tag@digest` images with `IfNotPresent`, published once the prepull DaemonSet has them on every node; the DaemonSet no longer re-pulls moving tags (decision "Session Pods use pre-pulled image digests")
- [x] Devices draw at 30 Hz unless a launch asks for 60 (`redroid.refreshRates`, **Smooth 60 Hz**), viewers default to 30 fps, and unwatched recordings encode a lighter `recordings.stream` (decision #227)

## Phase 9 — Portal redesign (decision #184)

- [x] Design tokens for light and dark, Inter + JetBrains Mono, restyled shared primitives, `stage-*` retired
- [x] Floating bottom dock instead of the header, running-device chips with hover cards, ⌘K command palette, docs link with `#returnUrl`
- [x] Apps page, launch configurator and starting pipeline (decisions #185, #186)
- [x] Session page redesign: header with idle bar, record/share/extend/stop; Device panel with grouped collapsible rows; stage toolbar; screen-state cards (screen off, locked, reconnecting, crashed, closed); tools card with a More menu (decision #187)
- [x] Network picker modal (Networks / Scenarios / Region) with scenario steps and the live step (`steps`, `burst`, `networkStep`, `networkStepSince`)
- [x] Recordings list and recording player with lanes, Findings and quick marker (decision #188; timeline superseded by #192)
- [x] Recording timeline on one track with change icons and markers; wider tools column with a More menu and a narrow Routes table (decision #192)
- [x] Record screen on/locked as a recording event
- [x] Inventory page (capacity bar, per-node cards with slot tiles and CPU, memory and temperature meters, longest-running sessions)
- [x] Users, Audit, Account, Computers, App data, Pixel perfect and sign-in screens restyled with the shared page components
- [x] `Slot.group` filled by the emulator provider (decision #189)
- [x] Fake provider reports screen and Android capabilities for `make dev` (decision #190)
- [x] Docs site on the same tokens and dock (decision #191)
- [ ] Guide scenes still drawing the old session layout (session-tour, app-actions, crash, bug-report, device-settings, vpn, gps) and the session part of `start/introduction.mdx`

## Phase E — Reusable packages for Molo (decision #228)

- [x] Wave 1: `contract`, `session`, `provider/docker`, `provider/fake`, `vpn`, `hostinfo`, `secrets`, `storage`, `telemetry`, `audit`, `mcpfmt`, `apk` moved out of `internal/` without behaviour changes; ssh-gateway APIs and the tunnel protocol in `internal/contract/sshgw`; `contract.ShellPolicy`, `session.ValidDexopt`; `internal/publicapi` test; `CHANGELOG.md`
- [ ] `apidiff` against the last tag in `make check`, failing on a breaking change without a CHANGELOG entry
- [ ] `doc.go` in every public package
- [x] `contract.Version` (provider capabilities and agent status) and the public `agentproxy` the api's session proxy now uses (decision #229)
- [x] Devices in the Provider contract (decision #229): optional `contract.DeviceProvider` with `/v1/devices` (put, list, get, delete, start, stop), implemented in `provider/docker` (named data volume kept across runs) and `provider/fake` (in memory); runs are device-mode sessions
- [x] Agent device mode (decision #229): a session without `artifactUrl`, `artifactRef` and `package` installs and launches nothing, leaves the home screen alone and always resumes
- [x] Device screen as the `@holtdroid/device-screen` workspace package in `web/packages/device-screen` (decision #230): headless hook, canvas component with an imperative handle, audio and stream helpers; the portal consumes it as `workspace:*`; consumers take it from the Go module of the same commit
- [x] Device snapshots (decision #233): create, restore and delete on a stopped device (`DELETE /v1/devices/{id}/snapshots/{snapshot}` is new); `provider/docker` copies the data volume into a labelled snapshot volume with a helper container of the session image, `provider/fake` keeps them in memory
- [x] Spike: changing a device's refresh rate at runtime (Molo §12a) is a no-go below 20 Hz; idle devices turn the screen off instead (decision #234)
- [x] Snapshot sizes, a disk guard and export/import (decision #236): `holtdroid.snapshot-size` measured before the copy, `snapshots.minFree`/`minFreePercent` → 507 (`contract.ErrNoSpace`), `GET …/snapshots/{snapshot}/export` and `POST …/snapshots/import` with a zstd tar and a manifest, checked on import; `provider/docker` through the Engine archive API, `provider/fake` in memory
- [x] provider-docker on a network the api doesn't trust (decision #242): bearer token, TLS, agents proxied under `/agents/{id}`, and a relay over a connection the api opens for the agents' internal requests
- [x] SSH tunnels to agents of a provider with `publicURL` (decision #244): the api proxies the ssh-gateway's tunnels to the provider's `/tunnels/{id}` with its token
- [ ] Image updates with a health gate; reconcile of device runs after a Docker host reboot; btrfs/reflink snapshots of a running device; retention (Molo P2)
- [ ] `doctor`
- [ ] `contract/conformance` (also listed in Phase 1)

## Later

- [ ] Speed and bearing on the faked GPS location (not settable through `cmd location`)
- [x] Docker-only deployment & ARM64 / Apple Silicon macOS (decisions #207, #208): `session` shared with `provider-emulator` (arch-aware ABIs), `provider-docker` (Docker Engine HTTP API v1.44, session state in container labels + optional `stateFile`, automatic GPU `guest` fallback, VPN sidecar via `network_mode: container:` and `/archive` config upload, async image pull), multi-arch `linux/amd64,linux/arm64` `holtdroid-session` and `holtdroid-redroid` (Android 12–16 `_64only`; Android 11 `amd64`-only), `deploy/docker/compose.yaml` (local volumes, `auth.mode: none`, Chromium + Holtdroid WebView sync), `deploy/docker/lima-holtdroid.yaml` for macOS, and docs (`start/docker`, `configuration/docker`, [docker-compose.md](docker-compose.md))
- [ ] More sync jobs (CI artifacts) writing the source layout
- [ ] Listing cache for very large buckets (today every request lists the store)
- [ ] `.apks` / `.xapk` split APK support
- [ ] DevTools capture via `mxschmitt/playwright-go` (`ConnectOverCDP` to the agent's CDP proxy): page snapshots, screenshots, HAR and traces of WebViews, exposed in the UI and as MCP tools. Check first whether plain CDP from Go covers it — playwright-go downloads a Node driver, which the distroless image doesn't have
