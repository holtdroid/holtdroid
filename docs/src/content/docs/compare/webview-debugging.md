---
title: Debug Android WebViews & Old Chrome Versions Without Patching APKs
description: How to inspect production Android WebViews with Chrome DevTools in a browser tab and reproduce bugs on any Chromium or WebView milestone from 83 onward.
sidebar:
  label: WebView & old Chrome debugging
  order: 5
---

Debugging web content inside an Android app's WebView — especially when a bug
only reproduces on an older Chrome or Android System WebView version — is one
of the hardest workflows in mobile and frontend engineering:

- Release APKs ship with `WebView.setWebContentsDebuggingEnabled(false)`.
- Google Play only installs the newest Chrome and System WebView.
- `chrome://inspect` over USB ADB regularly drops sockets or fails behind corporate networks.

**Holtdroid** solves all three out of the box, inside a single browser tab.

## 1. Chrome DevTools on untouched release APKs

When Holtdroid launches an app on a virtual device (or rooted USB phone), its
device agent attaches via [Frida](/concepts/frida-scripts/) at runtime and
enables remote WebView debugging automatically.

- **No APK decompiling, repackaging or re-signing** — you test the exact
  artifact coming out of CI or Slack.
- **Same-origin DevTools in the browser** — Elements, Console, Network,
  Application, Performance and Memory open right next to the live phone screen.
- **Multi-process target picker** — inspect every WebView, iframe or service
  worker across every app process.

## 2. Reproduce bugs on any Chromium or WebView milestone

Holtdroid maintains a public catalogue of plain upstream Android builds at
**[holtdroid.dev/chromium-builds/](/chromium-builds/)** covering every
Chromium milestone since Android 11 (milestone 83 onward, both `x86_64` and
`arm64`, with H.264/AAC/HEVC codecs).

- Pick the exact [WebView version](/concepts/webview-versions/) in the launch
  dialog before the device boots.
- Or open URLs directly in [Holtdroid WebView](/tools/webview/) (a minimal
  WebView test browser with presets and DevTools unlocked) or a specific
  Chromium APK synced from [holtdroid/chromium-builds](/sources/chromium/).

## 3. Combine WebView DevTools with full device diagnostics

Because WebView bugs rarely happen in isolation, Holtdroid pairs DevTools with:

- **[Network shaping & VPN locations](/session-tools/network/)** — reproduce
  slow 3G, packet loss, subway dropouts and regional CDN routing.
- **[Cache & Routes inspectors](/session-tools/cache/)** — check Cloudflare /
  CDN cache hit rates, TLS round trips and connection reuse.
- **[Decrypted HTTPS MITM proxy](/session-tools/mitm/)** — mock or block
  requests from both native SDKs and the WebView.
- **[Session recordings](/concepts/recordings/)** — capture screen video,
  console logs, decrypted network requests and Logcat in one shareable link.

## Try it now

- Start locally with [Docker Compose](/start/docker/) (ships with Chromium and Holtdroid WebView preconfigured).
- Download any standalone [Chromium or WebView APK](/chromium-builds/).

:::note[Disclaimer]
All product names and trademarks mentioned on this page belong to their respective owners and are used for identification and comparison only; Holtdroid is not affiliated with or endorsed by any of them. Tools evolve quickly and some details here may be outdated or mistaken — if you spot an inaccuracy, please open an [issue](https://github.com/holtdroid/holtdroid/issues) or submit a PR.
:::
