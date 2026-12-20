---
title: Holtdroid vs DeviceFarmer STF, ws-scrcpy & docker-android
description: How Holtdroid compares to open-source Android tools like DeviceFarmer STF (OpenSTF), ws-scrcpy, docker-android and standalone redroid containers.
sidebar:
  label: vs STF, ws-scrcpy & docker-android
  order: 3
---

Several open-source projects solve parts of remote Android access:
**DeviceFarmer STF** (formerly OpenSTF) manages USB phone farms, **ws-scrcpy**
streams device screens to a browser, **docker-android** wraps the Android SDK
emulator in Docker, and **redroid** runs Android in Linux containers.

**Holtdroid** builds on redroid and scrcpy and turns them into a complete,
multi-user debugging portal — supporting both on-demand virtual devices and
physical USB phones.

## Side-by-side comparison

| Capability                       | Holtdroid                                         | DeviceFarmer STF     | ws-scrcpy                     | docker-android             |
| -------------------------------- | ------------------------------------------------- | -------------------- | ----------------------------- | -------------------------- |
| **On-demand virtual Android**    | Yes (redroid, Android 11–16, x86_64 & arm64)      | No (USB phones only) | No (connects to existing ADB) | Yes (KVM emulator + noVNC) |
| **Real USB phones**              | Yes (`provider-physical`)                         | Yes                  | Yes                           | No                         |
| **Kubernetes-native scheduling** | Yes (Helm chart, Pod-per-session, NRI)            | Manual host setup    | No                            | Manual container setup     |
| **Browser screen protocol**      | scrcpy (H.264/H.265/AV1 over WebCodecs) + audio   | minicap / JPEG       | scrcpy over WebSocket         | noVNC                      |
| **WebView Chrome DevTools**      | Built in, same-origin, **APK untouched**          | No                   | No                            | No                         |
| **HTTPS MITM proxy & rules**     | Built in (TLS decrypt, mock, block, rewrite)      | No                   | No                            | No                         |
| **Native UI Inspector & Frida**  | Built in                                          | No                   | No                            | No                         |
| **Per-session VPN & throttling** | Built in (sing-box + tc presets)                  | No                   | No                            | No                         |
| **APK sources & team auth**      | Slack, S3, GitHub, uploads; OIDC / GitLab sign-in | Basic upload + auth  | None                          | Manual `adb install`       |
| **Recordings, Appium & MCP**     | Synced replays, `/wd/hub`, `/api/v1/mcp`          | No                   | No                            | Appium optional            |

## Why Holtdroid uses redroid instead of KVM emulators

Classic QEMU/KVM images (`docker-android`) require nested virtualization
(`/dev/kvm`), consume several gigabytes of RAM per instance and start slowly.
Holtdroid runs **redroid** directly on the Linux host kernel with Android
binderfs:

- **High density:** several Android 11–16 sessions share one Linux host or
  Kubernetes node (~1 GB RAM idle per session).
- **Native ARM64 & x86_64:** runs natively on both x86_64 servers and ARM64
  hosts (including Apple Silicon macOS via Lima).
- **Clean teardown:** every session is an ephemeral container or Pod that
  reaps itself when idle.

## When to pick the standalone tools

- Pick **ws-scrcpy** if you just want a lightweight single-user browser screen
  for a phone already plugged into your laptop.
- Pick **DeviceFarmer STF** if you already operate a large legacy farm of
  unrooted physical phones and only need basic screen control and ADB booking.
- Pick **Holtdroid** if you want a modern, maintained portal combining
  on-demand Android containers, USB phones, WebView DevTools, HTTPS MITM,
  Frida, recordings and AI/Appium automation.

:::note[Disclaimer]
All product names and trademarks mentioned on this page belong to their respective owners and are used for identification and comparison only; Holtdroid is not affiliated with or endorsed by any of them. Tools evolve quickly and some details here may be outdated or mistaken — if you spot an inaccuracy, please open an [issue](https://github.com/holtdroid/holtdroid/issues) or submit a PR.
:::
