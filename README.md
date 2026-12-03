<p align="center">
  <a href="https://holtdroid.dev/"><img src="docs/src/assets/readme/hero-banner.svg" alt="Holtdroid — Give your testers a cozy holt."></a>
</p>

<p align="center">
  <a href="https://holtdroid.dev/"><b>holtdroid.dev</b></a> ·
  <a href="https://holtdroid.dev/start/docker/">Docker Compose</a> ·
  <a href="https://holtdroid.dev/start/installation/">Kubernetes</a> ·
  <a href="https://holtdroid.dev/guides/first-steps/launch-app/">Interactive Guides</a> ·
  <a href="https://github.com/holtdroid">All repositories</a>
</p>

<p align="center">
  <a href="https://github.com/holtdroid/holtdroid/releases/latest"><img src="https://img.shields.io/github/v/release/holtdroid/holtdroid?color=3ddc84" alt="Latest release"></a>
  <a href="https://github.com/holtdroid/holtdroid/actions/workflows/ci.yml"><img src="https://github.com/holtdroid/holtdroid/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/holtdroid/holtdroid?color=3ddc84" alt="License: Apache-2.0"></a>
  <a href="https://holtdroid.dev/"><img src="https://img.shields.io/badge/docs-EN%20%C2%B7%20RU%20%C2%B7%20UK-3ddc84" alt="Docs in English, Russian and Ukrainian"></a>
</p>

**Holtdroid** is a self-hosted Android debugging and testing workstation in a browser tab — built for full native and hybrid app debugging with a sharp focus on **browsers and WebViews**.

Boot Android 11–16 on demand (on Docker Compose, Kubernetes, or real USB phones), install any APK untouched from Slack, S3, GitHub releases or a browser upload, and debug everything side by side: live screen, Chrome DevTools attached to every WebView, Native UI Inspector, decrypted HTTPS MITM proxy with live traffic rules, Frida scripts, per-session VPN, recordings, W3C WebDriver/Appium and an MCP server for AI coding agents.

**Who it's for:**

- **Web and frontend developers** whose users open the product inside an app's WebView or an old Chrome: reproduce the bug on exactly that Android and WebView version and inspect it with DevTools, without patching the APK.
- **QA and mobile teams** who want a shared device pool on their own hardware instead of a cloud device farm: bounded slots, idle reaper, sign-in, recordings and Appium.
- **AI coding agents**: the MCP server lets Claude, Cursor or Codex launch a device, tap through the UI, read the WebView DOM and watch decrypted traffic.

<p align="center">
  <img src="docs/src/assets/readme/session-workspace.svg" alt="Holtdroid browser session workspace: live Android screen with UI Inspector overlay, device controls, decrypted HTTPS MITM proxy and WebView DevTools">
</p>

## What you can do inside

<p align="center">
  <img src="docs/src/assets/readme/debug-toolkit.svg" alt="Holtdroid debugging toolkit: WebView DevTools and Chromium 83-159, HTTPS MITM and DNS rules, Native UI Inspector and Frida, Recordings, Appium and MCP">
</p>

| Area | Capabilities |
| --- | --- |
| **Browsers & WebView** | Chrome DevTools attached at runtime (**APK never patched**), any [Chromium & WebView milestone](https://holtdroid.dev/chromium-builds/), [Holtdroid WebView](https://github.com/holtdroid/holtdroid-webview) test browser, Cache & WebSocket inspection. |
| **Full App Debugging** | **Native UI Inspector** (view tree, bounds overlay, live selector verifier, action emulation), **Frida script library** with typed parameters, Logcat, Files browser, Shell Terminal, Pixel Perfect overlay, Deep links, App data snapshots. |
| **Network, MITM & VPN** | **Decrypted HTTPS MITM proxy** with live **block / mock / redirect / rewrite** rules, per-session **VPN** country switcher (sing-box), **DNS log & rewrites**, **Routes** inspection, realistic network throttling (3G, lossy, subway). |
| **Device & Environment** | scrcpy screen (H.264/H.265/AV1 over WebCodecs, multi-touch, audio), two-way clipboard sync, GPS & animated map routes, camera/microphone injection, clock/timezone shift, battery, dark theme, display density, **local ADB & port tunnels** (`holtdroid-connect`). |
| **Replay & Automation** | **Session recordings** syncing video, decrypted HTTPS traffic, console and logcat; **W3C WebDriver / Appium** (`/wd/hub`) for Chrome, WebViews and native apps; progressive-discovery **MCP server** (`/api/v1/mcp`) for AI agents. |
| **Team & Fleet** | Android **11–16** on **x86_64 & arm64** (Docker Compose or Kubernetes + real USB phones), bounded slots & idle reaper, sources from folders/S3/Slack/GitHub (`holtdroid-sync`), flexible auth (anonymous, password, OIDC, forward-auth, or built-in users with passkeys). |

## Quick start

### Docker Compose on Linux

Android runs in containers on the host's kernel, so the kernel needs binder. Check it first:

```sh
grep -w binder /proc/devices || sudo modprobe binder_linux   # Ubuntu: apt install linux-modules-extra-$(uname -r)
```

```sh
curl -LO https://raw.githubusercontent.com/holtdroid/holtdroid/main/deploy/docker/compose.yaml
docker compose up -d
# open http://localhost:8080
```

### Docker Compose on Apple Silicon macOS

Docker Desktop and OrbStack ship kernels without binder, so Holtdroid runs Docker inside a small Lima VM that has it:

```sh
brew install lima
curl -LO https://raw.githubusercontent.com/holtdroid/holtdroid/main/deploy/docker/lima-holtdroid.yaml
curl -LO https://raw.githubusercontent.com/holtdroid/holtdroid/main/deploy/docker/compose.yaml
limactl start --yes --name=holtdroid lima-holtdroid.yaml
export DOCKER_HOST="unix://$HOME/.lima/holtdroid/sock/docker.sock"
docker compose up -d
# open http://localhost:8080
```

Both run with local storage, no sign-in, and the Chromium & Holtdroid WebView catalogs synced out of the box. See the [Docker Compose guide](https://holtdroid.dev/start/docker/) or the [Kubernetes / Helm installation guide](https://holtdroid.dev/start/installation/).

### Local UI development (no containers needed)

```sh
mise install && bun install
make build && ./bin/holtdroid dev --apks ~/Downloads
# open http://localhost:8080
```

`holtdroid dev` starts the portal with simulated devices that stream a recorded screen and serve a placeholder DevTools page.

## Why it exists

I'm a frontend engineer, and I build Holtdroid for my own use first. Most users of the products I've worked on open them inside an app's embedded WebView or in Chrome, and a fair share of them do it on old potato phones 🥔 with cursed combinations of Android and WebView versions. Their bugs only reproduce on exactly those combinations.

I'm also very lazy, and debugging over ADB through Chrome DevTools is flaky and awkward enough to drain whatever motivation was left. So instead of fighting it I wrote a tool that starts the WebView I need and then digs into what the page — and the app around it — actually does: the network requests on the critical loading path, decrypted HTTPS traffic, how well Cloudflare caches the assets, native view hierarchies, Frida hooks, and more.

Maybe I'm the only weirdo out there who rewrites SVG filters by hand and loses sleep over cache hit rates so that people on a bad connection get a page that loads fast and doesn't cook their phone. Just in case I'm not, I made it public ^.^ If something should be fixed or added, I'd be glad to hear it: open an [issue](https://github.com/holtdroid/holtdroid/issues).

## Architecture at a glance

One Go binary (`holtdroid`) runs as small stateless services (`api`, `provider-emulator`, `provider-docker`, `provider-physical`, `agent`, `ssh-gateway`), with a React + shadcn/ui frontend embedded in `api`. Deploy on **Kubernetes** via the Helm chart (`deploy/helm/holtdroid`) or on a single host with **Docker Compose** (`deploy/docker/compose.yaml`).

- Full docs & interactive guides (EN / RU / UK): **[holtdroid.dev](https://holtdroid.dev/)**
- Architecture & HTTP contracts: [`design/architecture.md`](design/architecture.md), [`design/contracts.md`](design/contracts.md)
- Companion repos: [holtdroid-redroid](https://github.com/holtdroid/holtdroid-redroid), [chromium-builds](https://github.com/holtdroid/chromium-builds), [holtdroid-webview](https://github.com/holtdroid/holtdroid-webview), [holtdroid-sync](https://github.com/holtdroid/holtdroid-sync), [holtdroid-tunnel](https://github.com/holtdroid/holtdroid-tunnel)

## Requirements

- **Host:** Linux (`x86_64` or `arm64`) with Android binderfs (`CONFIG_ANDROID_BINDERFS`: Android's IPC lives in the kernel, and containers share the host's) and optionally a Mesa GPU (hosts without one fall back to software rendering), or Apple Silicon macOS via Lima (`deploy/docker/lima-holtdroid.yaml`). Runs on Docker Engine 25+ with Compose or Kubernetes 1.31+ (containerd 2.0+ with NRI).
- **Optional:** OIDC provider or forward-auth proxy, S3 bucket for sources/APK cache, sing-box VPN configs, real Android phones over USB.

## Contributing

Bug reports, ideas and pull requests are welcome. Start with [CONTRIBUTING.md](CONTRIBUTING.md); issues labelled [`good first issue`](https://github.com/holtdroid/holtdroid/labels/good%20first%20issue) are a gentle way in.

## Acknowledgements

Generated avatars use [DiceBear](https://www.dicebear.com) (MIT) with the “Voxel Art” style by DiceBear, licensed under [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/).

## License

[Apache-2.0](LICENSE)

---

> [!NOTE]
> I ([@kriakiku](https://github.com/kriakiku)) originally built Holtdroid for myself, delegating most of the coding to AI agents while making the architecture and security decisions myself. Teammates eventually started using it as well, and it grew into a production tool.
>
> Even though session containers are tightly locked down (unprivileged containers, NRI device scoping, seccomp, egress policies), running Android containers on a shared Linux kernel alongside Frida, ADB, and MITM tooling still carries a meaningful attack surface. Run Holtdroid on dedicated, isolated infrastructure rather than alongside sensitive workloads.
