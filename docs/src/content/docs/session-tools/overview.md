---
title: Overview
description: The tool tabs to the right of a session's screen, what each one is for and when it appears.
sidebar:
  order: 1
---

To the right of a session's screen is the tools card with a row of
underlined tabs. Each one looks at the device or the app from another side.
DevTools, Inspector, MITM, Logcat, DNS, Routes, Files, Terminal, Deep link and Pixel perfect are in
the row; WebSockets and Cache are under **More** at its end, and the one picked
from there joins the row while it is open. Tabs stay open in the background
while you look at another one, so DevTools keeps its state and the terminal
its shell.

Not every tab is there in every session: a tab appears only when the session
can use it. [Network conditions](/session-tools/network/) are not a tab:
the **Network** row of the Device panel on the left opens them in a picker.

| Tab                                                | What it is for                                                                                                               | When it appears                                                               |
| -------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| **DevTools**                                       | Chrome DevTools for the app's WebViews: Elements, Console, Network, Sources                                                  | always ([WebView DevTools](/concepts/devtools/))                              |
| [**Inspector**](/session-tools/inspector/)         | Native view hierarchy snapshots with screen highlights, selector tester, Appium/Selenide snippets and tap/type/swipe actions | always                                                                        |
| [**MITM**](/session-tools/mitm/)                   | the device's requests, caching and WebSockets through the session's traffic proxy                                            | in redroid sessions with a [VPN](/concepts/vpn/)                              |
| [**Pixel perfect**](/session-tools/pixel-perfect/) | compare the screen with a design mockup, mark what is off and export it                                                      | unless the server turned it off (`pixelPerfect.enabled`)                      |
| [**WebSockets**](/session-tools/websockets/)       | the WebViews' sockets and event streams, frame by frame                                                                      | when the app has a WebView DevTools can reach and the session has no MITM tab |
| [**Cache**](/session-tools/cache/)                 | how the WebViews' requests use the HTTP cache and a CDN                                                                      | same as WebSockets                                                            |
| [**DNS**](/session-tools/dns/)                     | every name the device looks up, and rewrites of names to other addresses                                                     | in sessions with a [VPN](/concepts/vpn/)                                      |
| [**Routes**](/session-tools/routes/)               | where the connections go: servers, countries, networks, the VPN exit and slow paths                                          | in sessions with a VPN                                                        |
| [**Logcat**](/session-tools/logcat/)               | the device's log, with the app's lines and crashes                                                                           | when the session has ADB                                                      |
| [**Files**](/session-tools/files/)                 | the app's private data and the shared storage                                                                                | when the session has ADB                                                      |
| [**Terminal**](/session-tools/terminal/)           | a shell on the device                                                                                                        | when the session has ADB and the device a shell                               |
| **Deep link**                                      | open custom-scheme and `https://` links on the device, with browser history                                                  | when the session has ADB                                                      |

Logcat, Files, Terminal and Deep link talk to the device over ADB straight from your
browser (see [ADB tools](/concepts/adb/)). The connection opens
when you first open one of them; if it drops, the tab offers **Reconnect**.

## In recordings

A [recording](/concepts/recordings/) keeps what most of these tabs
show: its player has Logcat, the WebViews' Network, Console and WebSockets,
Cache, DNS, Routes and Pixel perfect, each as it was at the
moment you are at. Files and Terminal aren't recorded.
