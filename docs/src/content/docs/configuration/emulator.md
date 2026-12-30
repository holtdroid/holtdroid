---
title: Emulator provider
description: Run sessions as redroid Pods (Android on the node's kernel) on Kubernetes, several per node.
sidebar:
  order: 6
---

The `provider-emulator` service runs every session as a Pod with
[redroid](https://github.com/remote-android/redroid-doc), Android 15 in a
container on the node's own kernel, so several sessions share a node. It
creates the Pods in its own namespace and needs a ServiceAccount allowed to
manage Pods and Secrets there, to create and update its maintenance
ConfigMap, and to list Nodes cluster-wide (the Helm chart creates all of it).

```yaml
listen: ":8080"
kubeconfig: "" # empty: the Pod's service account
namespace: holtdroid
slots: 0 # cap over all nodes; 0: no cap
slotsPerNode: 1
nodeSelector: "holtdroid/sessions=true" # a label selector
tolerations:
  - { key: dedicated, operator: Equal, value: nas, effect: NoSchedule }
image: ghcr.io/holtdroid/holtdroid-session:0.1.0 # the agent
imagePullPolicy: IfNotPresent
imagePullSecrets: []
agentPort: 18580
tunnelPort: 18581
redroid:
  images: # Android version → image; the newest is the default
    "15": ghcr.io/holtdroid/holtdroid-redroid:15
  screens: [] # the built-in presets; see below
  refreshRates: [30, 60] # Hz; the first is the default
  gpu: /dev/dri/renderD128
  dataSize: 8Gi
  dexopt: skip # compiler filter for installs; empty keeps the image's
  shell: allowlist # what users' ADB may run inside Android: allowlist | full | off
  privileged: false # true: a privileged Android container, for runtimes without NRI
  args: [] # more redroid boot arguments
resources: # the Android container
  requests: { cpu: 500m, memory: 1536Mi }
  limits: { memory: 3Gi }
agentResources:
  requests: { cpu: 100m, memory: 256Mi }
  limits: { memory: 1Gi }
nodes:
  big-node: # a node name
    slots: 6
    names: [Fox, Owl, Lynx] # what users see for slots 1–3; the rest show their ids, big-node-4, …
    resources: # replaces resources above on this node
      requests: { cpu: "1", memory: 2Gi }
      limits: { memory: 4Gi }
vpn:
  locations: [] # see below; empty means no VPN sidecar
maintenance: holtdroid-emulator-maintenance # ConfigMap for maintenance holds; empty turns them off
nodeInfo:
  selector: "app.kubernetes.io/component=node-info" # node-info Pods in the namespace; empty: none
  port: 8090
```

| Key                        | Meaning                                                                                                                                                                                                                                                                                                                                                    |
| -------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `kubeconfig`               | Path to a kubeconfig. Empty uses the in-cluster service account                                                                                                                                                                                                                                                                                            |
| `namespace`                | Where session Pods and their Secrets are created                                                                                                                                                                                                                                                                                                           |
| `nodeSelector`             | [Label selector](https://kubernetes.io/docs/concepts/overview/working-with-objects/labels/#label-selectors) for nodes that may run sessions. See [Node requirements](#node-requirements)                                                                                                                                                                   |
| `tolerations`              | Taints session Pods tolerate. Nodes with other `NoSchedule`/`NoExecute` taints are not used                                                                                                                                                                                                                                                                |
| `slots`                    | Maximum concurrent sessions over all nodes; `0` means no cap                                                                                                                                                                                                                                                                                               |
| `fillOrder`                | Node names, one per slot, in the order free slots are handed out: the nth occurrence of a node is its slot n. `[core, core, k3s-1, k3s-2, k3s-3, core, core, core, core]` fills two slots on `core`, then one on each k3s node, then the rest of `core`. Slots beyond the list follow, by node name                                                        |
| `slotsPerNode`             | Sessions per node, unless `nodes.<name>.slots` says otherwise                                                                                                                                                                                                                                                                                              |
| `image`, `imagePullPolicy` | Session image: the agent with adb, Frida, scrcpy-server and ffmpeg (the replaced microphone and camera). The pull policy applies to the redroid image too; images the [pre-pull](#helm-chart) DaemonSet has on every node start with `IfNotPresent`                                                                                                        |
| `imagePullSecrets`         | Secret names for pulling the images                                                                                                                                                                                                                                                                                                                        |
| `agentPort`                | Port the agent listens on inside the Pod; the api reaches it at the Pod IP. Android shares the Pod's network, so a device can't use this port (decision #161)                                                                                                                                                                                              |
| `tunnelPort`               | Port of the agent's tunnel endpoints, reachable only by the ssh-gateway; taken on the device as well                                                                                                                                                                                                                                                       |
| `redroid.images`           | Android version → image, [holtdroid-redroid](https://github.com/holtdroid/holtdroid-redroid) tagged by version: multi-arch `linux/amd64` and `linux/arm64` (Android 12–16, native `arm64-v8a` on `arm64` and ARM64 translation on `amd64`) plus Android 11 on `amd64`. The launch dialog offers the versions; the newest is the default                    |
| `redroid.screens`          | Screens the launch dialog offers (`id`, `label`, `like`, `width`, `height`, `dpi`, `cutout`); the first is the default. Empty takes the built-in presets, see [Screens](#screens-and-android-versions)                                                                                                                                                     |
| `redroid.refreshRates`     | Display refresh rates in Hz a launch may pick, fixed at boot; the first is the default (`[30, 60]`). 30 Hz halves what apps, WebGL and SurfaceFlinger draw, see [Refresh rate](#refresh-rate)                                                                                                                                                              |
| `redroid.shell`            | What users' ADB may run inside Android: `allowlist` (default), `full` or `off`, see [Users' ADB](#users-adb-inside-android)                                                                                                                                                                                                                                |
| `redroid.gpu`              | DRI render node Android renders on                                                                                                                                                                                                                                                                                                                         |
| `redroid.dataSize`         | Size limit of the `emptyDir` holding Android's `/data`                                                                                                                                                                                                                                                                                                     |
| `redroid.dexopt`           | ART compiler filter for installs (`pm.dexopt.install` and its bulk variants): `skip` (default) installs without dexopt and the app runs from the APK under the JIT, saving seconds on big APKs; Android 11 rejects `skip` and gets `verify`. `verify`, `speed-profile` or `speed` trade install time for faster first runs; empty keeps the image's filter |
| `redroid.privileged`       | `false` (default): the Android container gets a fixed set of capabilities, a default seccomp profile and only the devices Android needs, from the [session-devices plugin](#session-devices). `true`: a privileged container, for runtimes without NRI                                                                                                     |
| `resources`                | Android container resources. Leave out a CPU limit: a busy session may borrow idle cores                                                                                                                                                                                                                                                                   |
| `agentResources`           | Agent container resources                                                                                                                                                                                                                                                                                                                                  |
| `nodes`                    | Per-node overrides by node name: `slots`, `resources`, and `names`, the labels users see for its slots, in order (Inventory shows the id too)                                                                                                                                                                                                              |
| `vpn`                      | Per-session VPN, see below                                                                                                                                                                                                                                                                                                                                 |
| `sessionTelemetry`         | Metrics port and tracing settings passed to session agents, see [Monitoring](/operations/monitoring/)                                                                                                                                                                                                                                                      |
| `maintenance`              | Name of the ConfigMap in `namespace` that keeps maintenance holds. The provider creates it on the first hold. Empty turns holds off                                                                                                                                                                                                                        |
| `nodeInfo`                 | Label `selector` and `port` of the `holtdroid node-info` Pods that describe session nodes on the Inventory page. Empty selector: Node objects only                                                                                                                                                                                                         |

More keys choose where capacity comes from; [Capacity and autoscaling](/configuration/autoscaling/)
explains them:

| Key                    | Default | Meaning                                                                                                                                                                             |
| ---------------------- | ------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `mode`                 | `nodes` | `nodes`: slots on the nodes that exist. `elastic`: `slots` devices bound to no node, so a cluster autoscaler can add nodes, also from zero                                          |
| `arch`                 | empty   | `amd64` or `arm64`. Empty: detected from the nodes, `amd64` in `mode: elastic`. Nodes of the other architecture aren't used                                                         |
| `elastic.names`        | `[]`    | Labels of elastic slots, in order; the rest are "Device N"                                                                                                                          |
| `elastic.startTimeout` | `10m`   | A session that no node has taken for this long fails                                                                                                                                |
| `podAnnotations`       | `[]`    | Annotations of session Pods, `{ name, value }` each. The chart takes a map in `session.podAnnotations` and sets the ones that keep autoscalers from removing a node under a session |

The rest of this section describes `mode: nodes`.

Every matching node has `slotsPerNode` slots, named `<node>-1`, `<node>-2`,
…, and labelled with those ids unless `nodes.<name>.names` gives them
labels; the Inventory page shows both. A session takes the first free
slot, or the one picked in the launch dialog, and its Pod is pinned to that slot's node; slots of nodes that are
not Ready or are cordoned show as offline. Session state lives on the Pod,
so restarting the provider loses nothing. Run one provider replica per
namespace.

## Sizing

An idle session takes about 1 GB of memory and 0.05 of a core. Streaming a
screen that keeps changing costs about one core per 720p stream (video is
encoded in software inside Android), and WebGL in all sessions of a node
shares its GPU evenly. Measured on a Ryzen 7 5825U with Radeon graphics: six
sessions run side by side. Count on 1 core and 1.5 GB per slot, plus room for
whatever else the node runs.

## Node requirements

- Linux with binder (`CONFIG_ANDROID_BINDERFS`); ashmem is not needed.
- A GPU with a Mesa driver and a render node (`/dev/dri/renderD128`): Intel
  and AMD integrated graphics work. WebGL runs on it; WebGPU is not
  available in WebView. Without one set `redroid.gpu: ""`: Android draws on
  the CPU, and the node needs `/dev/dma_heap/system` for the screen stream.
- For [network conditions](#network-conditions): the `sch_netem`, `sch_htb`, `ifb`, `cls_u32`,
  `act_mirred` and `cls_matchall` kernel modules (stock distribution kernels
  have them; they load on first use).
- containerd and Kubernetes that support
  `securityContext.supplementalGroupsPolicy` (1.31 or newer); the pre-pull
  DaemonSet also uses image volumes (1.35, or the `ImageVolume` feature
  gate).
- A runtime with [NRI](https://github.com/containerd/nri) enabled for the
  [session-devices plugin](#session-devices): containerd 2.0 or newer (on
  by default), or CRI-O 1.26 or newer. Without it set
  `redroid.privileged: true`.
- **Nodes dedicated to sessions.** The Android container shares the node's
  kernel and keeps `CAP_SYS_ADMIN` in the node's user namespace, which
  Android's init and zygote need for their mounts, so root inside a
  session — frida-server, the agent's adb, and users' ADB with
  `redroid.shell: full` — can still reach the node (by mounting a fresh
  `/proc` and changing node-wide settings, for one). Keep session nodes free
  of anything else (taint them and set `nodeSelector`/`tolerations`). The
  provider narrows what Android gets and keeps the rest of the cluster out
  of its reach: the Android container isn't privileged (see
  [Session devices](#session-devices)), the chart's egress NetworkPolicy
  lets sessions reach only cluster DNS, the api and the internet (the LAN,
  node IPs and other Pods are carved out), the agent container runs without
  privileges (only `NET_ADMIN` in the Pod's network namespace, for network
  conditions), users' ADB runs only allowlisted commands by default, and the
  image's init wrapper keeps Android from rewriting the node's sysctls. See
  [Emulator isolation](/operations/emulator-security/) for the risks, what is
  enforced and what to add (AppArmor, kernel updates, separate nodes for
  untrusted APKs).

On `arm64` nodes sessions run `arm64-v8a` apps natively and nothing else. On
`amd64` nodes they run `x86_64` and 32-bit `x86` apps natively. Apps with only
`arm64-v8a` native code run through `libndk_translation`; separate ARM
executables don't (that would need `binfmt_misc` on the node). When a
version of an app has both an x86 and an ARM build, a launch on a virtual
device takes the x86 one; an ARM-only version of an app that has x86 builds
(Chrome 157 from APKMirror, say) can't be launched there.

## Pod layout

Each session Pod has three containers sharing one network namespace:

- `android`: the redroid image of the launch's Android version, as root,
  with an `emptyDir` on `/data`. Its boot arguments set the GPU and the
  launch's screen. It isn't privileged: see [Session devices](#session-devices).
- `agent`: the session image, without privileges (all capabilities dropped,
  except `NET_ADMIN` when VPN locations are configured: it shapes the VPN
  tunnel for [network conditions](#network-conditions)).
  It reaches Android's adbd at `127.0.0.1:5555` and frida-server at
  `127.0.0.1:27042`, roots adbd, enables the screen's cutout overlay,
  installs and instruments the app and serves the Agent API. The node's
  `/sys/fs/cgroup` is mounted read-only at `/host/cgroup` so the device card
  shows the `android` container's CPU, memory and swap (its limits, or the
  node's without them), and `/data` against `redroid.dataSize` rather than the
  node's disk.
- `vpn`: the sing-box sidecar, when locations are configured.

adbd listens on every address of the Pod; keep `networkPolicy` on so only
the api and the ssh-gateway reach the Pod, and its `egress` rules on so
Android reaches only cluster DNS, the api and the internet. Anything
in-cluster a sidecar needs, such as a shared VPN gateway, goes into
`networkPolicy.egress.extraEgress`.

## Session devices

Unless `redroid.privileged` is set, the Android container runs with:

- the capabilities Android's init and services ask for, and no others:
  `CHOWN`, `DAC_OVERRIDE`, `DAC_READ_SEARCH`, `FOWNER`, `FSETID`, `KILL`,
  `SETGID`, `SETUID`, `SETPCAP`, `NET_BIND_SERVICE`, `NET_ADMIN`, `NET_RAW`,
  `IPC_LOCK`, `SYS_CHROOT`, `SYS_PTRACE`, `SYS_ADMIN`, `SYS_BOOT`,
  `SYS_NICE`, `SYS_RESOURCE`, `WAKE_ALARM`, `BLOCK_SUSPEND` and `BPF`. It
  can't load kernel modules, set the clock, read the kernel log or use raw
  I/O, and holtdroid-redroid trims every init service's capabilities to
  this set (logd runs without its kernel-log and audit readers);
- Docker's default seccomp profile for these capabilities plus
  `userfaultfd`, which ART's garbage collector on Android 15 and 16 needs
  (without it every Java process rebuilds the boot image in memory and the
  container runs out of it); AppArmor unconfined (Android mounts filesystems
  all the time);
- `/sys` read-only except the virtual block devices' queues, which APEX
  activation tunes;
- only these devices, which `holtdroid session-devices` adds when the
  container is created: binder (any minor, since every container mounts its
  own binderfs), `/dev/loop-control` and `/dev/loop0`…`/dev/loop511` (APEX
  activation takes about 36 loop devices per session, numbered across the
  node), `/dev/fuse`, `/dev/net/tun`, `redroid.gpu`, the DMA-BUF system heap
  `/dev/dma_heap/system` when the node has it (software rendering needs it
  for the screen stream), and `/dev/kmsg` pointed at `/dev/null` so
  Android's logging stays out of the node's kernel log.

`holtdroid session-devices` is an [NRI](https://github.com/containerd/nri)
plugin: the chart runs it as a DaemonSet on the session nodes, as root
without capabilities, with the runtime's NRI socket (`/var/run/nri`) and
the GPU's render node mounted. It only touches the `android` container of
session Pods in the provider's namespace that carry the
`holtdroid/devices` annotation, which the provider sets on unprivileged
sessions, and replaces that container's seccomp profile with the one above
(the Pod asks for `RuntimeDefault`, which blocks `userfaultfd`). A session started while the plugin isn't running gets no devices
and fails to boot. In `mode: elastic`, where a new node starts both at once,
the plugin keeps the file `/run/holtdroid/<namespace>/session-devices` on the
node fresh while it serves the runtime, and an init container of the session
waits for it, for `elastic.startTimeout` at most.
`sessionDevices.kernelModules` makes the chart load modules such as
`binder_linux` first, from a privileged init container, and
`installKernelModules` installs them with `apt`. What these limits do and don't protect is in
[Emulator isolation](/operations/emulator-security/).

## Screens and Android versions

The launch dialog offers the provider's screens and Android versions
(`Screen` and `Android` selects, remembered per provider). Versions older
than the build's `minSdk` or `requiresSdk` tag are greyed out with the
reason in a tooltip, and the newest one it runs on is picked instead. Quick
launch does the same: it keeps the Android version used last when the build
runs on it, otherwise takes the newest one that fits, and shows the version
in its tooltip; when no version fits, the button is disabled and says why. A screen is fixed
for the session: width, height and density in pixels, as a popular phone
reports them, plus an emulated display cutout. Android ships overlays for
cutouts — `corner` (a hole in the top-left corner), `double` (notches top
and bottom), `hole` (a centered punch hole), `tall` (a tall notch) and
`waterfall` (curved edges) — which the agent enables after boot with
`cmd overlay`, so apps see `WindowInsets` with a real cutout. Android doesn't
draw the black shape in the stream, so the session page paints it over the
screen (with a speaker and camera) together with the display's rounded
corners; the cutout fades to 30% under the pointer and passes clicks through
to the device.

In the launch dialog four screens show as cards, next to a live preview of
the chosen one with its size in px and dp and its cutout, and **All devices**
opens a picker of all of them with search, brand chips and filters for the
cutout (notch, punch hole, none) and narrow screens (360 dp or less); a star
marks a favorite (kept in your browser), and favorites come first in both
places. Besides the generic
screens below, the provider ships a catalog of about fifty
real phones and tablets (Pixel, Galaxy A and S, Redmi, Poco, Moto, OnePlus,
Realme, Fairphone and others), searchable in the launch dialog. Each has its
size, density, corner radius and a cutout shape: a punch hole, a capsule, a
waterdrop or a wide notch, placed in dp from the top edge. The numbers
are approximations from public specifications and measurements, good enough
to see how an app's header sits next to a cutout, not to the pixel. A screen
in `redroid.screens` takes the same fields: `brand`, `radius` (dp) and
`shape` (`kind` `circle`, `pill`, `drop` or `notch`, `align`, `offset`, `top`,
`width`, `height`); the Android overlay is derived from the shape unless
`cutout` names one. The built-in
presets, used when `redroid.screens` is empty:

| id            | Screen                                  | Density | Cutout | Like                              |
| ------------- | --------------------------------------- | ------- | ------ | --------------------------------- |
| `classic`     | 1080×1920 (360×640 CSS px, the default) | 480     | none   | Galaxy S5, Nexus 5X, Moto G4      |
| `hd`          | 720×1600 (6.7″ HD+)                     | 280     | `tall` | Galaxy A05, Redmi 13C             |
| `fhd-samsung` | 1080×2340 (6.5″ FHD+)                   | 420     | `tall` | Galaxy A15, A25, A35              |
| `fhd`         | 1080×2400 (6.1–6.7″ FHD+)               | 420     | `hole` | Pixel 6a–8a, Moto G54, Realme C67 |
| `fhd-tall`    | 1080×2460 (6.8″ FHD+)                   | 420     | `hole` | Infinix Hot 40                    |
| `1.5k`        | 1220×2712 (6.7″ 1.5K)                   | 480     | `hole` | Redmi Note 13 Pro, Poco X6        |
| `compact`     | 720×1440 (360×720 CSS px)               | 320     | none   | Redmi 6A, Galaxy J4+              |
| `flat`        | 1080×2400 (6.5″)                        | 420     | none   | Under-display camera, sliders     |
| `tablet`      | 1200×1920 (11″)                         | 240     | none   | Galaxy Tab A9+                    |

Streaming a bigger screen costs more CPU in the session (about one core for
a changing 1080p screen; the portal streams 936p at 30 fps by default) and bandwidth in the browser; the default screen is
Classic 16:9, the 360×640 CSS px viewport most mobile layouts are drawn for. Density can still be changed in a session's display card.

### Refresh rate

Devices draw at the first of `redroid.refreshRates`, 30 Hz by default. The
launch dialog's **Smooth 60 Hz** (`refreshRate: 60` in the API and MCP)
starts a device at 60 Hz for testing smooth animation, scrolling and games.
A busy page at 60 Hz costs about half a core more than at 30 Hz: Chromium
and SurfaceFlinger draw twice as many frames (measured on an i5 with UHD 630,
decision #227). The stream never runs faster than the device draws, so a
30 Hz device offers stream rates up to 30 fps. List only `[60]` to keep every
device at 60 Hz.

The rate is set when a device boots and doesn't change while it runs:
Holtdroid has no way to change it without a restart (decision #234). To make an
unwatched device cheap, turn its screen off instead (the device's
`screen-off` action): apps stop drawing, and the `unlock` action wakes it in
about 30 ms. Screenshots and recordings of a device with its screen off are black. A device
that should always draw slowly can be started at as little as 1 Hz by
listing that rate in `redroid.refreshRates`.

`redroid.refreshRates` replaces `redroid.fps`, which is no longer read:
set `refreshRates: [60, 30]` to keep devices at 60 Hz by default.

Android versions are the keys of `redroid.images` (the chart: `versions`,
each pulled from `<repository>:<version>`). holtdroid-redroid publishes one
tag per Android major version it supports (11 to 16). Android 16 expects
an Android kernel, so its image carries shims for a mainline one (a BPF
loader that accepts only LTS kernels it knows, ashmem through memfd); the
nodes need nothing extra for it. The Android 13 and 14 images have no
Bluetooth: redroid's simulated Bluetooth controller crashes there as soon
as Android enables it, so the images drop the feature and apps see a device
without Bluetooth. Android 11, 12, 15 and 16 keep a simulated one.

Every image runs 32-bit x86 apps next to 64-bit ones (`zygote64_32`).
Google Chrome's x86 builds run their browser in 32 bits and keep only
WebView in the 64-bit library, so on a 64-bit-only Android they abort at
startup with "WebView cannot be started with a browser process type". ARM
translation is 64-bit only: the Android 12 to 16 images list `arm64-v8a`
but not `armeabi-v7a`, so an app whose native libraries are only 32-bit ARM
doesn't install there (Android 11 lists it and the app crashes instead).
Android warns that an app with only 32-bit libraries "isn't compatible with
the latest version of Android" when it starts; the agent turns that
warning off (`debug.wm.disable_deprecated_abi_dialog`) on every device, so
APKMirror's `x86` Chrome builds open without it.

With a WebView catalog (`webview.storage`), the launch dialog also offers a
WebView build for the chosen Android version, which the agent installs over
the built-in one. This needs holtdroid-redroid images that re-sign the
built-in WebView with Chromium's debug key, which every published tag does.
See [WebView versions](/concepts/webview-versions/).

## Users' ADB inside Android

Android in redroid is a userdebug build whose adbd runs as root on the
node's kernel. `redroid.shell` says what users' ADB — the browser tabs and
the `holtdroid` client — may run there:

- `allowlist` (default): only the read-only commands and package operations
  behind the Logcat tab and the app and device cards (`getprop`, `logcat`, `pm`,
  `am`, `cmd package`, `settings get`, a few `dumpsys`), plus file transfer
  and port forwards. The Files tab browses, downloads and uploads, without
  its Delete and New folder buttons. The Terminal tab is not shown.
- `full`: any command; the Terminal tab and the Files tab's Delete and New
  folder appear. Only for clusters whose
  session nodes run nothing else and whose users are trusted with them.
- `off`: no shell commands at all; file transfer and forwards still work.

The agent's own adb is not affected. Requests that would cut the agent off
(`reboot`, `unroot`, `remount`, `tcpip`, `usb`, `sideload`, verity) are
always refused.

### Device controls

Without an emulator console, the GPS goes through Android's test location
providers (on Android 11, whose `cmd location` has no providers command,
through a small `app_process` helper) and the battery through `dumpsys
battery`. The brightness slider shows the same percentage as the device's
own shade, which is on Android's gamma curve rather than linear.

Android in a session has a real Wi-Fi when its node loads
`mac80211_hwsim` with `radios=0` (`options mac80211_hwsim radios=0` in
the node's modprobe configuration, and the module in its boot modules).
The holtdroid-redroid image then creates two simulated radios in the
session's own network namespace: Android joins the open network
`HoltdroidWifi` while it boots, and the agent waits for that join instead
of joining later. The network's access point and DHCP run in a private namespace
of the session, and the status bar, quick settings and the Wi-Fi tile
behave as on a phone. Sessions can't see or join each other's radios, and
the radios disappear with the session. The Wi-Fi toggle in the portal and
the tile in Android's shade are the same switch.

redroid has no modem. Mobile data is a second uplink that Android takes
for Ethernet and the app under test sees as mobile data (the Frida script
relabels it); it carries traffic only while Wi-Fi is off, as a phone
prefers Wi-Fi, so with Wi-Fi off and mobile data on the status bar shows
Ethernet.

Without the module the Wi-Fi and mobile data toggles are the session's
own: a session starts with both on, the app under test sees Android's
Ethernet as the radio that is on, and with both off or in airplane mode it
sees no network and only root keeps a route. Android's own status bar and
quick settings show Ethernet then.

The module is a kernel test driver: anything on the node with
`CAP_NET_ADMIN` can create radios in its own network namespace. Load it on
the nodes that run sessions.

Android in redroid runs on the node's kernel and its clock is the node's: a
session can change its time zone but not its time, and the date and time
card says so.

Android 12 doesn't get the `corner`, `hole` and `tall` cutouts emulated:
they crash its SystemUI. The portal still draws them on the phone frame.

redroid builds Android with the lock screen off. Locking the screen from
the power key turns it on: an overlay on Android 12 and later (swipe up to
unlock), a temporary PIN `0000` on Android 11, which **Wake and unlock**
enters and removes. Since the overlay is turned on at boot, Android 12 and
later boot onto the lock screen; the agent wakes and unlocks the device
before it starts the app, so a session opens unlocked.

## Inventory and maintenance

Admins see every slot on the **Inventory** page, one card per node: a bar of
every slot coloured by what runs on it sits on top, then each node with its
cores, memory and OS image, the conditions it reports (`NotReady`,
`DiskPressure`, …) and its slots as tiles showing the app and owner of the
session on each. With `nodeInfo` set, a small `holtdroid node-info` Pod on
each node adds the CPU model, load, free memory, swap (and whether it is zram),
uptime and every
temperature sensor the node exposes (thermal zones and hwmon: CPU package
and cores, NVMe drives, chipsets); the card shows CPU load, memory and the
hottest sensor as meters, and the node's details add a swap meter when the
node has swap. It reads `/proc` and `/sys`, which are host-wide
inside an ordinary container, so it runs unprivileged as non-root. Open a
slot for its node's kernel, kubelet and container runtime, every sensor and
the session on it (owner, age, idle time, when it stops on its own, VPN
location, WebView). The longest-running sessions are listed under the
nodes, and the page's **Sessions** tab lists everyone's devices with a
**Stop** button.

**Hold for maintenance** keeps new sessions off a slot (or, from the
provider's header, off every slot) until an admin releases it; a session
running there keeps going. Holds live in the `maintenance` ConfigMap, so a
restart keeps them. Cordoning the node in Kubernetes still works too: it
shows as offline.

## Helm chart

`providers.emulator.enabled: true` deploys the provider (one replica) with its
ServiceAccount, a Role for Pods and Secrets in the release namespace and a
ClusterRole to list Nodes. The chart fills `namespace`, `image` and
`imagePullSecrets` itself:

```yaml
providers:
  emulator:
    enabled: true
    mode: nodes # or elastic
    arch: "" # amd64 | arm64; empty: detected
    elastic: { names: [], startTimeout: 10m, spare: 0 } # spare: room kept free by placeholder Pods
    slots: 0
    slotsPerNode: 1
    nodeSelector: { holtdroid/sessions: "true" } # a map here; the chart turns it into a selector
    tolerations: []
    provider: { nodeSelector: {}, tolerations: [] } # where the provider's own Pod runs
    session: # the agent
      image: { repository: ghcr.io/holtdroid/holtdroid-session, tag: "" } # tag defaults to image.tag
      resources: { requests: { cpu: 100m, memory: 256Mi }, limits: { memory: 1Gi } }
    redroid:
      image: { repository: ghcr.io/holtdroid/holtdroid-redroid }
      versions: ["15"] # tags of the repository, offered at launch
      screens: [] # the built-in presets
      refreshRates: [30, 60]
      gpu: /dev/dri/renderD128
      dataSize: 8Gi
      shell: allowlist
      privileged: false # true: no session-devices DaemonSet, a privileged Android container
      resources: { requests: { cpu: 500m, memory: 1536Mi }, limits: { memory: 3Gi } }
    nodes: {} # per-node overrides, as above
    vpn: {} # the vpn section below
    networkPolicy:
      enabled: true # only the api and the provider reach session agents
      egress:
        enabled: true # Android reaches only cluster DNS, the api and the internet
        privateRanges: [10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 100.64.0.0/10, 169.254.0.0/16]
        extraEgress: [] # e.g. the VPN gateway's Pods: [{ to: [{ namespaceSelector: {...}, podSelector: {...} }], ports: [{ protocol: TCP, port: 1080 }] }]
    prepull:
      enabled: true # DaemonSet that pulls the session and redroid images onto session nodes
      refresh: { enabled: true, interval: 5m }
    nodeInfo:
      enabled: true # DaemonSet of holtdroid node-info for the Inventory page
    sessionDevices: # DaemonSet of holtdroid session-devices, unless redroid.privileged
      socket: /var/run/nri/nri.sock # the runtime's NRI socket on the nodes
      kernelModules: [] # loaded on each node first, e.g. [binder_linux]
      installKernelModules: false # apt-install linux-modules-extra when they are missing
```

The chart names the maintenance ConfigMap
`<release>-provider-emulator-maintenance` and lets the provider's Role create
it and update only that one. The node-info DaemonSet runs on the same nodes
as sessions (`nodeSelector`, `tolerations`) and, with `networkPolicy` on, only
the provider may reach it. So does the session-devices DaemonSet, which has
no ports.

The redroid image is about 1.5 GB. The pre-pull DaemonSet runs on the same
nodes as sessions and keeps both images on disk (the redroid ones as image
volumes), so the first launch after an upgrade doesn't wait for the
download. With a fixed tag or `IfNotPresent` it pulls each image once
(`IfNotPresent`; `Never` with `pullPolicy: Never`).

With a moving tag (`tag: main`) and `pullPolicy: Always`, an upgrade of the
image doesn't change the chart, so the DaemonSet wouldn't notice it. With
`prepull.refresh` on (the default), the chart leaves the DaemonSet's images
to the provider: every `interval` it asks the registry for the tags'
digests and puts the session and redroid images into the DaemonSet as image
volumes pinned to them (`repo:tag@digest`, `IfNotPresent`), under its own
server-side apply field manager, so Argo CD and Helm leave them alone. A
moved tag rolls the DaemonSet and the nodes pull the new layers in the
background. The provider watches that rollout every few seconds; once every
node runs the new pod, session Pods start from the same `repo:tag@digest`
with `IfNotPresent` and don't contact the registry at all. The provider only
notices a moved tag at its next refresh, so for up to `interval` after a push
sessions keep starting the previously published build. That matters for the
redroid images, which holtdroid-redroid publishes on its own schedule; a
holtdroid deploy restarts the provider, which resolves the session image
again right away. From that refresh until the rollout finishes (and after a
provider restart, until the digests in the DaemonSet match the registry's),
an image whose tag moved starts from the tag with `Always`, as without the
refresh, never from the older digest. Images pinned by digest are pre-pulled
as they are and used with `IfNotPresent`. If the provider's volumes go
missing from the DaemonSet (a hand edit, another field manager), it puts them
back at the next refresh and uses the tag for those images until that
rollout is done. When you turn `prepull.refresh` off, or set a policy other
than `Always`, the provider removes its volumes, mounts and annotation from
the DaemonSet on start, and the chart's own volumes take over.

The registry is queried anonymously, which works for public images. An image
whose registry wants credentials is pre-pulled by its tag with `Always` and
sessions use the tag; a registry that doesn't answer leaves the DaemonSet as
it is until the next `interval`.

## VPN

With at least one location, every session Pod gets a `vpn` sidecar (see
[Per-session VPN](/concepts/vpn/)). Each location is a sing-box
outbound; the usual one points at a
[shared VPN gateway](/operations/vpn-gateway/):

```yaml
vpn:
  image: ghcr.io/sagernet/sing-box:v1.14.2
  bypassCIDRs: [10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, fc00::/7]
  dns: 1.1.1.1
  resolver: 10.43.0.10 # cluster DNS; needed for *.cluster.local names
  direct: true
  mitm: true
  mitmCertTTL: 1440h # leaf certificate validity (60 days)
  mitmLimits: # the agent's ring of finished flows; 0 keeps the default
    flows: 2000
    bodies: 33554432 # 32 MiB of bodies, the oldest flows evicted first
    responseBody: 262144 # 256 KiB kept of each response body
    requestBody: 65536 # 64 KiB kept of each request body
  default: direct
  locations:
    - id: de
      label: Germany
      outbound:
        type: socks
        server: vpn-gateway.vpn.svc.cluster.local
        server_port: 1080
        username: de
        password: env:VPN_GATEWAY_PASSWORD # any string field may be a secret reference
        udp_over_tcp: true
    - id: nl
      label: Netherlands
      defaultFor: [com.example.app] # this app starts here instead of vpn.default
      outbound: openbao:secret/holtdroid#vpn_nl # the outbound as JSON
```

| Key               | Meaning                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `vpn.image`       | sing-box image for the sidecar (1.12 or newer)                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `vpn.bypassCIDRs` | Ranges that never go through the tunnel. Must include your Pod and Service CIDRs, and the gateway's address                                                                                                                                                                                                                                                                                                                                                                           |
| `vpn.dns`         | Resolver (IP) for the device's DNS, queried through the selected location                                                                                                                                                                                                                                                                                                                                                                                                             |
| `vpn.resolver`    | Resolver (IP) for host names inside outbounds. Empty uses the Pod's `/etc/resolv.conf`, but sing-box sends `*.local` names to mDNS, so set your cluster DNS here when outbounds use `*.cluster.local`                                                                                                                                                                                                                                                                                 |
| `vpn.direct`      | Offer a `direct` location (no VPN). Default `true`; set `false` so every session always goes out through a VPN location. Apps then have no network at all while the tunnel is down, instead of falling back to the Pod's own address                                                                                                                                                                                                                                                  |
| `vpn.mitm`        | Send the device's TCP 80 and 443 through the agent's traffic proxy and block QUIC, for the [MITM](/session-tools/mitm/) tab. Default `true`; HTTPS is decrypted only in sessions where the user turns it on. `false` sends traffic straight to the location and brings back the WebViews-only WebSockets and Cache tabs                                                                                                                                                               |
| `vpn.mitmCertTTL` | Validity of the leaf certificates the session CA mints when HTTPS decryption is on (Go duration, default `1440h` / 60 days — well below Chromium's limit for system-store CAs)                                                                                                                                                                                                                                                                                                        |
| `vpn.mitmLimits`  | Bounds of the agent's ring of finished flows, which the MITM tab, the HAR, MCP and `GET /v1/mitm/flows` read: `flows` (default 2000) and `bodies` (bytes of all kept bodies, default 32 MiB), oldest evicted first; `responseBody` and `requestBody` (bytes kept of each body, default 256 KiB and 64 KiB). Bodies of images, media, fonts and other binary content are never kept. The agent reads them as `HOLTDROID_MITM__FLOWS`, `__BODIES`, `__RESPONSEBODY` and `__REQUESTBODY` |
| `vpn.default`     | Location a session starts in when the user picks none. Default: `direct`, or the first location                                                                                                                                                                                                                                                                                                                                                                                       |
| `vpn.locations`   | `id` (lowercase letters, digits, `-`; quote ids YAML reads as booleans, such as `"no"` for Norway), `label`, `outbound`, and optionally `defaultFor`                                                                                                                                                                                                                                                                                                                                  |
| `…[].defaultFor`  | Package names — or `package:label` to target one flavor when several share a package — whose sessions start in this location instead of `vpn.default`, e.g. `[com.example.app]` or `["com.example.app:Example"]`. A `package:label` match wins over bare `package`. Each entry may be listed under one location only                                                                                                                                                                  |
| `…[].outbound`    | A sing-box outbound or endpoint object without `tag`, or a [secret reference](/configuration/secrets/) whose value is that object as JSON. Inside an object, any string value that is a secret reference (`env:`, `file:`, `openbao:`) is replaced by the secret, at any depth: use that for passwords and keys                                                                                                                                                                       |

Any outbound works, for example a WireGuard endpoint straight in the sidecar
(set `mtu: 1280` on overlay networks such as flannel VXLAN). But a WireGuard
key used by several session Pods at once breaks, so prefer the gateway.

## Network conditions

With VPN locations configured, a session's network picker offers emulated
network conditions; the **Network** row of the session's Device panel shows
which are on, switches the common ones and opens the picker. The access link is one of the named networks (5G, typical and weak 4G, 3G,
2G, GPRS, busy public Wi-Fi, a crowded venue, satellite links, a slow
upload, a lossy link, a far away server) and scenarios that change them over
time (subway, driving, elevator, a fading signal, a flapping link, Starlink's
satellite switches). Each shows its latency, bandwidth and loss next to a
short description. The numbers are rough medians of public mobile network
reports, not measurements of a specific operator.

### Regions

On top of the access link, a **region** stands in for the app's users in a
country (Germany, the United States, Ukraine, Kazakhstan, Bangladesh, India,
Pakistan, Indonesia, the Philippines, Nigeria, Kenya, Egypt, Brazil) and
splits traffic into two paths:

- **CDN edge and DNS**: the published address ranges of Cloudflare, Fastly
  and Google, and DNS, get the round trip from the region's operators to the
  CDN edge that serves them (in Bangladesh: Dhaka or Singapore, by operator).
- **Servers**: everything else, and the hosts listed as **backends behind a
  CDN** (such as an API on Cloudflare, whose requests go through to the
  servers), gets the round trip from the region to the chosen server
  location (Frankfurt, N. Virginia, N. California, São Paulo, Mumbai,
  Singapore, Tokyo).

With the access link left at no limits, the region's typical mobile link is
used. The numbers are rounded estimates from public speed reports and
latency maps, plausible rather than measured per operator.

Emulation can only add delay, and the session's own route through its VPN
location already takes some. Only the rest of each path is added; the picker
shows the region's round trip, the session's route and what is added. When
the route is already slower than the region (a VPN location far from the
servers), it says so: a closer location, or none, gets nearer.
Backends are host names, `*.example.com` for every name below it, or IPv4
addresses. The agent answers the device's DNS, so it takes the addresses
the device gets when it looks a backend up, and shapes them about a second
later; exact names are also resolved up front. The tab lists the addresses
found so far. The list is saved per user and app, in the database when it
is [persistent](/configuration/database/) (`sqlite`) and in the
browser otherwise, and filled in when a region is picked in the app's next
session. A CDN often puts many of its
customers' hosts on the same addresses, and those take the servers' path
too once one of them is a backend.

### The session's route

Every emulated network comes on top of the session's own route through its
VPN location, so the agent measures that route all the time, through the
VPN sidecar (the shaping doesn't touch it): the round trip to Cloudflare's
nearest edge (`https://1.1.1.1/cdn-cgi/trace`) and to each server location
(AWS's regional DynamoDB endpoints), the quickest of three requests on a
kept-alive connection, from the moment the agent starts (while Android
still boots) and every minute; then the bandwidth, a 10 MB download from
`speed.cloudflare.com` cut off after 10 seconds, after each location change
and whenever the last test is over six hours old. Every 5 minutes the api
keeps the route of each ready session per VPN location, and a new session
starts from the last one measured through its location: the picker shows it
right away (with its age), a region subtracts it from the first second, and
a bandwidth test younger than six hours isn't repeated. The network picker
shows the route next to its tabs, and marks what it spoils:

- a network whose own round trip is shorter than the route's (5G or good
  4G behind a far VPN location): the route already takes longer than the
  network would, so the delay ends up larger than named. Each network also
  shows the expected round trip to a CDN edge.
- a network or a region's typical link faster than the route's bandwidth:
  it is capped at about the route's rate.
- a region or a server location the route is slower to than the region's
  users are (`VPN slower: CDN, servers, bandwidth`).

They can still be picked: loss, jitter and the slower links are unaffected.

### How it works

The agent applies them with `tc` on the VPN tunnel: the tunnel's egress
(what apps send) gets the upload half, its ingress is redirected to an
`ifb` device for the download half. An `htb` class per direction holds the
link's bandwidth, and `netem` classes under it add half of each path's
round trip, jitter and loss; `u32` filters pick the path by address.
sing-box's own NAT traffic inside the tunnel's network is left alone, so
TCP is shaped once per direction.
Losses are random or in bursts (a Gilbert model). An outage drops every
packet while Android still sees a connected network, so requests hang until
they time out, the way a dead cell behaves; turn on airplane mode or switch
Wi-Fi and mobile data off for a disconnected network instead.

Only apps' traffic is shaped: the screen, DevTools, ADB, the agent and
destinations in `vpn.bypassCIDRs` are not. Without VPN locations there is no
tunnel and no network conditions.
