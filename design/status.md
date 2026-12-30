# Status and handoff

Snapshot for whoever continues the work — human or agent. Update the
"Where things stand" and "Next steps" sections whenever a phase moves; the
rest changes rarely.

_Last updated: 2026-12-30._

## Where things stand

**Works today** (deployed at https://holtdroid.homelab.example, see "Maintainer's
deployment"):

- **Elastic mode for node autoscalers** (decision #246, 2026-12-30, unit tests plus a manual run on an arm64 Ubuntu 24.04 VM with k3s and no binder: launch with no matching node, the node labelled later, modules installed by the chart, Android 15 ready and streaming; 36 s from launch to ready on a warm node; spare Pods preempted, the start timeout final): the emulator provider's `mode: elastic` offers `slots` devices bound to no node, so Karpenter, Cluster Autoscaler or GKE add nodes for Pending session Pods, also from zero; `arch` (arm64 nodes on Kubernetes), `elastic.spare`, `sessionDevices.kernelModules`. Docs: Capacity and autoscaling, AWS, Google Cloud. Not run on a live EKS or GKE cluster yet. The maintainer's deployment doesn't use it. The run also found that nodes without a GPU had a black screen on Kubernetes: the session-devices Pod couldn't see `/dev/dma_heap`, now mounted when `redroid.gpu` is empty (#238).
- **provider-docker on an untrusted network** (decision #242, 2026-12-09, unit and end-to-end tests through `httptest` TLS servers): provider-docker's `publicURL` (agents proxied under `/agents/{id}`), `token`, `tls` and `relay.listen`; the api's `providers[].token`, `ca`, `internalURL` and `relay` (a WebSocket with yamux the api keeps open, carrying agents' internal requests back). No connection starts on the provider's side; browsers' cookies and tokens never reach it. SSH tunnels (`holtdroid connect`, SSH ADB, published ports) go gateway → api `/internal/tunnels/{provider}/{id}` → provider `/tunnels/{id}` with the token (decision #244).

- **Public Go packages for Molo** (decision #228, 2026-12-03, phase E wave 1): `contract`, `session`, `provider/docker`, `provider/fake`, `vpn`, `hostinfo`, `secrets`, `storage`, `telemetry`, `audit`, `mcpfmt` and `apk` live at the module root and can be imported by other modules; the ssh-gateway APIs and the agent tunnel protocol moved to `internal/contract/sshgw`, `ShellPolicy` to `contract`, `ValidDexopt` to `session`. `internal/publicapi` fails `make test` when a public package exposes an internal type; `CHANGELOG.md` holds the versioning rule. No behaviour change. Next in the phase: `apidiff` in CI, `doc.go` files, `doctor`, `contract/conformance`.
- **Device screen package** (decision #230, 2026-12-03, phase E): the scrcpy player, input, audio and stream helpers are the bun workspace package `@holtdroid/device-screen` in `web/packages/device-screen` (headless hook `useDeviceScreen`, bare `DeviceScreen` canvas with an imperative handle, `LiveScreen`); the portal consumes it as `workspace:*` with no behaviour change. No npm release: Molo takes the sources from the Go module of the same version.
- **Runtime refresh rate: no-go** (decision #234, 2026-12-04, spike on Android 15 in Lima): the rate stays a boot argument; SurfaceFlinger's backdoor lowers it at runtime only to 20 Hz or more, so idle devices turn the screen off (`screen-off` action, 0.3 % CPU, ~30 ms back) and `eco` devices boot at a low rate. No code change.
- **Snapshot sizes, disk guard, export/import** (decision #236, 2026-12-04, unit and contract round-trip tests plus the `dockerlive` test on Lima: owners, modes, setgid directory, root owner, hard and symbolic links survive export → import → restore): Docker snapshots carry `holtdroid.snapshot-size` (`du -sb` before the copy); a snapshot or import that would leave less than max(`snapshots.minFree` 5Gi, `minFreePercent` 10 %) free answers 507 (`contract.ErrNoSpace`); `GET /v1/devices/{id}/snapshots/{snapshot}/export` and `POST /v1/devices/{id}/snapshots/import` move a zstd tar led by a `.holtdroid-snapshot` manifest, imports checked for paths, links, device nodes and setuid and capped by `snapshots.maxImport` (413). No encryption (Molo's job), no extended attributes.
- **Device snapshots** (decision #233, 2026-12-03, unit and contract round-trip tests, plus a manual run of the Docker copy on a local Docker host): create, restore and delete (`DELETE /v1/devices/{id}/snapshots/{snapshot}` is new) on a stopped device, 423 while it has a run; `provider/docker` keeps each snapshot as the labelled volume `holtdroid-snapshot-{device}-{snapshot}` copied with `cp -a` by a helper container of the session image, `provider/fake` in memory. No live snapshots, no btrfs yet.
- **Persistent devices, device mode, `contract.Version`, `agentproxy`** (decision #229, 2026-12-03, unit and contract round-trip tests only, not deployed anywhere that uses it): the Provider contract's optional Devices extension (`/v1/devices`, 501 where unsupported) in `provider/docker` (volume `holtdroid-device-{id}` kept across runs, spec in its labels, changes in `stateFile`) and `provider/fake`; a run is a device-mode session (no APK, no home screen edit, always a resume, app actions 501); `contractVersion` in provider capabilities and agent status; the api's session proxy now goes through the public `agentproxy`. The portal doesn't offer devices; reconcile after a host reboot is open.
- **Cheaper sessions: 30 Hz devices and a lighter recording stream** (decision #227, 2026-12-03): `redroid.refreshRates` (default `[30, 60]`) replaces `redroid.fps`; `refreshRate` on launch (API, MCP, the launch dialog's **Smooth 60 Hz**), `capabilities.refreshRates` and `capabilities.refreshRate`, the `holtdroid/refresh-rate` annotation / label. The recording's own stream follows `recordings.stream` (1024 px, 15 fps, 1 Mbit/s) through `RecordingTarget.Stream`; viewers that send no `maxFps` get 30. Measured on k3s-1: 30 Hz −0.5 core per busy session, the recording's own stream was 0.8–1 core per unwatched session; with a live-dealer game a session with a viewer cost ~2.7 cores and two saturated the node.
- **API reference** (decision #226, 2026-12-03): `docs/src/pages/api/` renders `/api/` and `/api/agent/` from `web/openapi*.json` (generated by `make openapi`, also in `.github/workflows/docs.yml`) at build time (`docs/src/lib/openapi.ts`, tests next to it), in the landing style with the bottom dock; linked from the Reference sidebar, the REST API page and the footer.
- **Docs overhaul** (decision #225, 2026-12-03): English only (`/ru/*` and `/uk/*` redirect), wider pages, segmented Tabs and collapsible code (`docs/ec.config.mjs`), a Get started page with platform tabs (macOS Apple Silicon / Intel, Linux x86_64 / arm64, Kubernetes, no-Android demo), Requirements and sizing, new Use cases, Reference and Operations pages, FAQ and glossary. `deploy/docker/compose.yaml` now syncs six months of Stable Chromium (one build per milestone) with the new `holtdroid-chromium-builds-sync` filters `stableOnly`, `newestPerMilestone` and `arches` (holtdroid-sync `96ef913`) and sets `webview.storage`; the Lima VM disk is 100 GiB.
- **Custom domain `holtdroid.dev` & `/chromium-builds/` catalogue** (decision #209): docs canonical domain migrated from `holtdroid.github.io` to `https://holtdroid.dev/` (portal `docsUrl`, `Chart.yaml`, `CNAME`, `robots.txt`, sibling repos including `holtdroid-webview` `Catalog.kt`, and GitHub org/repo homepages), with `/chromium-builds/` and per-milestone pages (`/chromium-builds/83/`–`/chromium-builds/159/`+) built directly in `docs/` (`docs/src/pages/chromium-builds/`) and indexed in the unified sitemap.
- **Docker Compose / `provider-docker` + ARM64 / Apple Silicon** (decisions #207, #208; unit, contract round-trip and live end-to-end verification on Apple Silicon Lima across Android 12–16): runtime-neutral `session` spec shared with `provider-emulator` (arch-aware ABIs: `arm64-v8a` on `arm64`), `holtdroid provider-docker` talking to Docker Engine API v1.44 over plain `net/http`, automatic GPU `guest` fallback when `/dev/dri/renderD128` is missing, `HOLTDROID_CONTAINERID` cgroup metrics in `agent`, multi-arch `linux/amd64,linux/arm64` `holtdroid`, `holtdroid-session` and `holtdroid-redroid` (Android 12–16 `_64only`; Android 11 `amd64`-only), `deploy/docker/compose.yaml` (local volumes, `auth.mode: none`, `holtdroid-github-sync` for Holtdroid WebView + Chromium `x86_64`/`arm64`), `deploy/docker/lima-holtdroid.yaml` for macOS, and docs (`start/docker` in EN/RU/UK, `configuration/docker`).
- **Lighter screen streams** (decisions #220–#224, checked live on 2026-12-03): the portal streams 936p at 30 fps by default, in whole 16-pixel macroblocks (928×1648 on Classic 16:9), and the encoder is told the real frame rate, so a 4 Mbit/s stream gets 4 instead of 2; viewers with the same settings share one scrcpy server, and a recording takes over the newest H.264 viewer's stream instead of encoding its own; checked live with two viewers on one encoder, a third with other settings on its own, and the recording's own stream back once they left. Load test on k3s-1 (6 cores, 31 GiB, UHD 630) with Chromium running WebGL Aquarium in every session: 3 sessions saturate the CPU (29–49 fps each instead of 60, about 2.2 GiB per session), so the slot limit stays 3; WebGPU has no adapter (`requestAdapter()` returns null). Hardware encoding is a no-go for now (#223): redroid-hwenc cut a 936p stream's encoder from 0.98 to 0.22 cores and held 1080p/60, but with three sessions the GPU's render engine saturates and every stream stays below 30 fps, and its output needed fixes for buffer layout, rate control and key-frame flags. holtdroid-redroid now joins the simulated Wi-Fi during boot, leaves unused system packages out of user 0, skips first-boot dexopt and the netd iptables and servicemanager overhead: `boot_completed` 5–11 s after init on Android 11–16 (was 8.6–25.8 s); live sessions reach ready in 14–16 s on Android 11, 13, 15 and 16 (was 22 s). One session, the first after the redroid 16 image changed, took 178 s and wasn't reproduced; its Pod's logs were gone.
- **Faster redroid starts** (decision #213, measured live on Android 15 on 2026-12-03): the home screen edit finds Launcher3's per-grid `launcher_<grid>.db` (it waited 10 s for `launcher.db` on every start and never edited the home screen), `sys.boot_completed` is polled every 500 ms (an on-device loop every 0.1 s since decision #218), and `redroid.dexopt` (default `skip`, `verify` on Android 11) installs without dex2oat; `skip` checked live on 11 to 15. The agent waits for Android's default network before it starts the app, since the simulated Wi-Fi comes up about 7 s after boot. 24 s → 14 s from Pod creation to ready before that wait.
- **MCP server & Agent Skill** (decision #205, checked through unit/integration tests and `fake` provider; live `/api/v1/mcp` checked): stateless Streamable HTTP MCP endpoint at `/api/v1/mcp` (`holtdroid_discover`, `holtdroid_inspect`, `holtdroid_act`; `mcp.enabled: true` and `mcp.allowADB: true` by default), `mcp` access-token scope, agent batch actions/logcat/CDP/`adb.run` helpers + `/devtools/{socket}/json/{version,list}` & `/browser`, UI formatter/diff/selector engine (`mcpfmt`), local stdio bridge `holtdroid mcp` / `holtdroid token` / `holtdroid skill install`, dedicated `/mcp` dock tab (with per-client setup & token management, duplicated in `/account`), stateless login-free live session watch links (`/watch/<token>` via `POST /api/v1/sessions/{provider}/{id}/share`, `watchUrl` returned on `sessions.launch`/`sessions.status`, **Share** button, compact `< 960px` phone-only view with `"Widen window to see all tools"` hint, and docs Hero `04 AI agent` demo), and `skills/holtdroid/` + docs in EN/RU/UK.

- Redesign foundation (decision #184): the token set for light and dark
  from the design boards, Inter and JetBrains Mono, restyled Button, Badge,
  Tabs, Card and Input, the floating bottom dock in place of the header
  (running-device chips, **+** launch, search, docs link with
  `#returnUrl`), and the ⌘K command palette. Checked through types, lint
  and tests only.
- Page redesign (decisions #185–#191), checked through types, lint and
  tests only:
  - Apps page: app tiles whose Launch is a quick launch, Pinned and All
    apps sections with an Upload APK tile, Recent recordings as one row, a
    devices chip that opens the slot ticks and running sessions (decision
    #214); the one-screen launch configurator with a live preview and the
    All devices picker; the start pipeline card.
  - Session page: Device panel rows, stage toolbar, screen-state cards,
    tools card with More. Network conditions moved from a tab into a picker
    that shows scenario steps and the live step from the agent. Guide
    scenes other than the network guide still show the old layout.
  - Recordings: list rows, player with header actions, side cards, stage,
    Findings tab and a one-track timeline (#192); the agent records `screen` events;
    `RecordingView.owner/ownerName/markers`.
  - Inventory: node cards built from `Slot.group` and HostInfo, a capacity
    bar and a longest-running table. Users, Audit, Account, Computers, App
    data, Pixel perfect and sign-in are restyled with
    `components/page.tsx`. The fake provider offers the `classic` screen and
    Android 15, 14 and 13.
  - Docs site: the portal's tokens in light and dark with Inter and
    JetBrains Mono, the bottom dock on every page (search, language on guide
    pages, theme, GitHub, **Open the portal** when opened from the portal
    with `#returnUrl`), the restyled sidebar, page titles with breadcrumbs,
    the new guide player, and the landing (decision #193): a hero that plays
    a launch in the portal's own components, a feature bento, recordings,
    sources, tools, a comparison, developers and operators sections, with
    CSS motion that pauses off screen and rests under reduced motion. The
    guide portal scenes still need to be updated to the redesigned pages.
  - Docs search and agents (decision #194): `robots.txt` with the sitemap,
    `llms.txt` (summary plus an index of every English page),
    `llms-full.txt`, `llms-small.txt` and per-audience sets, JSON-LD and
    a keyword title on the landing, an `og:image` on every page, and a
    comparison page (`compare/overview`, was `start/alternatives`) for "alternative to" searches.
- A replaced microphone on redroid (decision #146): the session page's
  Microphone card plays a line-up tone, beeps, pink noise, a file from the
  user's media library or the browser's microphone into every app's
  recordings. `Mic.java` was checked by hand on Android 11 and 15 (a scrcpy
  mic capture read the exact tone sent); the agent, the api and the card are
  covered by tests and were tried in a live session on Android 15 (tone,
  noise, file, off).
- A camera on redroid 13–15 (decision #155): holtdroid-redroid's own
  lazy camera HAL (branch `feat/camera-hal` there) gets frames from the
  agent's ffmpeg: a test card with a clock, black, an image or a video from
  the media library, or the browser's camera. Checked in a scratch Pod on
  k3s-3 with Android 15: Camera2 showed the agent's test card upright and
  switched to black live, a photo was saved, and the HAL exited 5 s after
  the camera closed. On the live deployment on 2026-10-27 Android 13, 14
  and 15 showed the test card, black and a library image in Camera2, and
  the agent's ffmpeg stopped when the camera closed. Android 13 and 14 keep
  the HAL running (their cameraserver crashes on a stopped lazy provider).
  `virtual_camera` (the recon) was dropped: ANGLE on anv hangs the GPU.

- The MITM tab (decision #199): go-mitmproxy in the agent behind the VPN
  sidecar (TCP 80/443, QUIC blocked), Requests, Cache and WebSockets views
  from the proxy, HTTPS decrypted with a per-session CA installed as root
  when the user turns it on (launch dialog or the tab), flows in recordings
  under "Device traffic". Checked on the live deployment on 2026-11-30 with
  DuckDuckGo: on Android 15 (APEX store) and 11 the CA installed at launch
  and the app's native HTTPS, h2 included, was decrypted; with decryption
  off HTTPS showed as tunnels named from the DNS log; Routes kept the
  proxy's upstream through the location; the recording held 80 proxy
  requests with bodies and no CDP duplicates.
  Since decision #235 the ring is bounded by body bytes (32 MiB, bodies cut
  at 256/64 KiB, `vpn.mitmLimits`) and `GET /v1/mitm/flows` answers
  numbered, filtered windows with a `wait` long-poll; not yet checked on the
  live deployment.
- The DNS tab (decision #133): the agent answers redroid sessions' DNS
  behind the sidecar with a live log, rewrites, a TTL limit and cache
  clearing; saved sets live in the api's database. The sidecar config was
  checked with sing-box 1.14.2 and a tun in Docker and the cache flush on
  Android 15 in a live session; the whole path not yet in a live session.
- The Routes tab (decisions #151, #153): the agent follows the device's
  connections through the sidecar's sing-box API service (the clash API
  every 250 ms on phones), live and in recordings; the
  api places servers with DB-IP Lite; CDN addresses show anycast and the
  Cloudflare site the agent asked for (decision #157); the tab flags far
  servers, connections that aren't reused, traffic past the VPN and plain
  HTTP, and the DNS tab places answers. The clash API path was checked in
  a live session; the API service against sing-box 1.14.2 in Docker.
- Sessions run redroid instead of the Android emulator (decision #82,
  Phase 8): `provider-emulator` starts Pods with an `android` container from
  `ghcr.io/holtdroid/holtdroid-redroid:<version>` next to the agent and the
  VPN sidecar, `slotsPerNode` per node. The launch dialog picks the screen
  (presets of popular budget phones with emulated cutouts) and the Android
  version (decision #84). Sessions are kept away from the rest of the
  cluster (decision #83): egress NetworkPolicy, an Android container
  without `privileged` whose devices come from the `session-devices` NRI
  plugin (decision #173), an unprivileged agent container, users' ADB on an allowlist (no Terminal tab by default), the
  node's sysctls protected from Android init. Network conditions (decision
  #93): named networks and scenarios such as a subway ride or a flapping
  link, `tc netem` on the VPN tun; the kernel side (netem, gemodel, ifb,
  matchall) was probed on k3s-3; verified in a live session on `core` on
  2026-10-25 (`edge` ping 507 ms for 500 ± 150, `lte` download 8.6 Mbit/s of
  10, `slow-upload` 15.6 Mbit/s of 20 with slow start). Regions (decision
  #132) moved the conditions into a Network tab and shape per path (CDN
  edge or servers) under an htb class; verified in a live session on `core`
  on 2026-10-26 (Bangladesh, servers in Frankfurt, VPN in Latvia: route
  measured at 7 ms to Cloudflare and 33 ms to Frankfurt, so 22 and 136 ms
  added; device ping 73 ms to 1.1.1.1, 80 ms to 8.8.8.8, 190 ms to 9.9.9.9
  for 191 expected). Verified on 2026-10-25 with a
  dev release of the chart on k3s-3: boot to ready in about 25 s, install,
  the app under Frida, DevTools target of a WebView page, screenshot, the
  metrics bar with the Pod's cgroup, VPN location switch (PL → UA with GPS
  and time zone following), the LAN, node ports and other namespaces
  unreachable from a root shell in Android. Before that, the
  emulator ran end to end on the maintainer's cluster
  (decisions #25, #26): ARM-only APKs under Frida,
  DevTools on the app's WebView, location switching through the shared VPN
  gateway, Slack, S3 and GitHub syncs filling sources. Sessions use
  `holtdroid-session:main` (`pullPolicy: Always`) so a push doesn't leave
  them waiting for the per-commit build; the session image build caches
  layers in `ghcr.io/holtdroid/holtdroid-session:buildcache`.
- Device controls checked on every redroid version (11–15) on 2026-10-26
  and fixed (decision #101): a real lock screen (PIN `0000` on 11), Wi-Fi
  and mobile data as virtual radios the app under test sees through Frida,
  battery level and charging in the status bar, brightness matching the
  shade, fake GPS on 11–14, the stream card no longer flagged when the
  device has no audio; the clock can't move on redroid (time zone only).
- Android 16 is offered (decision #171, 2026-10-29): holtdroid-redroid's
  `16` image boots on the nodes' 6.18 kernel through shims in the image
  (netbpfload's LTS check, `CAP_BPF` for netd, ashmem ioctls on memfd), and
  is the newest version, so the default. Checked on the live deployment on
  k3s-3: an ARM-only app under Frida, a DevTools target, scrcpy running,
  the device controls of decision #101. Rotation and the simulated Wi-Fi
  are unchecked: on 2026-10-29 no node had `mac80211_hwsim` loaded, so
  sessions on every version got mobile data only.
- A real Wi-Fi in redroid sessions (decision #105): the session nodes load
  `mac80211_hwsim radios=0` (homelab.nixos `modules/k3s/default.nix`),
  holtdroid-redroid ships the emulator's Wi-Fi stack and an access point in
  a router namespace, and the agent drives Android's own Wi-Fi. Status bar
  and quick settings show Wi-Fi; with Wi-Fi off and mobile data on they
  show Ethernet (the mobile uplink).
- Prebuilt Chromium and WebView APKs from holtdroid/chromium-builds through
  `holtdroid-chromium-builds-sync` (decision #175); the launch dialog picks
  the kind of WebView first (decision #176). The maintainer's deployment
  offers only Chromium WebView, with `webview.builtIn: false` (decision #215).
- WebView versions at launch (decision #88): the launch dialog offers a
  Chromium WebView build per milestone (catalog `webview.storage`, filled
  by `holtdroid-webview-sync` from Chromium's x86_64 snapshots, Chromium
  129 and later). The agent installs the chosen build over the built-in
  WebView, which holtdroid-redroid re-signs with Chromium's debug key. A
  spike on a live session on 2026-10-25: snapshot 158 installed in about
  2 s over the re-signed built-in 128 on Android 15, rendered pages, and
  DevTools listed the page. Snapshots report an all-zero frontend revision,
  so the catalog carries the Canary commit's. Quick launch uses the last choice, else the newest Stable build, else the newest (decision #121).
- Chromium browser builds (decision #91): `holtdroid-chromium-sync` in
  holtdroid-sync writes `ChromePublic.apk` per milestone (channels, newest
  10, every 2nd, every 5th past the newest 24) into an ordinary source.
  Live since 2026-10-25 as source `chromium` (18 builds: 130, even 136–148,
  149–158; 290–420 MB each). The api passes a build's `frontend` tag to
  the session (`CreateSession.Frontend`), so DevTools open the browser's
  tabs with the Canary commit's frontend. Chromium 157 and later need the
  Android 15 image with newer Mesa Vulkan drivers (decision #95); verified
  on k3s-1 and k3s-2 (Intel) with Chromium 158.
- The portal: APK list with parsed
  metadata/icons, launch dialog, sessions panel with slots and idle countdown,
  session page with screen/DevTools split, target switcher, clipboard, VPN
  location switcher, extend/stop, reaper, device controls (a stage
  toolbar beside the screen with the system and navigation buttons, rotation,
  screenshot, volume and power, and a Device panel with rows in tabs:
  network with the VPN location, GPS, stream, clipboard, display with
  brightness, battery, language and keyboard layouts, date and time, SSH;
  decisions
  #31, #58, #94), screen over scrcpy with multi-touch
  (decision #34); clipboard through scrcpy, device audio, codec and quality
  settings and a virtual USB keyboard (decision #36); a launch queue when
  every slot is busy (decision #57); launches go to any provider by default
  or to a chosen provider and device (decision #76).
- Computers over SSH (Phase 4.11, decision #64; replaced the key-based
  Phase 4.5 flow): `curl {portal}/tunnel.sh | sh -s -- {code}` downloads
  the `holtdroid` client, which enrolls the computer with a one-time code,
  logs in to the ssh-gateway with a 15-minute certificate from the api's CA
  (renewed in the background, refresh token rotated each time), publishes
  the ports picked on the Computers page (or with `--publish`) on every
  device of the user and gives each device's ADB a local port (15555 up,
  `adb connect` when adb is installed). The Computers page lists connected
  computers with their loopback listeners as toggles; the session popover
  shows live tunnels and the device's ADB port. The client is a full-screen
  TUI (Overview, Devices opening a session or chrome://inspect in the
  browser and a launch button that opens the portal, decision #75,
  Ports, Log, Settings with installing
  the `holtdroid` command and automatic updates); the client offers to
  update itself when the portal serves a different build; dev-server ports come first, other listeners are
  folded; publish modes manual, dev servers and everything (decision #65).
  Not yet: the SYN-driven automatic port mode, revoking single computers (needs the database),
  Windows. Covered by an end-to-end test (api + gateway + fake device +
  client); not yet tried against a real emulator.
- ADB in the browser (decision #51): one Tango connection per session page
  through the session proxy (`WS /adb`, `adb.browser`, `adb.ownerOnly`),
  with tabs next to DevTools for Logcat (app-only by uid, crash toast),
  Files, Terminal and Deep link, and app and device cards next to the phone
  (permissions, force stop, clear data, doze, standby bucket; props,
  WebView provider, bug report zip and bugreportz). The
  agent's adb relays refuse `reboot:`/`unroot:`/`remount:`/`tcpip:`/`usb:`.
  The fake provider has a small adbd. Works on the real emulator.
- Holtdroid WebView (decision #62), a separate app in
  holtdroid/holtdroid-webview: presets of WebView settings, display modes,
  viewport framing, freeze, clear data, TLS/proxy/user agent, console and
  Eruda, GeckoView build, control over `am start`/`am broadcast`; releases
  from Conventional Commits, Renovate for dependencies. Docs under Tools.
- Server-side recordings (decision #96, Phase 4.12): the agent muxes the
  viewer's H.264 stream (or its own) into fMP4 segments and uploads them
  with events and logcat through the api into storage; the Recordings page
  plays them in a canvas scene (logcat, phone, app, time, device, network,
  load), renders MP4 downloads in the browser, keeps, shares by link
  without sign-in and enforces a per-user quota and retention. Replaced the
  browser recording. Covered by tests with the fake provider; not yet tried
  on a redroid session. Since decision #112 the agent also records the
  WebViews' network, console and WebSockets over its own CDP connections;
  the player shows them in tabs next to logcat, and the video download no
  longer has logcat. Tested with a fake CDP server and the fake provider;
  not yet tried against a real WebView.
- Pixel perfect (decisions #106, #109, #201, Phase 4.13): a tab next to DevTools with
  per-user reference images (SVG, PNG, JPEG, WebP; small thumbnails for the list) in storage (1 GiB, deleted after 30 days
  unused). It shows a screenshot about once a second (Pause keeps one) with the reference fitted over it inside a
  padding that starts as the status and navigation bars (`GET /v1/device/insets`, `dumpsys window`), opacity and
  difference/invert blends, a loupe, hand-drawn marked areas and a large JPEG export. While recording, Save to
  recording keeps the comparison with the recording, whose player lists such frames on its Pixel perfect tab.
  Figma imports and tokens, the overlay over the device, the work area, automatic differences and comparisons at
  the playhead were removed. Covered by api, agent (the `dumpsys window` parser against a redroid dump) and web unit
  tests; not yet tried on the live deployment.
- Session load (decision #40), shown in the cards next to the phone since
  decision #94: the app card has fps, jank and CPU/PSS per process, the
  device card the device, storage, temperatures and the session Pod's
  CPU/memory/throttling, and its swap when it may swap; network is in the network card, the stream in the
  stream card.
- Audit log and telemetry (Phase 4.9, decision #44): audit events (schema 1)
  from the api and the ssh-gateway as JSON lines on stdout, optionally OTLP
  logs and a batched webhook; `session_events` fed from the same call;
  Prometheus metrics on `telemetry.metrics.listen` for every service
  (sessions, slots, launches, launch duration, cache hits, SSH, per-operation
  request counts) with a `PodMonitor` in the chart; OpenTelemetry tracing
  across api → provider → agent. All off by default except stdout audit;
  not enabled on the maintainer's deployment yet.
- Audit log page for admins (decision #48): the api keeps up to
  `audit.store.maxEvents` / `maxAge` recent events in memory, mirrored to a
  JSON lines file on the data volume in the chart; the ssh-gateway forwards
  its events. Filters, live refresh, per-event detail, JSON lines export.
  In the users mode it shows names and links people to the Users page
  (`/users?user=<id>`).
- Usage page for admins (decision #195): sessions, people, device time,
  median and p90 length, launches per day or week, a weekday × hour
  heatmap, how sessions ended and the top people and apps, from
  `session_events` through `/api/v1/admin/stats/sessions`. Checked through
  types, lint and tests only.
- App data (Phase 4.10, decisions #49, #144): the app's data is saved when a
  session stops, if it was launched with "Save app data when the session
  ends" (off by default, remembered in the browser), and can be picked at launch (with or without its cache),
  downloaded and deleted on the App data page; quick launch remembers
  fresh/data/data+cache. Restore verified by hand on the session image
  (uid remap + `chcon`); off by default.
- Sign-in: anonymous animal names, shared password, OIDC (PKCE + userinfo),
  forward-auth headers, none. Avatars from the IdP or DiceBear voxel-art.
- APK cache on filesystem or S3, keyed by file revision. Stateless api
  (restart test included).
- Artifact sources built into the api (decision #27): folders or S3
  prefixes with optional `.meta.json` sidecars (changelog, origin, tags,
  owner, visibility), change detection by ETag/mtime with polling and an
  `artifacts` SSE event, uploads from the UI (on by default) with
  public/private and delete for the owner and admins.
- Inventory page for admins (decision #79): every slot of every provider
  with its session, phones' model, Android, build, battery, memory,
  storage and sensors over adb, the USB host and emulator nodes (Node
  object plus `holtdroid node-info` on each node: CPU, load, memory, swap and zram,
  thermal zones and hwmon); hold a slot or a whole provider for
  maintenance (ConfigMap for emulators, the state file for phones).
  Not tried on the cluster yet.
- SQL database in the api (goose + sqlc, `internal/db`): in-memory by
  default, or `database.type: sqlite`, a file that embedded Litestream
  restores from and streams to S3 (decision #102). It only records session
  events so far. Live since 2026-10-26: `sqlite`; since 2026-12-03 on the
  `holtdroid-data` volume with a filesystem replica next to it (decision #217).
- Phones without root (Phase 7, decision #67): `provider-physical` on the
  USB host with an inventory from its config, one in-process agent per
  session (scrcpy screen, audio, clipboard, installs, DevTools for
  debuggable builds), slots and sessions with `SlotCapabilities`, state file
  with resume after a restart, reset after each session. ADB (browser,
  logcat, tunnels) through the filtering proxy with `adb.shell` (decision
  #68). VPN locations over the USB cable through Holtdroid Tunnel and a
  per-session sing-box on the host (decision #69). Image
  `ghcr.io/holtdroid/holtdroid-physical` with adb, scrcpy-server, sing-box
  and the tunnel APK (decision #70). In the chart as `providers.physical`
  on the phones' node host network (decision #78), deployed on the
  maintainer's cluster with a Galaxy A05 on k3s-1 whose Holtdroid Tunnel is
  the device owner (decision #77). Not yet: the layer-3 root hardening, a
  check after the cleanup. Tried on a real phone (Samsung Galaxy
  A05, Android 14, no SIM) through `holtdroid-physical` in a scratch
  namespace on 2026-10-19: install, screen, DevTools of a debuggable app,
  VPN over USB with location switching on the fly (PL, UA, direct; the
  app's own traffic follows), reset after the session. The ADB proxy
  (browser) works on the phone; over SSH it is not tried yet. Phones are cleaned against
  a recorded baseline before and after every session and parked between
  them (decision #71); sound stays in the browser (routed to the session's
  capture, verified on the A05) and the microphone is blocked (decision
  #72); the device-owner lockdown and wallpaper in Holtdroid Tunnel wait for
  the maintainer's go-ahead in that session.
- Root mode for phones (decision #80, through Magisk `su`, `root: true` per
  phone): Frida so release builds get DevTools, the system language and
  clock, battery, app data, fake GPS and timezone that follow the VPN
  location (random point in a per-location radius; a non-persistent override
  pins a manual one), the app under test hidden from root via the Magisk
  DenyList, a real Wi-Fi network joined through su with all traffic tproxy'd
  through the tunnel (no VpnService, no tun — anti-VPN apps like 1xbet accept
  it; needs a `wifi` SSID, else it falls back to the VpnService tunnel with a
  Frida VPN→Wi-Fi relabel; the kernel-route tun stays behind the off-by-default
  `transparentTunnel` flag), and a calls lockdown
  (airplane, dialer and emergency apps disabled, keyguard off). Verified on
  the A05 on 2026-10-19: root boot, root hidden, lockdown, the tun comes up
  and the gate keeps the system healthy with the egress down, GPS+timezone
  follow the location. The full tun egress wasn't reproducible in the scratch
  pod (the host sing-box there can't resolve cluster DNS). Still to come: the
  layer-3 hardening (token-auth frida-server, `su` denied to the shell uid,
  root watchdog) and the network-speed profile (the A05 kernel has no
  `sch_netem`). Blocking emergency calls outright is impossible on Android,
  so the real guarantee is SIM-less phones out of cellular range.
- `provider-fake` (fake devices whose agent streams a recorded screen and serves placeholder
  DevTools pages).
- Single Go binary + embedded UI, distroless image, Helm chart, CI, release
  (`ghcr.io/holtdroid/holtdroid:<sha>` per commit), docs site on GitHub Pages.

**Not built yet**:

- MCP server (Phase 4.8).
- PostgreSQL for the api's database (Phase 4.6), and the features waiting
  for a persistent one: the `computers` table and revocation (4.11).
- The rest of Phase 7 for phones: the layer-3 root hardening, cleanup
  verification and quarantine (threat model in
  architecture.md "Physical devices"); macOS / arm64 images for Docker — "Later".

## Next steps, in order

1. Recordings: watch a recording of a real redroid session end to end
   (viewer tap and own stream, rotation, logcat volume, a session stopped
   mid-upload) and the video download of a long one.
2. Redroid (Phase 8): try clipboard, audio, app data and the ADB tabs by
   hand in the browser on the live deployment (sessions run on k3s-3 since
   2026-10-25), then the
   wallpaper, and the next isolation steps of decision #83 (a token on
   frida-server, a non-root adbd for users; the container dropped
   `privileged` in decision #173).
3. Phones: try the ADB proxy over SSH on the real phone, a check after the
   cleanup, then the layer-3 root hardening.
4. The conformance suite (`contract/conformance`) for Provider and
   Agent — the last open item of Phases 1 and 3.
5. Phase 4.15, Frida scripts (decision #198), is built and checked live;
   next are phones in root mode. Phase 4.14, the WebDriver gateway (decision #196, design/webdriver.md):
   access tokens (#197) and `/wd/hub` with `target: chrome` are built and
   live (`webdriver.enabled` on the maintainer's deployment, checked
   end to end on 2026-11-30), `se:cdp`, `target: webview`, `target: app`,
   `target: native` (UiAutomator2, decision #203) and the session **Inspector**
   tab (`POST /v1/device/input`, live selector tester and action emulation;
   not yet tried on a live redroid session) too, and the extensions under `/wd/hub/session/{sid}/holtdroid/`
   (network, location, conditions, DNS, connections, device); recording links,
   test markers and the public docs page `tools/webdriver` too; next is the
   integration in the first consumer's suite (phase 6). CI suites run as
   technical accounts (decision #200): created on the Users page, no
   sign-in, tokens issued by admins.
6. Phase 4.7, the traffic proxy (decision #199): built and tested with
   `httptest` TLS servers and the fake provider; checked live on Android 15
   and 11; next are Android 12–14 and 16, an app that pins, and the
   switch's audit event. Phase 4.8, the MCP server, is planned and starts
   with a decisions.md entry.
7. The rest of Phase 4.11 (decision #64): the SYN-driven automatic port mode,
   Windows, and revocation once the database persists.
8. Whatever more use of real sessions turns up (Phase 6).

## Requirements from the maintainer

Collected from the design conversation; each is reflected in the docs listed.

- Test APKs arrive in a **Slack channel**; they are often **ARM-only**. A bot
  token with `channels:history`, `groups:history`, `files:read` is available.
  Slack is read by an **independent sync job** that writes into a folder/S3
  source, not by the api. (decision #27, contracts.md "Artifact sources")
- **Sources are a local folder or S3**, with an optional **meta file**
  (changelog, origin, …) next to each APK; **replaced files are detected**.
  Users can **upload** APKs (flag, default allowed), make them
  **public/private** and **delete their own**. (decision #27)
- **WebView debugging without modifying the APK**, DevTools in the browser
  next to the screen, no adb or local Chrome on the user's machine.
  (decisions #1, #6)
- One page per session with **clipboard sync**, **DevTools target
  switching**, **VPN location switching**. (architecture.md)
- Home page with **active sessions, owners and remaining lifetime**; idle
  sessions are shut down; a bounded number of parallel devices (first 4,
  one per node; since decision #82 several per node).
  (architecture.md "Session lifecycle")
- **Extensible**: other artifact sources, physical rooted phones later, Docker
  without Kubernetes later, secrets not tied to OpenBao. (contracts.md,
  architecture.md "Future: …")
- **Open source, not homelab-specific.** Apache-2.0, public docs site.
- **Stateless api**; session state as labels on what the provider runs.
  (decisions #5, #17, #18)
- Optional **user directory** (`auth.mode: users`): sign-in with
  Slack, GitLab or OIDC limited to one organization, an optional approval
  queue, admin-managed roles and limits. (decisions #103, #245)
- **Database**: `memory` (default, SQLite in-memory) or `sqlite` (a file,
  Litestream to S3, one api replica); PostgreSQL later; goose + sqlc.
  Migrations are **append-only** and carry existing data over; compatibility
  beyond that is best effort, not a contract. (decisions #22, #102, #211)
- Sign-in: **anonymous random animal names**, **shared password**, **OIDC**;
  avatars from the IdP or **DiceBear voxel-art**. (decisions #17, #20)
- **Computers**: one `curl … | sh` command per computer with a JWT-style
  code that links it to the account; the client generates its own key and
  sends its hostname; ports picked in the portal (later: in a TUI, or
  every port Android asks for, with a warning); ADB per device on its own
  port; tokens rotate in the background and, with a persistent database,
  can be revoked. No shells. (decision #64)
- Lean containers and a small codebase built on existing libraries; Go
  backend, Bun + TypeScript 7 + oxc tooling, shadcn/ui. (decisions #3, #13)

## Working agreements

- Talk to the maintainer in **Russian**; everything in the repo is English.
- Commits: one-line Conventional Commits, no body, no trailers (no
  `Co-Authored-By`, no "Generated with"). PR descriptions empty.
- The maintainer allowed the agent to commit and push to `main` — **a push to
  `main` deploys to holtdroid.homelab.example**. Run `make check` first.
- Don't verify UI by launching headless browsers or Storybook; rely on types,
  lint, tests and `holtdroid dev` + curl.
- Never print secrets (tokens, keys, decrypted values) in chat or logs.
- Write almost no code comments; reasons go to `decisions.md`.

## Gotchas already paid for

- **Redroid shares the node's kernel**: Frida spawn gating there stopped
  every new process of the node (sshd, runc, probes) until a power cycle,
  twice on `core` and on `k3s-3`. Never enable spawn gating, and treat
  anything that runs as root in Android as root on the node. For risky
  redroid experiments use a k3s node with a watchdog that dumps stacks and
  reboots through sysrq (see the side-session notes of 2026-10-20), never
  `core`.
- **A spawn-gating incident leaves stopped processes behind.** After the
  2026-10-20 incident k3s-3's kube-proxy sat unhealthy for five days: its
  `iptables -S KUBE-PROXY-CANARY` child was still `SIGSTOP`ped, so no new
  Service got rules on that node (ClusterIPs with same-node backends timed
  out, remote ones still worked). `ps -eo stat,pid,args | awk '$1 ~ /^T/'`
  finds them; `kill -CONT` lets kube-proxy continue. Check
  `curl localhost:10256/healthz` on a node after any such incident.
- **ART needs `userfaultfd`** on Android 15 and 16: without it (the
  runtime's default seccomp profile) every Java process rebuilds the boot
  image in memory and a 3 GiB session is OOM-killed once frida-server
  starts. `session-devices` sets a seccomp profile that allows it
  (decision #173). The kernel's OOM reports are in the node's journal
  (`journalctl -k`), since sessions' `/dev/kmsg` goes to `/dev/null`.
- **Android 14 sessions run out of memory when Frida spawns the app**
  (2026-10-29), privileged or not and on the image before #173 too:
  frida-server grows to about 2.2 GiB for a few seconds, over the 3 GiB
  limit together with Android. Android 14's image has
  `ro.dalvik.vm.enable_uffd_gc=false`. Not fixed yet.
- **Android init rewrites node sysctls** when the container is privileged
  (`redroid.privileged: true`) and `/proc/sys` is writable: `kernel.modprobe` becomes empty (module
  autoloading stops), `sysrq` 0, `unprivileged_bpf_disabled` 0,
  `kptr_restrict`, `perf_event_paranoid`, hung-task and VM watermark
  settings. holtdroid-redroid's init wrapper now makes `/proc/sys` read-only
  except `/proc/sys/net`; after booting an older image on a node, restore
  them by hand (k3s-3's baseline is in the side-session notes).
- **`adb root` races**: right after `adb root` the next `adb shell` may still
  land on the old non-root adbd, so frida-server started then runs as shell
  with no capabilities and can't attach. The agent's `Root` waits for
  `id -u` to be 0.
- **frida-server reads the zygotes' heaps when it starts.** Frida 17
  finds zygote's `setArgV0` slot by reading every unnamed `rw-p` mapping of
  both zygotes in full, in parallel, Java heap first (the node kernel has no
  `CONFIG_ANON_VMA_NAME`, so ART's mappings carry no names). On Android 14
  with redroid's concurrent-copying GC the heap reservation is 1 GiB per
  zygote, frida-server hit 2.2 GiB for a second or two and the session
  went over its 3 GiB limit ("Unable to connect to remote frida-server",
  `oom_kill` in the container's `memory.events`). holtdroid-redroid's 14
  image turns the mark-compact GC on (`ro.dalvik.vm.enable_uffd_gc=true`,
  as 15 and 16 have), which halves the reservation; the peak is about
  1 GiB on 14 to 16. A Frida upgrade that changes this scan, or a larger
  `dalvik.vm.heapsize`, brings it back.
- **The node kernel has no legacy iptables**: Android's `iptables` (legacy)
  finds no tables, so nothing inside redroid can filter the Pod's traffic;
  policy routing (`ip rule`) works.

- **The agent can't run under Rosetta** on a Mac: Frida needs `eventfd`.
  Use `holtdroid dev` with the fake provider locally.

- **shadcn CLI** (v4.22) writes `import { cn } from "cn"` into new
  components and may overwrite `src/lib/utils.ts` with a self-referencing
  re-export. After `shadcn add`, fix imports to `@/lib/utils` and check
  `utils.ts`. It also tried to add an `cn` npm dependency — remove it.
- **Bun** must use the hoisted linker (`bunfig.toml`), otherwise Astro's
  prerender can't find native optional deps.
- **TypeScript 7** has no JS API: `openapi-typescript` runs via `bunx` with
  TS 5 (`web/package.json` → `openapi`). `astro check` doesn't work either.
- **Vite empties `web/dist`**; `web/public/.keep` is copied back so
  `//go:embed all:dist` compiles on a fresh checkout. Don't delete either
  `.keep`.
- **huma** doesn't read path params from embedded structs — declare them on
  the input struct itself. Set `huma.DefaultArrayNullable = false` (done in
  `contract`) or TS types get `| null` arrays.
- **Go 1.27** allows setting promoted fields directly in struct literals and
  golangci's `modernize` (`embedlit`) insists on it.
- **Images must use a numeric user** (`USER 65532:65532`), otherwise
  `runAsNonRoot` fails with `CreateContainerConfigError`.
- **oxlint** enforces React-Compiler-era rules (no setState in effects, no
  ref reads or `Date.now()` during render). Derive state while rendering or
  use `useEffectEvent`.
- **Argo CD** `$ARGOCD_APP_REVISION` is used as the image tag; keep the
  Application single-source and put extra manifests into `extraObjects`.
- The fake provider keeps sessions in memory: restarting `provider-fake`
  loses them. That's expected; real providers keep state in the cluster.

## Maintainer's deployment

The first deployment runs in the maintainer's homelab k3s cluster. Its
GitOps repo and access recipes live outside this repository
(`~/Developer/homelab` on the maintainer's Mac: `k8s/` = Argo CD apps,
`nixos/` = hosts and OpenBao bootstrap; its `CLAUDE.md` explains kubectl,
sops and OpenBao access). An agent without that access can still do all
in-repo work; ask the maintainer for anything cluster-side.

| What                                  | Where                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| ------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| URL                                   | `holtdroid.homelab.example` stands for the real hostname, which is only in AGENTS.local.md                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| Argo CD Application                   | `homelab.k8s/argocd/holtdroid.yaml` — chart from this repo's `deploy` branch (moved to each `main` commit by the release workflow once its image is pushed), `image.tag=$ARGOCD_APP_REVISION`, values inline                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| Current setup                         | `auth.mode: users` (Slack and GitLab sign-in, members of one organization only; the old hostname redirects to the new one). Everything runs on one node, `k3s-1` (decision #217): every source, app data, recordings, mockups, WebView builds, DevTools frontends, the metadata cache, app descriptions and scripts are folders under `/var/lib/holtdroid/store` on the `holtdroid-data` volume (`api.persistence`, `local-path`, on the node's local NVMe); `database.type: sqlite` on the same volume with a Litestream replica in `/var/lib/holtdroid/litestream`; no S3. The VPN locations go through the shared gateway (password via `VPN_GATEWAY_PASSWORD` from `secret/vpn` in the `ExternalSecret`; the `no` id must stay quoted in the values) |
| Secrets (OpenBao KV, mount `secret/`) | `holtdroid` → `session_key`, `ssh_host_key`, `ssh_ca_key`, `wifi_password`; delivered by an `ExternalSecret` in `extraObjects` |
| Slack sync                            | Argo CD Application `homelab.k8s/argocd/holtdroid-slack-sync.yaml` (chart `deploy/helm/holtdroid-sync` from holtdroid/holtdroid-sync `main`, `job: slack`, image `ghcr.io/holtdroid/holtdroid-sync`), on `k3s-1` with the `holtdroid-data` volume at `/data`, writes `/data/store/slack` and announces new builds with launch links to holtdroid.homelab.example through shoutrrr. `secret/holtdroid-slack-sync` → `slack_bot_token`, `slack_channels` (comma-separated IDs, mapped to `HOLTDROID_SLACK_SYNC_SLACK__CHANNELS`) and `notify_url`. The other sync Applications (github, chromium-builds, apkmirror) mount the same volume the same way |
| GitHub sync                           | Argo CD Application `homelab.k8s/argocd/holtdroid-github-sync.yaml` (chart `deploy/helm/holtdroid-sync` from holtdroid/holtdroid-sync `main`, `job: github`, image `ghcr.io/holtdroid/holtdroid-sync`): the newest 3 releases of `holtdroid/holtdroid-webview` (CanIAndroidWebView dropped on 2026-10-19) → `holtdroid/github/` → source `github`, every 15 minutes, unauthenticated GitHub API. New builds are announced in `test-chanel-jonas` (`notify_url` in `secret/holtdroid-github-sync`, plus `s3_access_key`/`s3_secret_key` of IAM user `holtdroid-github-sync`). First copy: 3 APKs on 2026-10-17. Gecko builds are skipped (`include: ["!*gecko*"]`), decision #86                                                                                                                                                                                                                                                                                                                                                                                                                           |
| WebView sync                          | Argo CD Application `homelab.k8s/argocd/holtdroid-webview-sync.yaml` (chart `deploy/helm/holtdroid-sync`, `job: webview`): Chromium's x86_64 WebView snapshots for the milestones on a channel, the newest 6 and every 5th → `holtdroid/webview/` (about 420 MB each), every 6 hours; the api reads the prefix as `webview.storage`. `secret/holtdroid-webview-sync` → `s3_access_key`/`s3_secret_key` (IAM user `holtdroid-webview-sync`, inline policy on bucket `holtdroid`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| Chromium sync                         | Argo CD Application `homelab.k8s/argocd/holtdroid-chromium-sync.yaml` (chart `deploy/helm/holtdroid-sync`, `job: chromium`, memory limit 1Gi: parsing ChromePublic.apk peaks at about 300 MB): Chromium browser builds for the milestones on a channel, the newest 10, every 2nd, every 5th past the newest 24, plus 148 → `holtdroid/chromium/`, every 6 hours; the api lists it as the read-only source `chromium`. `secret/holtdroid-chromium-sync` → `s3_access_key`/`s3_secret_key` (IAM user `holtdroid-chromium-sync`, inline policy on bucket `holtdroid`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| VPN gateway                           | The homelab's existing `vpn-gateway` in namespace `downloads` (`homelab.k8s/infrastructure/downloads`, image built from there into zot) is the shared gateway of decision #28. Service `vpn-socks.downloads.svc.cluster.local:1080`; SOCKS users `holtdroid-<cc>` for every NordVPN endpoint of the gateway (`bd`, `kz`, `lv`, `no`, `pl`, `ua`) route to `nord-<cc>`; AirVPN is not offered (its failover moves between NL and LV); one password for all of them in OpenBao `secret/vpn` → `socks_holtdroid_password` (seeded by `openbao-bootstrap.sh`). The provider config needs `vpn.resolver: 10.43.0.10` and `udp_over_tcp: true`. NordVPN account: 6 of 10 connections used by the gateway (ua, pl, kz, no, lv, bd); Finland was tried and dropped: with seven tunnels open one of them (Finland or Bangladesh) kept failing, likely the account limit together with the maintainer's own devices. Bangladesh and Kazakhstan egress IPs are placed elsewhere by ipinfo.io (the agent's default `ipInfoURL`: SG and DE) while ip-api/ipwho.is say BD and KZ; Bangladesh is a Nord virtual location |
| Nodes for sessions                    | Only `k3s-1` (3 slots, next to the USB phones; decision #217): `providers.emulator.nodeSelector` and `providers.emulator.provider.nodeSelector` pin the sessions, the DaemonSets and the provider there. Root in a redroid session can reach its node (decisions #83, #173). The VPN gateway Pods are allowed by an `extraEgress` rule |
| Storage classes                       | `longhorn`, `local-path`, `nas-hdd`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| Ingress / DNS                         | Traefik; Ingress annotation `external-dns.alpha.kubernetes.io/target: "<ingress VIP>"` creates the DNS record                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| Registries                            | `ghcr.io/holtdroid/*` (public, from CI); the cluster also has `registry.homelab.example` (zot, needs the `zot-pull-secret` pattern from `homelab.k8s/infrastructure/downloads/secrets.yaml`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| SSH gateway                           | `sshGateway.enabled` in the Application, host key `secret/holtdroid` → `ssh_host_key` (seeded by `openbao-bootstrap.sh`, `SSH_HOST_KEY` in the `ExternalSecret`), `IngressRouteTCP holtdroid-ssh` on Traefik's `ssh` entrypoint (a non-default port on purpose, see AGENTS.local.md; `sshGateway.publicPort`, the Service stays on 2222); that port allowed on the ingress VIP by the node firewall (`homelab.nixos/modules/k3s/default.nix`), and the UniFi WAN port forward `homelab-holtdroid-ssh` (the same port to the ingress VIP, created through the Network API with `secret/unifi` `api_key`, not declared in any repo)                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |

Verifying a deploy (needs the maintainer's kubeconfig):

```sh
export KUBECONFIG=~/.kube/homelab.yaml
kubectl -n argocd annotate application holtdroid argocd.argoproj.io/refresh=hard --overwrite
kubectl -n argocd get application holtdroid -o jsonpath='{.status.sync.revision} {.status.sync.status} {.status.health.status}{"\n"}'
kubectl -n holtdroid get pods
kubectl -n holtdroid logs deploy/holtdroid-api
curl -s https://holtdroid.homelab.example/api/v1/auth
```

A new commit can sit in `ImagePullBackOff` for a few minutes until its image
is built — check `gh run list` before debugging.
