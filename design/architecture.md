# Architecture

## Goals

1. A user opens one URL, sees the APKs in the configured sources (a folder
   or bucket that a Slack sync or CI fills, plus their own uploads), picks
   one and gets a running Android device with that APK installed.
2. In the same page: the device screen (interactive), Chrome DevTools attached
   to the app's WebViews with a target switcher, two-way clipboard sync, and a
   VPN location selector for the device's traffic.
3. The home page shows all active sessions with owner, uptime, idle countdown
   and location; sessions are bounded (N slots) and are deleted after a period
   of inactivity or a hard TTL.
4. The APK is never modified.
5. Extensible without touching the core: new origins of builds (any job
   that writes files into a source), new device kinds (phones without root exist, rooted phones next), new VPN vendors, new secret backends.

### Non-goals (for now)

- Running APK test suites / CI integration (may come later via the same
  contracts).
- Multi-tenant isolation beyond "who owns which session".
- iOS.
- Play Store images or Google account sign-in.

## Components

```mermaid
flowchart LR
  user([Browser]) -->|forward-auth| ingress[Ingress]
  ingress --> api

  subgraph holtdroid namespace
    api["api<br/>(BFF + embedded web UI)"]
    prov["provider-emulator"]
    subgraph session["Session Pod (one per device, several per node)"]
      android["android (redroid)"]
      agent["agent"]
      vpn["vpn (sing-box)"]
    end
  end

  api -- "list / download / upload" --> sources[("sources<br/>folder / S3")]
  sync["sync jobs (Slack, CI, …)<br/>not part of Holtdroid"] -. "*.apk + .meta.json" .-> sources
  api -- Provider API --> prov
  api -- "Agent API (proxied /s/{provider}/{id}/*)" --> agent
  sync -->|Web API| slack[(Slack)]
  prov -->|client-go| k8s[(Kubernetes API)]
  agent -->|artifact download| api
  agent -- "adb, frida (localhost)" --> android
  android -. shares netns .- vpn
  vpn --> gw[("VPN gateway<br/>(operator's, optional)")]
  vpn --> internet[(Internet)]
```

All services are the same Go binary (`holtdroid <subcommand>`) and the same
image, except the session image, which adds adb, frida-server and
scrcpy-server to an agent built with Frida, and Android itself, which runs
from the `holtdroid-redroid` image (own repository, decision #82).

| Service             | Responsibility                                                                                                                                                                                          | Talks to                               |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------- |
| `api`               | UI REST API and static web UI, artifact sources (list, watch, uploads), APK cache, provider registry, session proxy `/s/{provider}/{id}/*` (HTTP + WebSocket), activity tracking, idle/TTL reaper, auth | source stores, providers, agents       |
| `provider-emulator` | Owns emulator sessions: slot accounting, creates/deletes session Pods and their per-session Secrets (rendered sing-box config), reports capabilities                                                    | Kubernetes API                         |
| `node-info`         | DaemonSet on session nodes: CPU, memory, swap (zram included), load and temperature sensors of its node from `/proc` and `/sys`, for the Inventory page (Node API)                                                            | nothing; the emulator provider asks it |
| `agent`             | Runs inside a session: boots the device, installs and launches the APK under Frida, serves the screen, DevTools proxy, clipboard, network control, status events                                        | ADB, Frida, sing-box clash API         |

The **api is stateless**. Providers are the source of truth for sessions; the
emulator provider stores everything in Pod labels/annotations. Identities live
in signed cookies and APKs in a re-fillable cache (`storage`: filesystem or
S3), so api replicas are interchangeable. Sources are folders or S3 prefixes
the api lists itself (see "Artifact sources" below); uploads are files plus a
sidecar in a writable source, so they live wherever that source lives. Activity
timestamps are held in memory by the api and flushed to the provider
(`POST /sessions/{id}/touch`) at most every 30 s, so an api restart loses at
most 30 s of activity.

The api also has a SQL database (decisions.md #22, #102): in-memory SQLite
by default, or a SQLite file (`database.type: sqlite`) that embedded
Litestream restores from S3 when it is missing and streams back afterwards.
With `sqlite` the api runs as one replica; PostgreSQL comes later for more.
Features must still work with `memory`, where the data is gone after a
restart.

### Go packages

One Go module. The packages other modules import live at the module root
(decision #228, list in [contracts.md](contracts.md#public-go-packages));
everything else is under `internal/`:

```
contract ──▶ telemetry
session ──▶ contract, telemetry, vpn
provider/docker ──▶ contract, session, vpn, hostinfo, secrets
provider/fake ──▶ contract, internal/agent, internal/recording, …
vpn ──▶ contract, secrets        hostinfo ──▶ contract
storage ──▶ secrets              mcpfmt ──▶ contract
audit ──▶ secrets, telemetry
agentproxy ──▶ (standard library only)
internal/api ──▶ agentproxy (the /s/{provider}/{id}/* proxy), contract, …
internal/contract/sshgw ──▶ contract, audit, internal/contract/control
```

Public packages may import `internal/` (the fake provider reuses the agent),
but their exported identifiers never expose an internal type
(`internal/publicapi`).

### Device screen package

`web/packages/device-screen` is the bun workspace package
`@holtdroid/device-screen` (decision #230): the scrcpy player and its input,
headless and without the portal's router, API client or theme. It is source
TypeScript with `exports` pointing at `src/index.ts`; the consumer's bundler
compiles it. `react` and the `@yume-chan/*` packages pinned to the session
image's scrcpy-server (decision #34) are peer dependencies.

- `useDeviceScreen(options)` connects the canvas to `/display/scrcpy`,
  reconnects with backoff (0.5 s doubling up to 5 s), maps pointers
  (multi-touch), the wheel, the keyboard (text or UHID), Ctrl/Cmd+V paste and
  right click as Back, asks for a key frame when the tab comes back, and
  returns `state` (`connecting`, `live`, `retrying`), the video size,
  `attachCanvas` and the canvas props, and the imperative controls.
- `DeviceScreen` wraps it in a bare `<canvas>` that takes `className` and
  `style`, reports `onState`, `onStats` (fps, bitrate, dropped frames every
  two seconds) and `onVideoSize`, and exposes a `DeviceScreenHandle` through
  `ref`: `press`, `text`, `paste`, `back`, `home`, `recents`, `wake`,
  `notifications`, `quickSettings`, `rotate` (`/v1/device/actions/rotate-*`),
  `snapshot`, `focus`.
- The agent is addressed by `agentBase` (a path or an absolute URL; the
  WebSocket URL is derived from it) or a `socketURL(stream)` factory. HTTP
  calls send cookies and `Authorization: Bearer` when a `token` is given;
  WebSockets can't carry headers, so token auth on them is up to the URL the
  factory returns.
- `LiveScreen` shares the open connection with other components (the
  portal's toolbar and stream card); `useAudioStream`, `openAudio` and the
  stream helpers cover device audio.

The portal's `components/session/device-screen.tsx` keeps the device frame,
overlays and toolbar and uses `useDeviceScreen` for the rest.

## Portal shell

The web UI's shell (`web/src/components/app-shell.tsx`) is a full-height
`main` plus a dock floating at the bottom (`components/dock/`): sections,
the signed-in user's own running sessions as chips fed by the sessions
event stream (`useSessionEvents`, mounted once in the shell), a launch
button, admin pages, search, documentation, theme and account. ⌘K opens a
command palette over devices, apps, recordings, pages and actions. Pages
draw their own header row and scroll themselves; colours, radii and fonts
come from the tokens in `web/src/theme.css` (decision #184).

## Request flow: launching a session

```mermaid
sequenceDiagram
  participant B as Browser
  participant A as api
  participant S as source (folder / S3)
  participant P as provider-emulator
  participant K as Kubernetes
  participant G as agent (session pod)

  B->>A: GET /api/artifacts
  A->>S: list *.apk + read changed .meta.json
  S-->>A: objects (key, ETag/mtime)
  A-->>B: visible artifacts (+ cached metadata/icons)
  B->>A: POST /api/sessions {source, artifactId, provider, location}
  A->>S: stat, then download this revision (if not cached)
  A->>A: parse APK (package, version, label, icon), cache
  A->>P: POST /sessions {artifactUrl, package, location, owner}
  P->>K: create Secret (sing-box config) + Pod
  P-->>A: {sessionId, agentUrl, state: provisioning}
  A-->>B: {sessionId}
  B->>A: GET /s/{provider}/{id}/status (SSE, proxied)
  G->>A: GET /internal/artifacts/{cache key} (APK)
  G-->>B: booting → installing → instrumenting → ready
  B->>A: /s/{provider}/{id}/display, /s/{provider}/{id}/devtools/... (proxied)
```

## Artifact sources

A source is a `storage.Store` — a directory or an S3 bucket/prefix — that the
api lists itself (`internal/source`, decisions.md #27). There is no source
service: anything that wants to publish builds writes files.

```
builds/app.apk
builds/app.apk.meta.json        # optional sidecar
uploads/3f9a1c02b7d4/my.apk     # portal upload
uploads/3f9a1c02b7d4/my.apk.meta.json
```

- **Artifacts.** Every `*.apk` at any depth; hidden entries and unreadable
  directories are skipped. The key is the artifact's identity inside the
  source; the UI API exposes it base64url-encoded.
- **Sidecar.** `<file>.apk.meta.json`, all fields optional, unknown ones
  ignored: `title`, `note`, `changelog`, `uploadedBy`, `uploadedAt`, `link`,
  `origin`, `tags`, `owner`, `visibility` (`public`|`private`). Invalid JSON
  is logged and ignored. Sidecars are memoised by their own revision.
- **Revisions.** ETag on S3, size + mtime on a filesystem, hashed. The APK
  cache key is `hash(source, key, revision)`, the provider gets
  `ArtifactRef = {source}/{key}@{revision}` and an `artifactUrl` pointing at
  that exact cache entry, so a replaced file never mixes with sessions
  started from the old one.
- **Watching.** Each replica lists each source every `pollInterval`
  (default 30 s) and after its own writes, keeps a fingerprint per source,
  queues uncached revisions for warm-up and pushes `event: artifacts` with a
  combined revision over `/api/v1/events`; the UI refetches.
- **Visibility.** `private` artifacts are listed and launchable only for the
  `owner` and admins. Visibility changes and deletes are for the owner and
  admins; ownerless files (dropped by a sync job) only for admins; sources
  marked `readOnly` refuse both.
- **Uploads.** `POST /api/v1/uploads` (multipart, `uploads.maxSize`,
  `uploads.enabled` default true) parses the APK first, writes the sidecar
  then the file to `{uploads.prefix}/{random}/{sanitized name}` in
  `uploads.source` (default: the first source) and seeds the cache.
- **Temporary builds.** Uploads are `temporary` by default. A launch or an
  install records `lastUsedAt` in the sidecar, and the source poll deletes
  temporary builds unused for `uploads.temporaryTTL` (default 7 days). The
  owner and admins can toggle it (decision #42).

## Session lifecycle

```
(queued) → provisioning → booting → installing → (restoring) → instrumenting → ready → (stopping) → gone
                                   ↘ failed (reason) ↗
```

- **Activity** = user input, not traffic (decisions.md #14): the session tab
  tracks pointer/keyboard/wheel/touch input on itself and inside its
  same-origin screen and DevTools iframes, and sends
  `heartbeat {active}` every 30 s while visible. Mutating requests through
  the session proxy (clipboard, location, app actions) and Extend count too.
  An open but untouched tab does not keep a device alive.
- **Reaper** (in api, every 30 s): deletes a session when
  `now - lastActivity > idleTimeout` (default 30m) or
  `now - createdAt > maxTTL` (default 8h). "Extend" in the UI counts as
  activity.
- **App data** (optional, decisions.md #49): stopping or reaping a `ready`
  session first saves the app's data through the agent into the owner's
  saves in `appData.storage`; a launch may name one of them, and the agent
  restores it between installing the APK and starting the app, in the
  `restoring` state.
- **Queue** (decisions.md #57): when every slot of a provider is busy, the
  UI's launch request waits in that provider's line in the api until a slot
  frees up. `queued` is not a session state: no session exists yet, and
  closing the tab cancels the request and gives up the place.
- **Slots**: each provider reports capacity. The emulator provider gives
  every node matching its `nodeSelector` (a label selector) whose taints its
  `tolerations` cover `slotsPerNode` slots (or `nodes.<name>.slots`), with
  ids `<node>-<n>` and labels from `nodes.<name>.names` (the id otherwise;
  the Inventory page shows both), in `fillOrder` and then by node name, capped at
  `slots`; slots of not-Ready
  or cordoned nodes are `offline`. A session takes the first free slot and
  its Pod is pinned to the slot's node with required node affinity and
  labelled with both (decisions.md #29, #82). When no slot is free,
  launching is disabled in the UI. With `mode: elastic` (decision #246) the
  provider offers `slots` slots with ids `elastic-<n>` that belong to no
  node; their Pods carry only `nodeSelector`, `arch` and tolerations, stay
  Pending when nothing fits so that a cluster autoscaler adds a node, and
  fail after `elastic.startTimeout` (the provider sets the Pod's phase to
  `Failed`, so nothing schedules it later). A provider offers one CPU architecture.
- **Maintenance** (decisions.md #79): admins hold a slot, or a whole
  provider, from the Inventory page. A held slot reports `maintenance` and
  takes no new sessions; a running session keeps going and the slot reads
  `maintenance` once it ends. Holds are provider state like sessions: the
  emulator provider keeps them in a ConfigMap, the phone provider in its
  state file, the fake one in memory.

## Inventory

`GET /api/v1/admin/inventory` asks every provider's `GET /v1/inventory` in
parallel. Each answer lists the slots as in `capacity`, the session on each
and what the provider can tell about it: phones answer from adb without root
(`agent.Inspect`: getprop, `dumpsys battery`, `dumpsys thermalservice`,
`/proc`, `df /data`) plus the USB host itself (`hostinfo`); the
emulator provider builds a `HostInfo` per node from the Node object and asks
the node-info Pod on that node (Node API) for the CPU model, load, free
memory, swap (and its zram share) and sensors, once per slot of that node, and sets `Slot.group` to
the node's name so the page groups slots by machine. Android isn't asked: in
redroid it reads the node's kernel anyway.
Nothing is cached; the page polls every 10 s.

## Emulator session internals

Session Pod (rendered by `provider-emulator`, golden-tested; decision #82):

| Container | Image                         | Notes                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| --------- | ----------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `android` | `holtdroid-redroid:<version>` | not privileged (decision #173): all capabilities dropped but the 22 Android's init files ask for, seccomp: Docker's default for those capabilities plus `userfaultfd`, set by the plugin (the Pod asks for `RuntimeDefault`), AppArmor unconfined, devices from the `session-devices` NRI plugin (Pod annotation `holtdroid/devices`); `redroid.privileged` brings back `privileged: true`. `runAsUser`/`runAsGroup` 0 (Pod `supplementalGroupsPolicy: Strict`), `emptyDir` on `/data`, 0.5 CPU requested / 1.5–3 GiB. Boot arguments: GPU render node, the launch's screen (size, density), refresh rate (one of `redroid.refreshRates`, kept in the `holtdroid/refresh-rate` annotation; Docker label `holtdroid.refresh-rate`), memfd. The image is the launch's Android version (decision #83) |
| `agent`   | `holtdroid-session`           | not privileged, all capabilities dropped but `NET_ADMIN` with a VPN (network conditions on the tun); the node's `/sys/fs/cgroup` mounted read-only at `/host/cgroup` and the Pod uid in the environment, so the device card shows the `android` container's cgroup, and `HOLTDROID_DATALIMIT` (bytes of `redroid.dataSize`) as the device's storage. Runs `holtdroid agent`, which enables the screen's cutout overlay and relays users' ADB under `redroid.shell`                                                                                                                                                                                                |
| `vpn`     | upstream `sing-box`           | `NET_ADMIN`, `/dev/net/tun`. Config from the per-session Secret                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |

`holtdroid session-devices` (a DaemonSet on the session nodes, root
without capabilities, the runtime's NRI socket mounted) is an NRI plugin:
when the runtime creates the `android` container of an annotated session
Pod in the provider's namespace it adds `/dev/fuse`, `/dev/net/tun`,
`/dev/loop-control`, `/dev/loop0..511`, the render node, the DMA-BUF
system heap `/dev/dma_heap/system` when the node has it (#238) and
`/dev/kmsg` as `/dev/null`, and device cgroup rules for those plus every binder minor
(each container mounts its own binderfs) and every loop device. In the
container holtdroid-redroid's init wrapper mounts a writable cgroup2 and
makes `/sys/devices/virtual/block` writable under a read-only `/sys`.

While the plugin serves the runtime it touches
`/run/holtdroid/<namespace>/session-devices` on the node every 3 s. Pods of `mode: elastic` have an init container
(`wait-for-devices`, session image) that waits for a fresh one, because on a
node added for the Pod both start at once; it gives up after
`elastic.startTimeout` (decision #246).

All three share the Pod's network namespace. Plus a Secret (sing-box config,
may contain VPN credentials) with an ownerReference to the Pod, so it is
garbage-collected with it. The Pod is named `holtdroid-session-<id>`, has
`restartPolicy: Never`, and carries the session in labels
(`holtdroid/session`, `holtdroid/slot`, `holtdroid/node`) and annotations
(`holtdroid/owner`, `package`, `artifact-ref`, `location`, `created-at`,
`last-activity`; `touch` patches the last one). The provider derives the
session state from the Pod: pending → `provisioning`, the `agent` container
running → `booting`, its readiness probe (`GET /v1/health`, 200 only once
the app runs) passing → `ready`, the `android` or `agent` container or the
Pod terminated → `failed`, deletion requested → `stopping`. While the Pod is
running but not ready, the provider asks the agent for its stage
(`GET /v1/state`), so `installing`, `instrumenting` and failures after boot
are visible too. `agentUrl` is `http://<pod IP>:<agentPort>`; until the Pod
has an IP it is empty and the UI does not open the agent's status stream.

The agent (`internal/agent/redroid`):

1. Connects adb to `127.0.0.1:5555` (redroid's adbd), pushes
   `frida-server` (same pinned version as the agent's devkit, decision #23)
   as soon as `/data/local/tmp` exists while Android boots, waits for
   `sys.boot_completed` (one on-device loop polling it every 0.1 s, a new
   `adb shell` only when one drops or runs 30 s), runs `adb root` unless adbd already runs as root
   (reconnecting, adbd drops the connection when it restarts), adds the VPN
   routes when a sidecar runs (see "VPN"), sets the battery and starts
   `frida-server`. The agent reaches it
   directly at `127.0.0.1:27042`. Android's container ending fails the
   session; a later failure (the first install, instrumentation) leaves the
   device running for inspection.
2. Installs the APK from the api with `adb install -r -d -g` (`-d`
   lets later builds downgrade); the APK and a picked WebView are
   downloaded while Android boots. The generated session wallpaper (`system.js`
   drawing with `Canvas` inside `system_server`) is off on redroid
   (`noWallpaper`): attaching to `system_server` there breaks frida-server.
   holtdroid-redroid's overlays show a static logo wallpaper and no search
   bar instead, and the agent leaves only the app on Launcher3's home screen
   by editing its workspace database, `launcher.db` or a per-grid
   `launcher_<grid>.db` (decisions #126, #213). The same step turns on the
   launcher's home screen rotation while Launcher3 is stopped anyway; the
   boot step does it only for launchers that edit won't touch (resumed
   sessions, Nexus launcher), so Launcher3 restarts once (decision #218).
   Before the install the agent
   sets the install compiler filter (`redroid.dexopt`, default `skip`),
   and before starting the app it waits up to 15 s for Android's default
   network, polled every 0.1 s, which the simulated Wi-Fi brings up a few
   seconds after boot. Images that join the Wi-Fi themselves during boot
   report it in `vendor.holtdroid.wifi.join` (`pending`, `done`, `failed`):
   the agent waits up to 15 s while it is `pending` and joins the network
   itself only when it isn't `done`.
3. Spawns the package under `agent.js`, which the session image build
   bundles from `frida/agent.ts`:
   - forces `WebView.setWebContentsDebuggingEnabled(true)`: the setter is
     hooked to always pass `true`, and it is called from
     `Instrumentation.callApplicationOnCreate` and after every WebView
     constructor. Chromium browsers (an app with
     `org.chromium.chrome.browser.ChromeTabbedActivity`) skip the early call:
     it loads the system WebView into their process, where it aborts on a
     `CHECK`; their own DevTools socket doesn't need it;
   - lets `NetworkSecurityPolicy.isCleartextTrafficPermitted(host)` return
     `true` for `localhost`, `127.0.0.1` and `::1` (decision #45);
   - shims `MediaDrm` instances whose `native_setup` throws
     `UnsupportedSchemeException` (no DRM HAL on redroid) so SDKs reading
     `deviceUniqueId` do not crash, while leaving real DRM HALs untouched
     (decision #204);
   - captures mTLS client keys and certificate chains passed to
     `SSLContext.init` or `ClientCertRequest.proceed` and forwards them to
     the agent's MITM proxy so decrypted HTTPS still authenticates to mTLS
     upstreams (decision #205).
     Only the app's main process is instrumented.
4. Polls the process list every second: when the device starts the app by
   itself (the launcher, a broadcast) the agent attaches to its main process
   and loads the same script. Frida's spawn gating is never used on redroid:
   frida-server runs as root on the node's kernel and gating stops every new
   process of the node (decision #82). Rooted phones still use it.
5. Does not restart the app when it exits or crashes (decision #35): the
   device stays `ready` with `appRunning: false` until the user starts it
   from the UI (`POST /app/restart`) or the launcher. `POST /app/reinstall`
   uninstalls first so app data is cleared. `POST /install` replaces the
   build with another one of the same package, over the current one
   (upgrade or downgrade, data kept) or after uninstalling it.

Device controls have no emulator console: the GPS goes through the location
service's test providers and the battery through `dumpsys battery`, as on
rooted phones but without `su`. Network conditions (decision #93) are
`tc` (htb and netem, with a path per CDN or server for regions, decision
#132) on the VPN tun, applied by the agent (it has `NET_ADMIN` in the
Pod's network namespace when VPN locations are configured). With
VPN locations that carry `geo`/`timezone`, the provider hands them to the
agent (`HOLTDROID_GEO__<ID>__…`), so the GPS and time zone follow the
location as on rooted phones. A time zone the user picks
(`PATCH /v1/device` with `timeZone`) stays for the session across location
switches (`timeZoneOverride`) until `resetTimeZone` puts the location's
back; the date and time card next to the phone drives all of it. A GPS
route (decision #98) is a goroutine in the agent that moves the test
providers along the points every second until another GPS change stops it.

The provider configures the agent through environment variables
(`HOLTDROID_ARTIFACTURL`, `HOLTDROID_PACKAGE`, `HOLTDROID_LOCATION`,
`HOLTDROID_SESSION__{ID,OWNER,ARTIFACTREF,SLOT,CREATEDAT}`, and with a VPN
sidecar `HOLTDROID_CLASHAPI`, `HOLTDROID_IPINFOPROXY`,
`HOLTDROID_REDROID__{VPN,BYPASS}` and `HOLTDROID_GEO__…`; see `agent.Config`
for the rest, all with defaults matching the session Pod).

The pipeline only depends on two interfaces, `agent.Device` (adb) and
`agent.Instrumenter` (Frida), so it is unit-tested without a device.

Why ARM-only APKs work: the redroid image carries `libndk_translation` from
Google's Android 15 x86_64 emulator image, so ARM native libraries run
translated inside app processes while ART itself stays x86_64 (Frida's Java
hooks are unaffected). Separate ARM executables don't run: that would need
`binfmt_misc`, which isn't namespaced. The images also run 32-bit x86 apps
(decision #119); 32-bit ARM is not translated.

### Screen

scrcpy (decisions #34, #36). WebSockets on `/display/scrcpy` with the same
stream options from the query (`codec` h264/h265/av1, `maxSize`, `maxFps`,
`bitRate`) share one server (decision #221); the first one makes the agent
push `scrcpy-server` (pinned, in the image at `/opt/scrcpy`) to a fresh
path, `adb forward` a local port
to `localabstract:scrcpy_<scid>`, start the server over `adb shell` with
`tunnel_forward=true cleanup=false audio=false control=true clipboard_autosync=false` plus
those options, connect the video socket (retrying until the server's
dummy byte arrives; adb accepts connections before the server listens) and
then the control socket. `cleanup=false` saves the `CleanUp` process every
server would fork (about 41 MB private memory each), so the agent deletes the
jar itself once the first socket connects or the start fails (decision #218).
Device → browser messages carry the video socket's
bytes after the dummy byte: 64-byte device name, codec meta, then packets
with 12-byte frame headers, one WebSocket message for the header and one per
packet. The agent reads the stream once and queues whole packets for each
viewer. A viewer that joins a running stream gets the header, the latest
config packet and then packets from the next key frame, and the agent sends
the server `reset video` (control message 17) so that key frame comes at
once; the viewers already watching get the fresh config and key frame too.
A viewer whose queue (128 packets) fills loses what it has queued and
resumes at the next key frame, so a slow connection never holds up the
others or the recording. Browser → device messages are control messages,
written whole to the shared control socket, one at a time; a `readonly=1`
viewer's are dropped except `reset video`, and device messages on it are
dropped too. When a viewer leaves, the agent sends an empty `UHID_INPUT`
report for each UHID id it used, so keys it held don't stay pressed for the
others. When the last viewer leaves, the agent ends the `adb shell`, which hangs the server
up. When the server's stream ends, every viewer of it is closed with
"stream ended" and reconnects.

Every scrcpy server runs as the shell user (`su 2000` when adbd is root, as
on redroid): the clipboard service refuses root calling as
`com.android.shell` and clears the clipboard instead. On Android 16 it preloads
holtdroid-redroid's `libholtdroid_ashmem.so` when the device has it: init
gives the shim only to its services, and without it the server's Opus
encoder can't allocate buffers on a kernel without ashmem. Before starting an
H.265 or AV1 stream the agent checks the device's encoders once
(`list_encoders=true`) and closes the WebSocket with code 4001
(`contract.DisplayUnsupportedCodec`) when there is none; the UI then falls
back to H.264. Redroid has software encoders for all three (Codec2 with
gralloc BLOB buffers, set up by the redroid image); a changing 720p screen
costs about a core to encode.

`/display/audio` works the same way with an audio-only server
(`video=false audio=true control=false audio_codec=opus
send_device_meta=false`, `audio_codec=aac` on Android 11, decision #140):
the 4-byte codec id (`opus` or `aac`, or 0/1 when the device can't
capture), then packets. Capture works with `-no-audio`: the
guest still has its audio HAL.

The UI (`@holtdroid/device-screen` in `web/packages/device-screen`, see
[Device screen package](#device-screen-package)) parses the stream with
`@yume-chan/scrcpy` (`ScrcpyOptions3_3_3`, matching the server version and
options) and decodes it with `@yume-chan/scrcpy-decoder-webcodecs` onto a
`<canvas>` (WebGL, bitmap fallback). Pointer events become touch messages —
the mouse as a generic finger, touch pointers by id, so multi-touch works;
right click is Back, the wheel scrolls. The keyboard has two modes: text
input (printable keys as text, which only covers Latin characters, others as
Android key codes) and a virtual USB keyboard (UHID messages with the HID
descriptor from `@yume-chan/aoa`), where Android applies its own physical
keyboard layout so shortcuts and any alphabet work; a button opens the
device's layout settings. Ctrl/Cmd+V pastes the browser clipboard into the
focused field. Cmd/Win and anything pressed with it stay with the browser
and the OS: the host takes those shortcuts (Cmd+Tab never delivers its
release), and a lone Meta on Android opens system UI. The side and
corner keys, notifications and quick settings go over the control socket while
the screen is connected and through `/v1/device/actions` otherwise; the
screenshot button saves the last decoded frame. Returning to the tab asks
the server for a key frame (`reset video`). The codec, bitrate and
keyboard mode are kept in `localStorage`; resolution and frame rate belong to
one session (`streamFor`). Quality is the short side in `p`: it starts at 936p
(or the device's own, `screenWidth`/`screenHeight` from `wm size`, when
narrower) and goes up to the device's own or 1080p, sent to
scrcpy as `maxSize`, the long side scaled to match and nudged to the nearest
size whose sides scrcpy makes whole 16-pixel macroblocks (936p on a 1080×1920
screen streams 928×1648; the original size stays as it is, decision #224). The frame rate starts at
30 fps (or the device's refresh rate, `refreshRate` from the fastest `fps=`
mode in `dumpsys display`, when lower) and goes up to that rate, never past
60; a pick below the start is remembered in `localStorage` (`lowFps`), a
faster one lasts for the session (`web/src/lib/stream-settings.ts`). The stream card shows the decoder's frames, bitrate
and dropped frames every two seconds. Codecs the browser can't decode are not offered;
when the saved one is missing, the cheapest to encode that is decodable
(H.264, then H.265, then AV1) is used. Device
audio (`audio.ts` in the same package) is decoded with WebCodecs `AudioDecoder` and
played through `@yume-chan/pcm-player`. It is on by default (`audio` in
the stream settings): it connects once the screen is live and the page has
had a click or key press, as browsers require, and reconnects after a drop.
The media volume comes from `cmd media_session volume --stream 3 --get`
and the `Muted` flag of `STREAM_MUSIC` in `dumpsys audio`; muting sets the
lowest step, which Android treats as muted, and the agent remembers the
step to bring back (a third of the range when it doesn't know one).
The canvas sits in a frame (`device-screen.tsx`, sized with container query
units from the video's aspect ratio, corners from the display's radius) with
the stage toolbar beside it (`stage-toolbar.tsx`): Back, Home, Recent apps,
the shades, Rotate, Screenshot, the keyboard mode, Volume (the volume keys,
the media volume and Android's mute), Power (the lock modes and
wake-and-unlock) and Restart app. Rotate, Volume and Power open their panel
on hover, a right-click, a long press or the context-menu key (Volume on a
click too), and focus moves into a panel opened that way; the toolbar
scrolls when it is taller than the stage. The split's auto-fit adds the
frame's and the toolbar's inset.
Vibrations come from `/v1/vibrations`: the agent polls `dumpsys
vibrator_manager` every second while someone listens and reports entries
that are new in its current vibration or recent history; the page shows a
toast and, with the audio switch on, plays a synthesized motor buzz of the
vibration's length (`web/src/lib/vibration.ts`). `/v1/screen` reports
whether the display is awake (`dumpsys power` wakefulness) and the
keyguard is up (`dumpsys window` / `dumpsys activity`), polled every second
while someone listens, and a running recording counts as a listener (it
records every change as a screen event), so with `recordings.mode: always`
the poll runs for the whole session; the page shows a small card over the
canvas while it is off or locked, which lets taps and swipes through to the
screen (only its buttons take the pointer).
The fake agent tracks the screen-off, lock and unlock actions and wakes on
back-or-screen-on. A rotated device streams a rotated picture. The fake provider
replays a short H.264 recording over the same protocol, refuses other
codecs and reports that it can't capture audio. It offers one screen, the
16:9 1080×1920 at 480 dpi that matches the recording's 360×640 dp, and
Android 15, 14 and 13 as launch choices, and reports the chosen ones as the
session's capabilities and in the device's state (screen size and
density), so `holtdroid dev` shows the launch options and device badges
like the emulator. Like the emulator it refuses a screen or Android version
it doesn't offer with `ErrInvalid`.

### DevTools

- WebView exposes a DevTools endpoint per process on an abstract UNIX socket
  `@webview_devtools_remote_<pid>` (Chrome uses `@chrome_devtools_remote`).
  The agent scans `/proc/net/unix` every 2 s, keeps an
  `adb forward tcp:<port> localabstract:<socket>` per socket and aggregates
  every socket's `/json/list` into `GET /devtools/targets`
  (`{socket, process, id, type, title, url}`). The process name and the
  frontend revision come from the socket's `/json/version`
  (`Android-Package`, `WebKit-Version`). Only a full 40-digit commit counts.
  A revision that is missing, all zeros (Chromium snapshot builds) or no
  commit (AOSP-built WebViews such as Android 13's 125.0.6422.113 report a
  39-digit hash) falls back to `CreateSession.Frontend` for the app's own
  package and to `WebView.Frontend` for everything else, each standing in
  for the other when it is empty. Without either, the agent looks up the
  commit of the `Browser` version (`Chrome/125.0.6422.113`) in Chromium Dash
  (`chromiumDash`, `fetch_version`), once per version. A socket whose `/json/list` fails or times
  out (a WebView busy navigating) keeps its last list while the socket
  exists, so the UI doesn't drop and remount the DevTools frame.
- `WS /devtools/{socket}/page/{id}` reverse-proxies to the forwarded port
  with `Host: localhost` and without `Origin`, because the DevTools HTTP
  handler rejects other Host headers (DNS rebinding protection) and foreign
  origins.
- The DevTools frontend is not bundled in WebView. The api serves
  `https://chrome-devtools-frontend.appspot.com/serve_rev/@{rev}/…` (config
  `devTools.frontend`; empty leaves `/devtools-frontend/` to the agent, which
  the fake provider uses) under `/s/{provider}/{id}/devtools-frontend/@{rev}/…`
  with an on-disk cache, for sessions that exist, without touching the
  agent: the session's VPN, throttling or offline mode can't break it
  (decision #123). `rev` comes from the target's `devtoolsFrontendUrl`.
  Upstream takes seconds for a file its edge hasn't cached and answers 503 to
  many such requests at once, while DevTools loads hundreds of files on
  start, so the api fetches at most 6 files at a time and retries 429, 5xx
  and broken transfers up to 5 times with backoff (1, 2, 4, 8 s); a file that
  still fails is a logged 502. A revision is also crawled in the background
  from `inspector.html` through every file it references, one revision at a
  time with the ones a browser asked for first, so each archive lands as
  soon as possible even when the api restarts often (3 of the 6 slots at
  most, so the browser's own requests come first), and a crawl that got
  every file is archived as `devtools-frontend/@{rev}.tar.gz` in
  `devTools.storage` (the api's `storage` by default, which the chart puts
  on a cache volume lost on restart, so a deployment gives it an S3 prefix);
  a later api restores a revision from there instead of crawling. Crawls start from the first request for a revision, from every
  artifact whose sidecar tags a `frontend` (Chromium builds) when a source
  is polled, and from the WebView catalog every 15 minutes, so a build is
  ready to debug before its first session. `GET …/devtools-frontend/@{rev}`
  (no file) answers the revision's progress as JSON (`state` warming, ready
  or incomplete; `files`, `failed`), which the DevTools panel polls every
  2 s to show a "fetching the frontend, N files so far" line above the
  iframe, and a Reload button when files failed, until the iframe's `load`
  event: a crawl keeps going through panels nobody opened long after
  DevTools is usable. Admins manage the cache through
  `GET /api/v1/admin/devtools-frontends` (every revision this process has
  seen merged with the store's archives), `DELETE …/{rev}` (archive and
  local files; 409 during a crawl; audited as `devtools.frontend.delete`)
  and `POST …/{rev}/fetch` (ahead of the queue), shown on the Inventory
  page's DevTools frontends tab (`/inventory/devtools`; the tabs sit at
  the top of the page, `/inventory` is the Devices one: a capacity bar of
  every slot coloured by its session's state, then per provider one card
  per machine (slots grouped by `Slot.group`, else the host's name) with
  its slots as tiles (app, owner) and CPU load, memory and hottest-sensor
  meters from `HostInfo`, the longest-running sessions below, and the
  device, machine, sensors, session meta and the slot's capabilities in a
  sheet on the right; and
  `/inventory/sessions` lists everyone's sessions with Stop, which uses
  the owner-or-admin `DELETE /api/v1/sessions/{provider}/{id}`).
- Everything is same-origin (`/s/{provider}/{id}/…` on the api host). This matters
  because forward-auth cookies (SameSite=Lax) are not sent on WebSockets
  opened from a cross-site iframe.
- The UI's target switcher sets the DevTools iframe `src` to
  `/s/{provider}/{id}/devtools-frontend/@{rev}/inspector.html?wss={host}/s/{provider}/{id}/devtools/{socket}/page/{target}`
  and reconnects automatically when the selected target disappears and a new
  one with the same URL and type appears (the selection is derived from the
  target list on every poll, so a re-created WebView is picked up).

### Clipboard

- The agent keeps one control-only scrcpy server running from boot
  (`video=false audio=false control=true clipboard_autosync=true`,
  reconnecting with backoff). Autosync reports every change of the device
  clipboard as a device message; the agent caches the text, so the clipboard
  works whether or not the app runs and needs no Frida.
- The clipboard card next to the phone controls sync: click turns it on or off,
  hovering picks the direction (both ways by default, to the device, from
  the device). Both settings live in `localStorage` with the screen prefs.
  The card keeps the last 10 texts synced either way in the tab's memory,
  drawn with visible whitespace (· ↵ →, control pictures for the rest), to
  copy again or save as a `.txt`.
- Browser → device: when the tab gains focus or something is copied in the
  page, the UI reads `navigator.clipboard.readText()` (the browser may ask
  for permission once, Safari and Firefox mostly refuse without a click) and
  posts new text to `/clipboard`; the agent sends a set-clipboard message
  and waits for the server's acknowledgement. scrcpy caps a message at
  256 KiB. The portal's own copy buttons (published port links, commands)
  hand their text straight to the sync, without reading the clipboard.
- Device → browser: changes go out over SSE `/clipboard/events`. The UI
  calls `navigator.clipboard.writeText()` when the tab is focused, otherwise
  on the next focus. The last synced text is remembered so a value never
  bounces back.
- Ctrl/Cmd+V on the focused screen pastes through the screen's own control
  socket.

### VPN

- The `vpn` sidecar shares the Pod network namespace with Android and the
  agent. sing-box runs a `tun` inbound (`holtdroid0`) without `auto_route`:
  Android's netd owns the namespace's policy routing and flushes foreign
  rules when it starts (decision #82). The agent adds them as root inside
  Android and re-applies them every 10 s: table 2022 with a default route
  into the tun and `throw` routes for `vpn.bypassCIDRs`, a rule sending every
  uid but 0 there, and a rule for the tun's own /30 so the system stack's
  replies return. Root traffic (the agent, sing-box, Android's root daemons)
  stays direct; the agent checks its egress IP through the sidecar's mixed
  inbound on `127.0.0.1:7890`. sing-box binds its outbounds to `eth0`.
  The containers start together and redroid may finish booting before
  sing-box has created the tun, so the first application is retried every
  0.5 s for up to the agent's `redroid.tunTimeout` (1 min); after that the
  session fails with `tun holtdroid0 not ready`. sing-box's `network: missing default
  interface` at start is harmless: netd moves the Pod's default route out of
  the main table into its `eth0` table, and the outbounds don't need it.
  Loopback is never routed, so `adb reverse` and the SSH tunnels are
  unaffected.
- A location is `{id, label, outbound}` where `outbound` is any sing-box
  outbound or endpoint object, inline or as a secret reference resolving to
  its JSON (decision #28). `vpn` renders them, tagged with the
  location id, plus `direct` (unless `vpn.direct: false`) behind a
  `selector` (`interrupt_exist_connections`). Holtdroid has no VPN vendor
  code.
- DNS (decision #133): apps' queries enter the tun with the app's uid; the
  agent turns Private DNS off, so they are plain DNS. The sidecar sniffs
  them and routes them unchanged to the agent's forwarder
  (`internal/agent/dns`, `127.0.0.1:10053`, UDP and TCP) through a `direct`
  outbound bound to `lo`. The forwarder logs each query (the last 2000,
  `GET /v1/dns/events`, and into the recording as `dns` events), answers
  rewrites, names of well-known encrypted DNS servers (`NXDOMAIN` unless
  `allowEncrypted`, decision #143) and `AAAA` (empty: IPv4 only, decision #55) itself, caps TTLs
  (the `SOA` minimum too) and forwards the rest to the sidecar's `direct`
  inbound on `127.0.0.1:10054`, which overrides the destination to
  `vpn.dns:53` and routes it through the selector. Android's cache is
  cleared with `service call dnsresolver 11` (`flushNetworkCache`) per
  network id from `dumpsys dnsresolver`. Saved sets of rewrites are rows of
  `dns_presets` in the api's database, per user, and only reach a session
  when the user loads one. Server names inside outbounds are
  resolved by the Pod's resolver (`local`), or by `vpn.resolver` when set —
  needed for `*.cluster.local` names, which sing-box's `local` sends to mDNS.
- Connections (decisions #151, #153): the agent streams the sidecar's
  sing-box `api` service (`127.0.0.1:9091`, gRPC `SubscribeConnections`):
  each connection as it opens and closes, with its final bytes
  (`internal/agent/conns`); phones' sing-box has only the clash API, read
  every 250 ms. It leaves out its own inbounds and the DNS forwarding and
  turns them into lines when a connection opens, grows and closes
  (`GET /v1/connections/events`, `connection` events in recordings). The api places the addresses with
  the `geoIP` databases on request; nothing about places is stored.
- Traffic proxy (decision #199, `vpn.mitm`, on by default): sing-box routes
  the tun's TCP 80 and 443 to an `http` outbound (`mitm`, bound to `lo`)
  pointing at the agent's go-mitmproxy on `127.0.0.1:8180`, and rejects the
  tun's UDP 443 so QUIC falls back to TCP. The proxy's upstream is a second
  mixed inbound, `mitm-upstream` on `127.0.0.1:7891`, routed through the
  selector, so locations, netem and Routes still apply; `vpn.Own` hides the
  device→proxy leg and keeps the proxy→server one. The proxy sees
  `CONNECT ip:port`: port 80 is always read, port 443 only while HTTPS
  inspection is on, otherwise it is passed through and logged as a tunnel
  named from the agent's DNS log. Inspection installs the agent's
  per-session CA (`internal/agent/mitm`, ECDSA, memory only) into Android's
  system store as root: a tmpfs over `/system/etc/security/cacerts`, and on
  Android 14+ a bind of it over `/apex/com.android.conscrypt/cacerts` in
  zygote's and every app's mount namespace (`nsenter`). Flows become
  `DevToolsEntry` lines of the target `mitm` in the agent's
  `devtoolsWatch`, so the live views, the `/v1/mitm/*` API and recordings
  read them like CDP lines; while the proxy runs, CDP stops writing
  request, socket and frame lines. The agent also keeps finished flows in a ring
  bounded by count and body bytes (`vpn.mitmLimits`), numbers them (`seq`)
  and answers filtered, long-polled windows of it (decision #235).
- The clash API listens on `127.0.0.1:9090`. `PUT /network/location` on
  the agent maps to `PUT /proxies/select {"name": "<location>"}`.
  Capabilities carry the offered locations and `defaultLocation`
  (`vpn.Config.DefaultLocation`); with `vpn.direct: false` there is no
  `direct` to pick. The UI preselects the last provider launched and the last
  location the user picked per provider (`localStorage`), else the default;
  quick launch uses the same choice without the dialog.
  `GET /network` reports the current selection and the external
  IP/country, looked up through the tunnel at `ipInfoURL` (default
  `https://ipinfo.io/json`, cached 30 s).
- Recommended deployment: the operator runs one shared sing-box **VPN
  gateway** holding one tunnel per location (WireGuard from any vendor, or
  anything sing-box speaks) with a SOCKS inbound whose username selects the
  location (`auth_user` route rules); each location's outbound is that SOCKS
  server with the location as username. One vendor key then serves any
  number of sessions without WireGuard peer collisions. Public docs:
  "Shared VPN gateway".

```mermaid
flowchart LR
  subgraph pod["Session Pod"]
    emu["android (redroid)"] --> tun["sing-box sidecar<br/>tun + selector"]
  end
  tun -- "socks user=de" --> gw["VPN gateway<br/>(operator's sing-box)"]
  tun -. direct .-> internet[(Internet)]
  gw -- "WireGuard de" --> vde[(VPN server DE)]
  gw -- "WireGuard nl" --> vnl[(VPN server NL)]
```

## Computers: the holtdroid client over SSH

Developers bring a device's ADB to their machine and their machine's dev
servers to the device with the `holtdroid` client (`cmd/holtdroid-connect`,
`internal/connect`), a small Go client that speaks SSH to the
`ssh-gateway`. Decision #64; it replaced browser-held keys and hand-written
`ssh` commands (#21, #38, #46, #61). In a terminal it is a full-screen
bubbletea UI (`internal/connect/tui`) over the client's `Snapshot`; its
golden frames in `testdata/` are also the frames of the animated terminal
on the docs page. It doesn't manage devices (decision #75): Devices opens
a session page (`/session/{provider}/{id}`) or `chrome://inspect` in the
browser, and **Launch a device** opens the portal itself.
With `ssh.insecureTLS` the connect command and the client skip TLS
verification towards the portal (remembered per portal as `insecure` in
the client's state). The gateway's
session list (`/internal/users/{handle}/sessions`, `sessions` messages)
carries each session's package, app name and version for this. The
gateway's first control message, `gateway: {adb, publish}`, tells the
client which of `allowADB` and `allowReverse` are on, so it neither opens
local ADB ports nor requests ports the gateway would refuse, and the UI
explains what is off instead of showing raw SSH errors. Without a terminal it prints status lines
(`connect.Printer`). On start it compares its own SHA-256 with the portal's
`/connect/manifest.json` and, when they differ, updates (asking first unless
`autoUpdate` is set in `holtdroid/client.json`): it downloads into
`~/.cache/holtdroid/holtdroid-{sha256}`, moves the `holtdroid` link there and
`exec`s the new build with the same arguments.

```sh
curl -fsSL https://android.example.com/tunnel.sh | sh -s -- <one-time code>
```

### Enrollment and certificates

```mermaid
sequenceDiagram
  participant U as Browser
  participant A as api (SSH CA)
  participant C as holtdroid client
  participant G as ssh-gateway
  U->>A: POST /api/v1/connect/codes
  A-->>U: code (signed, 10 min)
  Note over U,C: the user runs curl …/tunnel.sh | sh -s -- code
  C->>A: POST /api/v1/connect/enroll {code, public key, hostname}
  A->>G: GET /v1/host-keys
  A-->>C: certificate (15 min), refresh token, host, port, host keys
  C->>G: SSH as user-{pseudonym} with the certificate
  G->>A: GET /internal/ssh/authority (cached)
  C->>A: POST /api/v1/connect/refresh (before the certificate runs out)
```

- `GET /tunnel.sh` is rendered by the api: the portal URL and the SHA-256
  of every client build in `ssh.clientDir` (the api image carries
  darwin/linux × amd64/arm64 under `/usr/share/holtdroid/connect`). It
  downloads the matching build into `~/.cache/holtdroid`, checks it, links
  `~/.cache/holtdroid/holtdroid` and runs it with `/dev/tty` as
  stdin.
- The client keeps an ed25519 key and its enrollment per portal under the
  user config directory (`holtdroid/connect/{host}/`); it never reads
  `~/.ssh`.
- The api is an SSH user CA (`ssh.caKey`, a PEM secret ref; temporary when
  unset). A certificate's principal is the user's handle, its key id the
  computer id, and its extensions carry the login, admin flag and hostname
  (`control.CertUser`, `CertAdmin`, `CertHostname`). The gateway accepts
  nothing else and keeps no keys; it fetches the CA public key from the api
  and fetches it again (at most every 10 s) when a certificate names another
  one.
- Codes and refresh tokens are HS256 JWTs keyed from the CA key, with
  audiences `connect-code` and `connect-refresh`. A code is spent in the
  memory of the api replica that took it, so with several replicas it could
  be taken once per replica within its 10 minutes. A refresh token is bound
  to the key fingerprint and replaced on every refresh (`gen` + 1); nothing
  is stored, so revocation waits for the persistent database (roadmap 4.11).

### One connection per computer

The client logs in as `user-{pseudonym}`: 16 base32 characters of an HMAC
of the login with `auth.sessionKey`, so the name doesn't reveal the login.
The connection serves all of the user's sessions:

- **Published ports** are ordinary `tcpip-forward` requests. The gateway's
  fanout asks `GET /internal/users/{handle}/sessions` every
  `refreshInterval` (5 s) and opens a `Reverse` tunnel per port and ready
  session, so devices started later get the ports too. `tcpip-forward` is
  answered at once; a device that refuses a port (already published there)
  is retried after 30 s. Traffic counts as activity only for the session it
  went to (`POST /internal/sessions/{slug}/activity`, at most every
  `activityInterval`).
- **ADB** is `direct-tcpip` to `{provider}-{id}:5555`, accepted only for a
  ready session of the user. The client listens on `127.0.0.1:15555` and up,
  one port per session that stays the same while it runs, survives
  reconnects and runs `adb connect`/`disconnect` when `adb` is on `PATH`.
- **The control channel** is the `holtdroid-control@holtdroid` subsystem,
  JSON lines both ways (`internal/contract/control`): the client sends
  `hello` (version, OS, arch) and `state` (loopback listeners with their
  process, published ports, ADB ports) whenever they change; the gateway
  sends `sessions` whenever the user's ready sessions change and `publish`
  when the portal changes the computer's ports. The client keeps the chosen
  ports on disk.

The api's `GET /api/v1/ssh/computers` asks every replica
(`GET /v1/users/{user}/computers`) and `PUT /api/v1/ssh/computers/{id}/published`
goes to the replica that holds the computer, which forwards it as a
`publish` message. The UI's **Computers** page shows each connected computer
with its listening ports as toggles and its ADB ports, plus the connect
command; the dock's laptop button counts connected computers.

### The gateway is not a shell server

| SSH request                              | Behaviour                                                                                                                                                                    |
| ---------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| login                                    | Only certificates from the api's CA whose principal is the requested `user-…` name; a plain key, another CA, an expired certificate or a session slug as the user name fail. |
| `session` channel                        | Only the control subsystem. `shell` and `exec` print a one-line hint and exit with status 1; other subsystems (sftp) are refused. Nothing is ever executed.                  |
| `direct-tcpip`                           | Only `{session}:5555` of the user's own ready sessions with `allowADB`. Every other destination is refused — the gateway must never become a proxy into the cluster.         |
| `tcpip-forward` / `cancel-tcpip-forward` | Allowed when `allowReverse` is on and the port is inside `reversePorts` (default `1-65535`). The bind address is ignored; the port is published on the devices' loopback.    |
| agent forwarding, X11, `streamlocal`     | Refused.                                                                                                                                                                     |

The version string is OpenSSH's; only an accepted certificate gets the banner
with the logo, login and hostname (decision #47). The gateway sends
`keepalive@openssh.com` every `keepaliveInterval` and closes a connection
whose client misses two, so a dropped laptop releases its ports; the client
does the same in the other direction and reconnects with backoff.

### Tunnels to the device

The gateway never talks to ADB or the device directly; the session's agent
does, through a tunnel endpoint on a **separate agent port**
(`tunnelListen`, default `:8081`) that the api's browser proxy cannot reach:

- **ADB** — per SSH channel the gateway opens `WS /tunnel/adb` on the agent
  and splices bytes. The agent connects it to Android's adbd
  (`adbAddr`, default `127.0.0.1:5555` inside the pod), next to the agent's
  own adb server connection.
- **Published ports** — per port and device the gateway opens
  `WS /tunnel/reverse/{port}`. The agent runs `adb reverse tcp:{port}
  tcp:{local}` so the device's `localhost:{port}` lands on an agent listener,
  and multiplexes each incoming connection as a `hashicorp/yamux` stream over
  that WebSocket; the gateway turns each stream into a `forwarded-tcpip`
  channel to the client. Closing the forward or the connection runs
  `adb reverse --remove`.

Using `adb reverse` instead of a host alias inside the device keeps this
provider-agnostic: physical phones get the same feature for free.

Both endpoints carry the login in `X-Holtdroid-User`; the agent keeps the
open tunnels (`internal/agent.Tunnels`) and streams them to the UI. A tunnel
endpoint that fails before the upgrade answers with a plain HTTP status
(409 for a port already published, 502 when adb fails). When one direction
of a spliced stream ends, it is half-closed where the other end can do that
(TCP, SSH channels, yamux streams) and the rest gets 30 s to finish; the ADB
WebSocket can't half-close, so its end closes both directions (adb never
half-closes). The fake provider serves the same handler with its small adbd
and loopback listeners as device ports (`Provider.DialDevice` is "an app on
the device" in tests).

The session page's **SSH** card shows the device's tunnels live from the
agent's `GET /v1/tunnels` SSE; while its panel is open it asks with `?probe=true`,
and each published port is probed through its own tunnel and coloured
(decision #52). It also shows this device's ADB port on each connected
computer, or the connect command when none is connected.

### Configuration

```yaml
# ssh-gateway
listen: ":2222"
httpListen: ":8080" # internal API for the api, /v1/health
hostKey: file:/run/secrets/ssh/host_ed25519 # PEM; stable across restarts and replicas; empty = temporary
apiURL: http://holtdroid-api-internal:8081
allowADB: true
allowReverse: true
reversePorts: "1-65535" # ports and ranges, comma-separated
maxTunnelsPerConnection: 32
activityInterval: 30s
refreshInterval: 5s
keepaliveInterval: 15s # a client that misses two in a row is disconnected
```

```yaml
# api
ssh:
  enabled: true
  gatewayURL: http://holtdroid-ssh-gateway-headless:8080 # every A record is asked
  publicHost: android.example.com # where clients connect; default: publicURL's host
  publicPort: 2222
  allowADB: true
  allowReverse: true
  maxTunnelsPerConnection: 32
  caKey: env:SSH_CA_KEY # PEM; empty = temporary
  codeTTL: 10m
  certificateTTL: 15m
  refreshTTL: 720h
  clientDir: /usr/share/holtdroid/connect # holtdroid-{os}-{arch} served to tunnel.sh
```

`holtdroid dev` runs the whole gateway in-process (`--ssh :2222`, internal
API on `--ssh-api :8092`, temporary host and CA keys) against the fake
devices' tunnel endpoints (`--tunnels :8091`) and serves client builds from
`bin/connect` (`make connect`).

Exposure is a plain TCP Service (LoadBalancer/NodePort) or an ingress TCP
route (Traefik `IngressRouteTCP` on a dedicated entrypoint). The chart
(`sshGateway.*`) renders the Deployment, a headless Service the api uses to
reach every replica, the SSH Service, the api's `ssh` section, and a
NetworkPolicy rule that lets only the gateway reach the agents' tunnel port.
The emulator provider publishes that port as `tunnelPort` (default 18581, decision #161)
and reports it as the session's `tunnelUrl`. A provider on a network the api
doesn't trust (decision #242) serves the tunnel endpoints behind its token;
the api gives the gateway its own `/internal/tunnels/{provider}/{id}` for
them and proxies the WebSocket there, so the gateway needs no provider
credentials and the provider still opens no connection (decision #244).

## ADB in the browser

The session page also speaks adb itself (decision #51): Tango's
`@yume-chan/adb` runs the protocol in the browser over one WebSocket,
`/s/{provider}/{id}/adb`, which the api proxies to the agent's `WS /adb`
with the signed-in user in `X-Holtdroid-User`. The agent relays packets to
adbd like it does for the SSH gateway's `/tunnel/adb`, refusing the services
that would restart adbd or the device. On a phone the agent is the device
end itself and replays allowed services through the host adb server
(decision #68, "Physical devices" below).

```
browser (Tango) ──WS /s/…/adb──▶ api proxy ──WS /adb──▶ agent ──TCP──▶ adbd
                 adb.browser / adb.ownerOnly      packet filter
```

On that connection the page runs its tools: Logcat (binary `logcat -B`,
filtered to the app's uid, a toast on crashes), Files (sync protocol),
Terminal (shell v2 pty), Deep link (`am start -a VIEW`, history in the
browser), and the app card (permissions, force
stop, clear data, doze, standby bucket) and device card (props, WebView
provider, bug reports) next to the phone. The connection opens when the device is first ready and lives
as long as the page, so logcat survives app restarts.

## Recordings

Sessions are recorded by their agent and rendered by the browser
(decision #96, `internal/recording`, `web/src/lib/recording`):

```
device ─scrcpy H.264─▶ agent ──tee──▶ viewers' WebSockets
                         │ fMP4 segments, events.jsonl.gz, logcat.log.gz, devtools.jsonl.gz, thumb.jpg, manifest.json
                         ▼ PUT /internal/recordings/{user}/{id}/{secret}/{file}
                        api ──▶ storage: recordings/meta/…, recordings/files/…, recordings/shares/…
                         ▲ GET /api/v1/recordings/{id}/files/…, /events, /devtools (or /api/v1/shared/{token}/…)
browser: mediabunny decodes one init+segment at a time; the player shows the
         moment, network, device, load cards | phone | tools (findings, logcat, network,
         console, WebSockets, cache) as HTML over a one-track timeline, and the MP4
         download (WebCodecs encode into OPFS) draws phone | panels on a canvas
```

The recording taps the newest shared H.264 viewer stream (one tap per
server however many viewers it has, decision #221) and, while nobody
watches in H.264, runs a stream of its own (`recordings.stream`: 1024 px, 15 fps, 1 Mbit/s,
sent in `RecordingTarget.stream`, decision #227).

The timeline's lanes are derived in the browser (`web/src/lib/recording/lanes.ts`)
and drawn on one track as change icons and event ticks (decision #192):
Screen from the video segments' sizes, `screen` events (the agent subscribes
its `ScreenState` poller while it records) and, for older recordings, the
portal's power and lock buttons; App from `status.appRunning` plus crashes
and ANRs scanned from the logcat chunks; Network from `device` and `network`
events; Events from touches, failed requests, console errors and closes.

The agent's `devtoolsWatch` (`internal/agent/cdpwatch.go`, decisions #112,
#114) keeps one CDP connection to the browser target of every WebView
process for as long as the agent runs. It auto-attaches (flat sessions,
paused until set up) to every tab, iframe, worker and service worker,
enables `Network`, `Runtime` and `Log` in each (`internal/agent/cdprecord.go`)
and makes each attach its own children; a WebView without a browser target
gets its pages followed one by one. It tracks open sockets and requests in
flight all the time but writes lines only while a recording runs, starting
with the targets and sockets already open. It writes requests (with bodies up to 1 MB, except images, media and fonts),
console messages with their objects as JSON, exceptions, browser messages,
and WebSocket and EventSource frames. A socket whose frames look like video
or another media stream (container or picture signatures, or a steady flow
over a few seconds) is marked `stream` and its frames are only counted.

The api creates the recording at launch (`CreateSession.recording`, the
agent starts at its first `ready`) or on request (`POST /v1/recording`),
stops it before a session is stopped or reaped, sweeps expired recordings
every `recordings.sweepInterval` and enforces the per-user quota when
manifests arrive. Agents never get storage credentials; the upload URL's
secret is checked against the recording's meta.

## App descriptions

`internal/api/apps.go`, `web/src/components/app-description.tsx` (decision #129):

```
browser ─PUT /api/v1/apps/{package}─▶ api ──▶ apps.storage (or storage): apps/<package>.json {description, updatedBy, updatedAt}
        ◀─GET /api/v1/apps── api (lists apps/ and reads each file)
```

## Pixel perfect

Design mockups compared with pictures of the screen (decisions #106, #201, `internal/api/pixelperfect.go`,
`internal/api/recpixel.go`, `web/src/lib/pixel-perfect`, `web/src/components/session/pixel-perfect`):

```
browser ─POST/PUT/DELETE /api/v1/pixel-perfect─▶ api ──▶ storage: pixel-perfect/<user>/<id>.json|.img|.thumb|.used
        ◀─GET /api/v1/pixel-perfect/{id}/image── api (rewrites .used at most hourly)
        ◀─GET /api/v1/pixel-perfect/{id}/thumbnail── 160 px JPEG for lists, from the browser or made by the api (#109)
        ─GET /s/…/v1/device/screenshot (about once a second while the tab is shown and not paused)─▶ agent
        ─GET /s/…/v1/device/insets─▶ agent ─dumpsys window─▶ status and navigation bars: the default padding
browser: the screenshot with the reference laid out over it (fitted inside the padding, never stretched),
         opacity and blend on a canvas, the padding hatched, marked areas, a loupe; Export draws one JPEG
        ─POST /api/v1/sessions/{p}/{id}/recording/pixel-perfect (screen.png, reference.png, frame JSON)─▶ api
             ─GET /v1/recording─▶ agent (which recording, its time)
             ──▶ recordings: files/<user>/<rec>/pixel-<id>-screen.png|-reference.png, meta/<user>/<rec>.pixel.json
player:  RecordingDetail.pixel → the recording's Pixel perfect tab: the frames read through its files
         (or the .holtdroid bundle), viewed with opacity, blend and the loupe, exported the same way
```

The api only stores; quota (`pixelPerfect.quota`, per user) is checked on upload, and a sweep every
`pixelPerfect.sweepInterval` deletes references not opened for `pixelPerfect.maxAge`. Frames saved
into a recording belong to it: they count against `recordings.quota`, keep a short recording from
being dropped, and go with its share link, its export and its deletion.

## Microphone

What the device's microphone hears (decision #146, `internal/agent/microphone.go`,
`images/session/Mic.java`, `internal/api/media.go`):

```
browser ─POST/DELETE /api/v1/media─▶ api ──▶ storage: media/<user>/<id>.json|.bin (media.quota per user)
        ─PUT /api/v1/sessions/{p}/{id}/microphone {source, mediaId?}─▶ api ─PUT /v1/microphone {fileUrl}─▶ agent
        ─WS /s/…/microphone/browser (16-bit mono, 48 kHz)──────────────────────────────────────────────▶ agent
agent ─GET <internal>/internal/media/<user>/<id>─▶ api   (one file kept in the agent's cache)
agent: ffmpeg -re (sine, aevalsrc beeps, pink anoisesrc, file on repeat) or the browser's samples
       ─adb forward localabstract:holtdroid_mic_*─▶ Mic (app_process as root): AudioPolicy with a loop-back
       AudioMix over every capture preset → remote submix ← AudioTrack from createAudioTrackSource
apps' AudioRecord (any preset, WebView included) ─▶ remote submix; the helper's exit drops the policy
```

## Camera

What the device's camera shows (decision #155, holtdroid-redroid `build/camera/hal.cpp`,
`internal/agent/camera.go`):

```
browser ─PUT /api/v1/sessions/{p}/{id}/camera {source, mediaId?}─▶ api ─PUT /v1/camera {fileUrl, image}─▶ agent
        ─WS /s/…/camera/browser (JPEG frames, 15 a second)─────────────────────────────────────────────▶ agent
embedder (Molo) ─PUT /v1/camera/file (raw image/video body, ≤ 64 MiB, #237)───────────────────────────────▶ agent
app ─Camera2─▶ cameraserver ─AIDL ICameraProvider/holtdroid/0 (lazy: started on open, exits after close)─▶ HAL
HAL ─connect @holtdroid-camera "<w> <h> <fps>"─▶ agent: ffmpeg (smptehdbars + clock | black | file | browser)
    ◀──────────────── I420 frames, portrait picture turned a quarter, whole frames only ──────────────────
HAL: scales into each YUV buffer (AHardwareBuffer lock, CPU), JPEG with stb for BLOB streams
```

## Security model

- Sign-in is `auth.mode`: `anonymous` (random names), `password`, `oidc`,
  `header` (trusted forward-auth proxy), `users` or `none`. All but `header`
  and `none` use a signed JWT cookie (decisions.md #17). `/api/v1/auth*`,
  the static UI are public; everything else under `/api/`
  and `/s/` requires an identity. `allowedGroups` restricts `oidc`/`header`.
- Frida scripts (decision #198): users keep scripts with typed parameters
  in the api's storage, personal or global; a launch resolves the chosen
  ones with their values into `scripts/launch/{id}.json` and hands the
  agent its internal URL (`CreateSession.Scripts`). The agent runs each
  in every instrumented app start, after Holtdroid's `agent.js` loads and
  before resume, inside that script (`runUser` from `frida/user.ts`, so
  there is one Java bridge per process) with `Java`, frozen `params` and a
  `console` mirrored to logcat as `frida:<name>`.
- Traffic rules and DNS rewrites (decision #202) are library kinds next to
  Frida code; the launch bundle is `{frida, mitm, dns}`. Rules compile into
  the agent's go-mitmproxy addon (`internal/agent/mitm/rules.go`), DNS
  rewrites merge into the agent's resolver, both before the app starts. A
  session's Scripts tab runs Frida code into the live app
  (`/v1/scripts/run`, log on `/v1/scripts/log`) and edits the proxy's rules
  (`/v1/mitm/rules`).
- The WebDriver gateway (decision #196, design/webdriver.md) serves W3C
  `/wd/hub` from the api: a new session launches a device like the UI does,
  waits for `ready` and asks the agent to start chromedriver for the app's
  major version (fetched once per milestone from Chrome for Testing through
  `/internal/chromedriver/{major}`); commands are proxied to the agent's
  `/webdriver/*`, and the session id carries provider, session and
  chromedriver id so the api keeps no state.
- The `users` mode (decisions #103, #245, `internal/users`) keeps users and the
  provider accounts connected to them in the api's database. People sign in
  through `auth.users.providers`; Slack is limited to one workspace and
  GitLab to listed groups, checked in `internal/auth` before the directory.
  Its cookie carries only the user id: every request looks the user up, so
  deleting a user or changing a role takes effect at once, and a user with
  an empty role (waiting for approval) gets 403 everywhere but
  `/api/v1/auth*`. The sign-in state is in a short-lived signed cookie,
  not in the database, and sessions are not extended. Access tokens (decision #197) are
  `hd_…` secrets kept as SHA-256 hashes next to the user, with scopes
  (`api`, `webdriver`) and an expiry; `tokenIdentity` looks them up and
  then the user, and `tokenScopes` keeps them off account settings,
  enrollment codes and the browser ADB socket. Per-user limits
  (devices at once, session TTL, recordings quota, app data save size,
  Pixel perfect references) are
  resolved user → role (`auth.users.limits`) → server setting.
- Android shares the node's kernel and keeps `CAP_SYS_ADMIN` in its user
  namespace, so root in a session (the agent's adbd, the browser's ADB
  shell) can reach the node (decisions #82, #173) even though the container
  isn't privileged and sees only its own devices. Run them in a dedicated namespace on nodes
  dedicated to sessions, for users you trust with those nodes.
- Agents are reachable only from the api, their provider (status, installs)
  and the ssh-gateway (NetworkPolicy in the chart); every browser request goes through the api's proxy and auth.
  The agent's tunnel port is never proxied to browsers.
- The ssh-gateway executes nothing and forwards only to the session's ADB and
  to explicitly published device ports; see "SSH access".
- Session owners are recorded; any authenticated user can see sessions, only
  the owner or a member of `adminGroups` can stop them.
- Secrets are referenced, never stored in config files or the repo; see
  [contracts.md](contracts.md#configuration-and-secrets).
- Every action that changes something (sign-in/out, session launch, stop,
  reap, extend, install, location switch, clipboard writes through the agent
  API, artifact upload/update/delete, computer enrollment, SSH connections and
  tunnels) is an audit event: a JSON line with `"log":"audit"` and a schema
  version on stdout of the api or the ssh-gateway, optionally also OTLP logs
  and a batched webhook (`audit`, decision #44). Session actions
  also land in the api's `session_events` table through the same call. The
  api keeps a bounded list of recent events (`audit.store`, optionally a
  JSON lines file) that admins browse on the Audit log page; the
  ssh-gateway forwards its events there (decision #48). The Usage page
  reads `session_events` back (launch, extend, stop, reap) through
  `/api/v1/admin/stats/sessions` and draws its charts in the browser
  (decision #195).

## Observability

Each service can serve Prometheus metrics on a separate port and export
OpenTelemetry traces over OTLP/HTTP (`telemetry`); both are off by
default. Contract clients and servers propagate W3C trace context, so a
launch shows up as one trace through the api, the provider and the agent.
The chart adds a `metrics` port to every pod, a `PodMonitor` for the
components and session pods, and lets the scraper past the sessions
NetworkPolicy. Metric names and the audit schema are listed on the public
"Monitoring and audit" page.

## Physical devices

The first stage exists (decision #67): `provider-physical` runs phones
without root, with the session agents inside its own process, a launcher
instead of Frida, `SlotCapabilities` per phone and a state file. Mitigation
1, the filtering ADB proxy, exists too (decision #68), and so does VPN over
the USB cable: Holtdroid Tunnel on the phone, `adb reverse`, a per-session
sing-box on the host (decision #69). Root mode per phone exists as well
(decision #80): through Magisk `su` the agent runs Frida, the system
language and clock, app data, fake GPS and timezone that follow the VPN
location, a real Wi-Fi network joined through su with all traffic redirected
through the tunnel by iptables TPROXY (no VpnService, no tun, so anti-VPN apps
accept it; it falls back to the VpnService tunnel with a Frida VPN→Wi-Fi
relabel when no `wifi` SSID is set, and a kernel-route tun is behind the
off-by-default `transparentTunnel` flag), root hidden from the app under test
(Magisk DenyList) and a calls lockdown. That `su` escalation is transitional: it
grants `su` to the shell uid, so the layer-3 hardening below (token-auth
frida-server, `su` denied to the shell, a root watchdog) is still the plan,
as is the rest of this section.

A `provider-physical` service manages an inventory of rooted phones (Magisk)
plugged into a host over USB. Slots are phones instead of nodes, one
long-lived agent per phone, `display: scrcpy` through the same bridge in its
agent, VPN through Holtdroid Tunnel over USB (decision #69), and session
end triggers a cleanup instead of a Pod delete. Nothing in api, web or the
contracts needs to change for it; that is the bar every contract change must
keep meeting.

### Threat model

A redroid device is disposable: whatever a user does to Android dies with
the Pod (its root reaches the node, see "Security model" above). A
phone is not, and anyone with `adb shell` runs as the `shell` uid, which can
do a lot without root:

| Threat                                 | How, from ADB or the screen                                                                                             |
| -------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| Lock screen PIN/password               | `locksettings set-pin`, or Settings on the screen                                                                       |
| Google account, then FRP after a reset | Settings → Accounts on the screen                                                                                       |
| Factory reset                          | Settings, or `reboot:recovery` and the recovery menu                                                                    |
| Bootloader unlock / flashing           | `reboot:bootloader`, `fastboot flashing unlock` if OEM unlocking is on                                                  |
| Cut off our own access                 | `settings put global adb_enabled 0`, `svc usb setFunctions …`, Developer options off                                    |
| Persistence across sessions            | Device admin or accessibility apps, input methods, extra users or a work profile, a second device owner                 |
| Broken base system                     | `pm uninstall --user 0` / `pm disable-user` of system apps, `settings put` in global/secure/system, Wi-Fi/airplane/time |
| Root for the user                      | `su` from the shell uid, or a client talking to frida-server (root) through a forwarded port                            |
| Network ADB                            | `tcpip:5555` exposes adbd on the phone's network                                                                        |

### Mitigations, in layers

1. **ADB goes through a filtering proxy, never raw.** On a phone the agent's
   `/tunnel/adb` endpoint is not a byte splice to adbd: the agent speaks the
   device side of the adb protocol itself (CNXN without auth, since the SSH
   gateway already authenticated the user), reads every `OPEN` service string
   and replays allowed ones through the host adb server
   (`host:transport:<serial>`). Always refused: `reboot:` in any mode,
   `root:`, `unroot:`, `remount:`, `tcpip:`, `usb:`, `sideload:`,
   `disable-verity:`, `enable-verity:`, `reverse:` (the device would reach
   the provider's host) and forwards to frida-server's ports. Shell commands can't be filtered reliably (`sh -c`,
   `eval`, base64), so `shell:`/`exec:` are a per-provider policy:
   `adb.shell: full | allowlist | off`, with the allowlist covering what IDEs
   need (`adb install` via `abb_exec:package`/`exec:cmd package install`,
   `logcat`, `am`, `pm list`, `getprop`, one command each, no shell
   operators); `sync:` push/pull, `jdwp`, forwards and `framebuffer:` carry
   no commands and pass with every setting. The
   default for phones is `allowlist`; the portal's own features (install,
   screen, DevTools, clipboard, logcat) don't need user shell at all.
2. **A device-owner app (our own minimal DPC)** provisioned once on a fresh
   phone without accounts (`dpm set-device-owner`, never `testOnly`, so the
   shell can't remove it). It sets `DISALLOW_MODIFY_ACCOUNTS`,
   `DISALLOW_FACTORY_RESET`, `DISALLOW_SAFE_BOOT`, `DISALLOW_ADD_USER`,
   `DISALLOW_ADD_MANAGED_PROFILE`, `DISALLOW_OEM_UNLOCK` where supported,
   `setPermittedAccessibilityServices`/`setPermittedInputMethods` to the
   system ones, and an enterprise FRP policy (`setFactoryResetProtectionPolicy`)
   with the operator's account, so even a reset phone unlocks only for them.
   Setting a PIN can't be forbidden, but the DPC registers a reset-password
   token up front and clears a foreign PIN with `resetPasswordWithToken`. It
   must not set `DISALLOW_DEBUGGING_FEATURES` — that kills our ADB too.
3. **Root stays ours.** Root is needed for Frida (decision #1), but not for
   the user: Magisk's superuser policy denies the shell uid, adbd is the
   production (non-root) one, frida-server is started by a Magisk boot script
   with token authentication and is reachable only through the agent. A small
   root watchdog (Magisk service script) re-asserts `adb_enabled=1`, the USB
   functions and Developer options, so the "cut off our own access" row
   becomes a blip instead of a trip to the phone.
4. **Cleanup and verification between sessions.** No snapshots on a phone, so
   the agent and the DPC restore a baseline: uninstall every package not on
   the device's allowlist, `cmd package install-existing` / `pm enable` for
   system apps, clear a PIN through the token, wipe `/sdcard`, reset
   `settings` (global/secure/system) to a recorded snapshot, Wi-Fi, time,
   locale, then check: no accounts, no extra device admins or users, DPC is
   still device owner, OEM unlocking off, root watchdog alive. A phone that
   fails the check is marked `quarantined` (not offered for sessions, visible
   to admins) instead of being handed to the next user. An ephemeral
   secondary user per session (`pm create-user --ephemeral`) is a cleaner
   alternative to evaluate, at the cost of binding scrcpy, DevTools and the
   DPC to that user.
5. **Physical and network.** Phones stay on USB to the host (no wireless ADB
   in production; if used, on an isolated network). The host's USB hub
   should support per-port power switching (`uhubctl`) so a hung phone can
   be power-cycled remotely; the agent can `fastboot reboot` a phone left in
   the bootloader.

Residual risk, documented for operators: a user with `adb.shell: full` can
still make a phone unusable for a while (reboot loops, airplane mode, broken
settings until cleanup); recovery from a damaged base system may need hands
on the phone. Untrusted users should get `allowlist` or `off`.

## Docker-only deployment (`provider-docker`)

Kubernetes is not required by the design, only by `provider-emulator`. The
`provider-docker` service implements the same Provider contract against the
Docker Engine HTTP API (`/v1.44`, plain `net/http` over Unix socket or TCP) on
one Linux x86_64 host (decision #207):

| Concern            | Kubernetes (`provider-emulator`) | Docker (`provider-docker`)                                                                                    |
| ------------------ | -------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| Session state      | Pod labels/annotations           | Container labels (`holtdroid.session=…`) + optional `stateFile` for mutable `lastActivity`/`artifactRef`/holds |
| Slots              | `slotsPerNode` on matching nodes, or `slots` bound to no node (`mode: elastic`) | Fixed `slots` per host (CPU/RAM budget)                                                                       |
| VPN                | `vpn` container in the Pod       | `sing-box` container owns netns; `android` and `agent` join it with `network_mode: container:<vpn>`           |
| Without VPN        | Pod netns                        | `android` container owns netns; `agent` joins it with `network_mode: container:<android>`                     |
| Per-session secret | Secret with ownerReference       | `config.json` uploaded into `vpn` container via `PUT /containers/{id}/archive` before start                   |
| Devices & seccomp  | `session-devices` NRI plugin     | `CapAdd`, `SecurityOpt` (`seccomp=<json>`, `apparmor=unconfined`), `Devices` and `DeviceCgroupRules` directly |
| Agent reachability | Pod IP                           | Container IP on the shared Docker bridge network (`network`, auto-detected when empty); with `publicURL`, the provider's `/agents/{id}` proxy |
| Cleanup            | Owner references                 | Remove all containers and `/data` volume carrying the session label                                           |
| Persistent devices | not offered (501)                | Volume `holtdroid-device-{id}` outlives runs; a run's containers carry `holtdroid.device={id}` and mount it    |

Both providers share the runtime-neutral redroid spec (`session`:
screens, boot args including `gpu: ""` software fallback, agent env,
capabilities, seccomp profile and `/proc/devices` binder parser) so they cannot
drift. The agent's cgroup metrics (`internal/agent/metrics.go`) also accept
`HOLTDROID_CONTAINERID` alongside `HOLTDROID_PODUID`. Several Docker hosts are
simply several providers in the api's `providers` list. Ready-to-run Compose
setup: `deploy/docker/compose.yaml`. Caveat: the provider needs the Docker
socket, i.e. root on that host — documented next to the privileged-pod warning.
Remaining macOS and arm64 questions: [docker-compose.md](docker-compose.md).

### A provider on another network

A Docker host the api's network must not trust (decision #242) runs
provider-docker with `publicURL`, `token`, `tls` and `relay.listen`. The api
reaches it only over HTTPS with a bearer token: the provider API, agents
through `/agents/{id}` (the provider strips `Authorization` and cookies),
and `GET /v1/relay`, a WebSocket the api opens and keeps (backoff up to
30 s). Agents fetch the api's internal endpoints from the relay listener,
which sends each request over the newest api connection as a yamux stream;
the api answers with `AgentInternalHandler`, never the ssh-gateway's
endpoints. The api rewrites its `internalURL` to the provider's
`internalURL` in every URL it hands that provider's agents
(`rebaseCreate`, installs, media, recordings, chromedriver) and drops
browsers' cookies and `Authorization` on the way out (`internal/remote`).
No connection ever starts on the provider's side. Tunnels are not offered
there: the ssh-gateway can't reach such agents.

### Persistent devices

`provider-docker` and the fake provider implement the optional Devices
extension of the Provider contract (decision #229,
[contracts.md](contracts.md#devices-optional-extension)). A device is a
named data volume with its spec in labels; starting it creates a run, an
ordinary device-mode session whose Android container mounts that volume as
`/data`. Stopping, deleting the run's session or reaping it removes the
containers and keeps the volume; only `DELETE /v1/devices/{id}` removes it.
The agent of a run is in device mode: no APK, no home screen edit, always a
resume, and the boot keyguard dismissed (decision #231). The portal doesn't use devices yet; Molo drives them through
`contract.ProviderClient` and its own power-mode scheduler.
