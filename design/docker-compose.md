# Help wanted: Docker Compose on Linux and macOS

Today real devices need Kubernetes. We'd love Holtdroid to also start with
one `docker compose up` on a Linux box or a Mac, and we'd welcome help
building it. This page is the brief: what to build, what we already know,
and where the hard parts are. Open an issue before you start so we can
agree on the approach, and pick any step on its own: each one is useful by
itself.

## What it is

A new provider, `provider-docker`, implementing the existing Provider
contract (`contract`, [contracts.md](contracts.md)) against the
Docker Engine API on one host. Everything above the contract stays as it
is: the api, the agent, the session image, the UI. The plan is already
sketched in [architecture.md](architecture.md) ("Future: Docker-only
deployment") and listed under "Later" in [roadmap.md](roadmap.md).

| Concern | `provider-emulator` (Kubernetes) | `provider-docker` |
|---------|----------------------------------|-------------------|
| Session state | Pod labels and annotations | Container labels (`holtdroid.session=…`) |
| Slots | `slotsPerNode` on matching nodes, or `slots` bound to no node (`mode: elastic`) | Fixed `slots` per host |
| Devices, capabilities, seccomp | `session-devices` NRI plugin | `device_cgroup_rules`, `cap_add`, `security_opt` set directly on the container |
| VPN | `vpn` container in the Pod | sing-box container; redroid and the agent join it with `network_mode: container:<vpn>` |
| Per-session secret | Secret with an ownerReference | Per-session volume, removed with the session |
| Agent reachability | Pod IP | Container IP on a bridge network the api is attached to |
| Cleanup | Owner references | Remove everything carrying the session label |

Docker is easier than Kubernetes in one important way: binder's device
major is dynamic and per-mount, which Kubernetes can't allow without
`privileged` (decisions #83 and #173). Docker takes a device cgroup rule
directly, so no NRI plugin is needed.

## Steps

### 1. Linux x86_64 — done (decision #207)

Implemented and covered by unit/contract tests:

- `session` shares the redroid spec (screens, boot args with `gpu: ""`
  software fallback, agent env, capabilities, seccomp profile, binder major)
  between `provider-emulator` and `provider-docker`.
- `provider/docker` implements the Provider contract against Docker
  Engine API v1.44 over plain `net/http` (Unix socket or TCP), tested against
  an `httptest` fake Engine + contract round-trip test.
- `holtdroid provider-docker`, `deploy/docker/compose.yaml` (local volumes,
  `auth.mode: none`, Holtdroid WebView through `holtdroid-github-sync` and
  the Stable Chromium builds of the last six months, one per milestone,
  through `holtdroid-chromium-builds-sync` with `CHROMIUM_ARCHES` and
  `CHROMIUM_MAX_AGE` in `.env`, filling a source and the WebView catalog) and
  public docs (`start/get-started.mdx`, `start/docker.mdx`,
  `configuration/docker.md`).

### 2. Check macOS before building for it — done (decision #208)

Verified on Apple Silicon macOS (M-series):

- **OrbStack (`7.2.12-orbstack` aarch64):** kernel does NOT have `CONFIG_ANDROID_BINDERFS` enabled (`mount -t binder` returns `No such device`, no `/lib/modules`). Cannot run redroid sessions.
- **Docker Desktop:** similarly ships a custom LinuxKit kernel without `CONFIG_ANDROID_BINDERFS`.
- **Lima (`template:docker-rootful` + Ubuntu arm64):** installs `linux-modules-extra-$(uname -r)`, loads `binder_linux` (`510 binder`) and `mac80211_hwsim radios=0`, mounts `/dev/binderfs`, and runs unprivileged Android 12–16 sessions cleanly (`deploy/docker/lima-holtdroid.yaml`).

### 3. arm64 images (Apple Silicon, arm64 Linux) — done (decision #208)

Verified end to end on Apple Silicon inside Lima (Ubuntu 26.04 arm64, kernel 7.0.0-38-generic, Docker Engine 29.10.1, `redroid.privileged: false`):

- **`holtdroid-redroid` (`linux/amd64,linux/arm64` for Android 12–16):** uses upstream `redroid:<v>.0.0_64only-latest` on `arm64` because Apple Silicon, AWS Graviton 3/4, Ampere and Raspberry Pi 5 lack AArch32 EL0 hardware support (`boringssl_self_test32` fails with `Exec format error` on 32/64 images). Skips `libndk_translation` and Intel/AMD Mesa Vulkan on `arm64`; `/holtdroid-redroid-init` creates `/dev/loop0..511` when the runtime did not pre-create them (Docker without an NRI plugin on hosts with lazy loop nodes). Android 11 stays `linux/amd64` only because AOSP 11's audio/media HALs (`android.hardware.audio.service`) are 32-bit ARM only.
- **`holtdroid-session` (`linux/amd64,linux/arm64`):** native `linux-arm64` Frida devkit + `android-arm64` `frida-server` + Ubuntu `adb` package (Google's platform-tools zip is `x86_64`-only).
- **`provider-docker`:** advertises `["arm64-v8a"]` on `arm64`/`aarch64` hosts and falls back to `androidboot.redroid_gpu_mode=guest` automatically when `/dev/dri/renderD128` is missing on the Docker host.
- **Live verification:** Android 12, 13, 14, 15 (both Holtdroid WebView and Chromium 159 `arm64`) and 16 all booted unprivileged in 16–24s with PNG screenshots, Frida WebView DevTools targets, simulated `wlan0` Wi-Fi, scrcpy recording, host cgroup v2 metrics and clean container/volume removal.

## Windows

WSL2's kernel ships without binder, so Windows needs a custom WSL kernel.
Out of scope until macOS works.
