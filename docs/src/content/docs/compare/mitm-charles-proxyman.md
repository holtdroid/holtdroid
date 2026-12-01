---
title: Android HTTPS Debugging — Holtdroid MITM vs Charles Proxy, Proxyman & mitmproxy
description: Decrypt Android app and WebView HTTPS traffic without manual Wi-Fi proxy setup, CA certificate installation or APK repackaging.
sidebar:
  label: vs Charles, Proxyman & mitmproxy
  order: 4
---

Inspecting HTTPS traffic from an Android app usually means running **Charles
Proxy**, **Proxyman** or **mitmproxy** on your laptop, putting phone and laptop
on the same Wi-Fi, configuring manual proxy settings, installing a user CA
certificate (which Android 7+ ignores for release apps unless you repackage the
APK or root the phone), and bypassing certificate pinning.

**Holtdroid** integrates a per-session [HTTPS MITM proxy](/session-tools/mitm/)
directly inside the device session — toggle decryption on in one click.

## Side-by-side comparison

| Step / Capability                | Holtdroid MITM                                                                         | Charles / Proxyman / mitmproxy                           |
| -------------------------------- | -------------------------------------------------------------------------------------- | -------------------------------------------------------- |
| **Proxy & routing setup**        | Zero setup — transparent per-session interception behind VPN                           | Manual Wi-Fi proxy, same LAN, firewall rules             |
| **Android 7–16 system CA trust** | Automatic — per-session CA installed into system / APEX trust store                    | Manual root + Magisk/APEX script or APK repackaging      |
| **Works on release APKs**        | Yes — APK never modified; optional Frida SSL unpinning scripts                         | Requires debuggable `network_security_config` or rooting |
| **QUIC / HTTP/3 handling**       | Automatically downgraded so HTTPS flows through TCP/h2 proxy                           | Often leaks around manual HTTP proxies                   |
| **Live rules**                   | Block, mock JSON/status, redirect and rewrite headers/body in browser                  | Map Local / Breakpoints / Rewrite on desktop             |
| **WebSockets & Cache audit**     | Built-in WebSockets tab and HTTP Cache / CDN hit-rate inspector                        | Basic WebSocket view; no cache-hit audit                 |
| **DNS log & overrides**          | Built-in [DNS tab](/session-tools/dns/) with saved rewrite sets                        | Separate DNS / hosts tooling                             |
| **Shareable bug reports**        | [Session recordings](/concepts/recordings/) bundle decrypted HTTPS with video & logcat | Export `.chls` / `.har` separately from screen recording |

## Built for real-world debugging workflows

1. **Test against staging or local APIs** without rebuilding the APK: override
   hostnames in the [DNS tab](/session-tools/dns/) or publish a port from your
   laptop with `holtdroid` SSH tunnels.
2. **Simulate backend errors and edge cases:** add a live `MOCK` rule for
   `/api/checkout` returning HTTP `503` or modified feature flags, without
   touching staging servers.
3. **Debug CDN caching and WebViews together:** inspect decrypted native API
   calls in the MITM tab right next to [WebView DevTools](/concepts/devtools/)
   and the [Cache inspector](/session-tools/cache/).

Read the full [MITM proxy documentation](/session-tools/mitm/) to see every
supported rule type and filter.

:::note[Disclaimer]
All product names and trademarks mentioned on this page belong to their respective owners and are used for identification and comparison only; Holtdroid is not affiliated with or endorsed by any of them. Tools evolve quickly and some details here may be outdated or mistaken — if you spot an inaccuracy, please open an [issue](https://github.com/holtdroid/holtdroid/issues) or submit a PR.
:::
