# WebDriver gateway

Decision #196; access tokens #197. Roadmap: Phase 4.14. Built so far: access tokens, `target: chrome` (phase 1), `se:cdp` (phase 2), `target: webview` and `target: app` (phase 3), the extensions and launch-time network, DNS and device settings (phase 4), recording links, test markers and the public docs page (phase 5).

## Goal

Existing Selenium/Selenide suites get an Android device by changing the URL
of their `RemoteWebDriver`, the way they use Moon, Selenoid or BrowserStack:

```java
var config = ClientConfig.defaultConfig()
    .baseUrl(new URL("https://holtdroid.homelab.example/wd/hub"))
    .authenticateAs(new UsernameAndPassword("ci", System.getenv("HOLTDROID_TOKEN")))
    .readTimeout(Duration.ofMinutes(5));
var driver = RemoteWebDriver.builder().oneOf(caps).config(config).build();
```

A test can:

- drive **Chrome** (a Chromium build from the `chromium` source),
  **Holtdroid WebView**, the **WebView of any app** (`chromedriver`), or
  the **native UI of any app** (`appium-uiautomator2-server`, decision
  #203) with plain WebDriver / Appium commands;
- use Selenium DevTools (`HasDevTools` through `se:cdp`) in browser and
  WebView targets;
- pick the VPN location at launch and switch it mid-test;
- turn on emulated network conditions (networks, scenarios, regions);
- read the device's DNS queries and set DNS rewrites;
- read the device's connections (host, address, port, outbound, CDN edge,
  bytes, place);
- change device settings, read the clipboard, take a whole-screen
  screenshot, pin markers in the recording.

The gateway is a thin layer. WebDriver itself is chromedriver (for web
targets) or `appium-uiautomator2-server` (for `native`) inside the agent;
network, DNS, connections and device settings are the Agent API endpoints
that already exist; launch, limits, queueing, recordings and audit are
those of `POST /api/v1/sessions`.

Out of scope: Node Appium server and plugins, a WebDriver of our own over CDP,
a full Selenium Grid (only `/wd/hub/status`), physical phones in the first
version, a warm device pool.

## Architecture

```mermaid
flowchart LR
  T[Tests<br/>RemoteWebDriver] -- "W3C /wd/hub + access token" --> API
  T -- "se:cdp wss (signed URL)" --> API
  subgraph Cluster
    API[api: /wd/hub<br/>stateless gateway]
    PR[provider]
    subgraph Session Pod
      AG[agent<br/>/v1/webdriver, /webdriver/*]
      CD[chromedriver<br/>127.0.0.1]
      AND[Android<br/>Chrome / WebView]
      SB[sing-box sidecar<br/>VPN, DNS, netem]
    end
  end
  API -- "createSession / stopSession" --> PR
  API -- "contract.AgentClient + /webdriver proxy" --> AG
  AG --> CD -- "adb (local)" --> AND
  AND --> SB
  AG -. "GET /internal/chromedriver/{major}" .-> API
```

- The api mounts `/wd/hub` behind `auth.Middleware`. Callers authenticate
  with an access token (#197) that has the `webdriver` scope, as HTTP Basic
  (any user name, the token as the password, which is what Selenium sends
  for credentials in the hub URL) or as `Authorization: Bearer`.
- The WebDriver session id encodes everything the api needs:
  `hd.{provider}.{session}.{chromedriver session id}`, so any replica routes
  a command without storing anything.
- The agent starts chromedriver on `127.0.0.1` on the first
  `POST /v1/webdriver` and proxies `/webdriver/*` to it. adb is local to the
  session; on redroid adbd runs as root, so chromedriver writes
  `/data/local/tmp/chrome-command-line` itself.
- chromedriver matches the **major version** of what is tested (that is
  all chromedriver checks). The agent reads the package's version
  (`dumpsys package`) and downloads `{internalURL}/internal/chromedriver/{major}`;
  the api serves it from a storage cache filled from Chrome for Testing
  (`latest-versions-per-milestone-with-downloads.json`,
  `chromedriver-linux64.zip`, every milestone from 115 including Canary).
  `webdriver.chromedriver` points at a mirror of that index for networks
  without internet access. A milestone the index lacks fails the launch.
- Providers don't change: chromedriver arrives through an agent call after
  the session is `ready`, not through `CreateSession`.

## Targets

`holtdroid:options.target` chooses what is tested.

| `target`           | What starts                                                                                                                                                                                                                                                                                                                              | `goog:chromeOptions` the agent sets                                                               | chromedriver major from                                                                                          |
| ------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `chrome` (default) | a Chromium build from `webdriver.chromeSource` (`chromium`); `build` is a milestone, a `channel` tag (`stable`, `beta`) or `latest`, `stable` by default; only builds whose `abis` tag a provider runs                                                                                                                                   | `androidPackage: org.chromium.chrome`; the client's `args` and `prefs` pass through               | the APK                                                                                                          |
| `webview`          | Holtdroid WebView (`io.github.holtdroid.webview`), the newest `holtdroid-webview-X.Y.Z.apk` of `webdriver.webviewSource` (`github`) unless `source` and `artifact` name one; the agent opens `url` (`about:blank` by default) with `am start -W` and the `preset` plus `webviewSettings` (its "Control from adb" extras, each as `--es`) | `androidPackage`, `androidUseRunningApp: true`, `androidProcess`                                  | the WebView provider (`webview`, an id from `/api/v1/webviews`; newest Stable Chromium WebView by default, #181) |
| `app`              | any APK (`source`, `artifact`, required); its WebViews are debuggable through Frida, the APK is untouched; `url` is opened as a deep link in the app; the agent starts the app when it is closed and waits up to a minute for a WebView page (apps that open with a native screen need a deep link)                                      | `androidPackage`, `androidUseRunningApp: true`, `androidProcess` (`process` for `:sub` processes) | the WebView provider                                                                                             |
| `native`           | any APK (`source`, `artifact`, required); also chosen automatically when `appium:automationName` is `UiAutomator2` and `target` is omitted; `url` opens a deep link in the app; drives the native Android UI through `appium-uiautomator2-server` on device port `6790` (decision #203) without Node Appium and supports `NATIVE_APP` ↔ `WEBVIEW_<process>` switching on demand via `chromedriver` | `platformName: Android`, `automationName: UiAutomator2`, `appPackage`; `waitForIdleTimeout` and `waitForSelectorTimeout` default to `0` (`appium:settings[…]` overrides them) | none until switching to `WEBVIEW_*`, then the WebView provider |

Several WebViews in one process are windows to chromedriver
(`getWindowHandles`, `switchTo().window`).

## Lifecycle

The gateway mirrors how suites use BrowserStack: `POST /wd/hub/session`
launches a new device, `DELETE` stops it. A suite that reuses its driver
reuses the device, since that is one WebDriver session. Nothing is kept
after `quit`; failures are investigated through the recording and the
session link.

- `POST /session` waits for `ready` up to `webdriver.startTimeout`
  (5 minutes by default); clients need a read timeout at least as long.
  With `queue` (default `true`) launches over the slot count or the user's
  limit wait in line within the same timeout.
- Every WebDriver command counts as session activity, so the idle reaper
  never stops a device mid-test. A test that dies without `quit` is reaped
  as usual.
- The network is what a launch from the UI without choices gets: the
  provider's default location and the measured route (#136), no network
  conditions and no region. `network`, `region` and `dns` apply only when
  given.

## Capabilities

```json
{
  "browserName": "chrome",
  "holtdroid:options": {
    "target": "chrome",
    "build": "stable",
    "source": "…",
    "artifact": "…",
    "webview": "…",
    "url": "https://…",
    "preset": "unlocked",
    "webviewSettings": { "ssl": "ignore" },
    "process": "com.example:web",
    "provider": "…",
    "android": "15",
    "screen": "…",
    "darkMode": false,
    "location": "lv",
    "network": "lte",
    "region": { "region": "…", "server": "…", "backends": ["api.example.com"] },
    "dns": {
      "rewrites": [
        { "pattern": "*.example.com", "kind": "address", "addresses": ["10.0.0.1"], "ttl": 60, "enabled": true }
      ]
    },
    "device": { "locales": ["en-US"], "timeZone": "Europe/Riga" },
    "record": true,
    "name": "BlackjackSeatsTests › seats are taken",
    "queue": true
  }
}
```

- `provider`, `android`, `screen`, `darkMode`, `location`, `record`,
  `inspectHttps`, `queue`, `webview`, `source` and `artifact` go to
  `POST /api/v1/sessions` unchanged.
- `network` (a network profile id), `region` (`{region, server?, backends?}`),
  `device` (any `DeviceSettings`) and `dns` (`DNSSettings`) are applied with
  `PATCH /v1/device` and `PUT /v1/dns` after `ready` and before the browser
  starts, so the first page load already goes through them; a refusal fails
  the launch with `session not created`.
- `name` goes into the launch's audit details and, when the session is
  recorded, becomes the recording's first marker (a flag), so a test's
  recording is found by its name. There is no label on the session itself.
- Only providers whose capabilities say `webdriver` take WebDriver
  sessions (emulator, not phones yet). chromedriver uses the agent's adb
  server (`ANDROID_ADB_SERVER_PORT`).
- The session image carries
  chromedriver's libraries (`libnss3`, `libglib2.0-0t64`, `libxcb1`).

The response carries chromedriver's capabilities plus `se:cdp`,
`holtdroid:session` (`{provider, id, url}`, `url` being the session page
with the live screen) and `holtdroid:recording`.

### BrowserStack, Moon and Selenoid capabilities (decision #212)

`vendorOptions` (`internal/api/webdriver_compat.go`) reads `bstack:options`,
`moon:options`, `selenoid:options`, `appium:app`, `appium:platformVersion`
and `appium:deviceName` into `wdOptions` before `holtdroid:options` is
decoded over them, then drops them from what the agent gets. Choices that
depend on a provider (a `geoLocation` country, an Android version, a
device's screen) are hints: `applyVendorHints` takes them only when a
WebDriver provider offers them, so an unknown device or country leaves the
default instead of failing. `platformName` other than Android fails.

`appium:app` names an upload: `bs://<encoded artifact id>`, a `custom_id`
(tag `customId` in the sidecar, the caller's newest) or `owner/custom_id`.
`POST /wd/app-automate/upload` (multipart `file`, `custom_id`) stores a
private temporary upload and answers BrowserStack's
`{app_url, custom_id, shareable_id}`; `GET /wd/app-automate/recent_apps[/{custom_id}]`
lists them. Both sit under `/wd/`, so a `webdriver` token reaches them and
nothing about them lives in memory. `executeScript` with
`browserstack_executor:` is answered by the api: `setSessionStatus` and
`annotate` pin markers, `getSessionDetails` returns links, anything else is
`unsupported operation`.

## DevTools (`se:cdp`)

Selenium connects to `se:cdp` itself and sends no headers there, so the api
returns a short-lived signed URL, `wss://{host}/wd/cdp/{token}`, signed
with a key derived from `auth.sessionKey` and bound to the user, the
session and the DevTools socket. Behind it is a browser-level CDP endpoint
in the agent (`/devtools/{socket}/json/version`, `/json/list`,
`WS /devtools/{socket}/browser`), shared with the MCP plan.

The grant is base64url JSON (provider, session, chromedriver id, user,
expiry: the user's session TTL) and an HMAC; nothing is stored. Behind it
the agent reads `/json/version` at chromedriver's `debuggerAddress` (its own
adb forward of the browser's DevTools socket) and proxies the WebSocket to
`webSocketDebuggerUrl`.

Chrome has a browser target, and so has Chromium's WebView: on the live
deployment (2026-11-30) the `webview_devtools_remote_<pid>` socket of
Holtdroid WebView on WebView 133 answered `/json/version` with
`webSocketDebuggerUrl: …/devtools/browser`, and `Target.getTargets` over it
listed the page. So `se:cdp` takes the same path for every target and no
browser shim was built; a WebView that lacks the target answers 502 on
`se:cdp` while WebDriver itself keeps working.

## Extensions: `/wd/hub/session/{sid}/holtdroid/…`

Plain JSON (not wrapped in `value`), no SSE, same owner check as the
WebDriver commands, each call counting as activity. Each route proxies an
Agent API endpoint, audited as the UI's calls are (`session.location`,
`session.clipboard`); errors are `{status, detail}`, 404 for an unknown
name and 405 for a method the route doesn't take.

| Method and path                                          | What                                                                                                                                                                       | Agent                                     |
| -------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------- |
| `GET network`                                            | `{location, externalIp, country, route}`                                                                                                                                   | `GET /v1/network`                         |
| `PUT network/location`                                   | `{location}`: switch the VPN location mid-test                                                                                                                             | `PUT /v1/network/location`                |
| `GET`/`PATCH device`                                     | `DeviceState` / any `DeviceSettings`; bad network is `{networkProfile}` (`full` turns it off), a region `{networkRegion}`                                                  | `GET`/`PATCH /v1/device`                  |
| `GET`/`PUT dns`, `POST dns/flush`                        | rewrites and TTL, clearing Android's cache                                                                                                                                 | `/v1/dns`, `/v1/dns/flush`                |
| `GET dns/log?after={id}`                                 | `{items, last}`: queries newer than `after` (the last 2000 kept); `last` is the next cursor                                                                                | **new** `GET /v1/dns/log`                 |
| `GET connections?since={RFC 3339}`                       | `{items, database, addresses}`: open connections and the ones that closed at or after `since`, with the api's DB-IP place of each address                                  | **new** `GET /v1/connections/log`         |
| `GET screenshot`                                         | PNG of the whole screen                                                                                                                                                    | `GET /v1/device/screenshot`               |
| `GET ui`                                                 | native views (system dialogs over a WebView)                                                                                                                               | `GET /v1/device/ui`                       |
| `GET`/`POST clipboard`                                   | `{text}`                                                                                                                                                                   | `/v1/clipboard`                           |
| `POST markers`                                           | `{label, kind?, icon?}` at this moment on the running recording; `kind` `start`, `pass`, `fail`, `skip`, `end`, `note` gives the icon (flag, check, bug, alert, pin, star) | api `POST …/recording/markers` logic      |
| `POST app/{restart\|reinstall\|clear-data\|clear-cache\|clear-webview}` | a clean app or WebView reset between tests: the action runs, then the WebDriver session is reattached under the same id                                                    | **new** `POST /v1/webdriver/app/{action}` |
| `GET`/`POST recording`                                   | `{active, id, url, share}`: the recording, its portal page and, after `POST {share: true}`, its public `/r/{token}` link                                                   | api recordings and share logic            |

A test takes `last` (DNS) or the time (connections) before an action and
reads what happened after it. Without a VPN sidecar DNS and connections
answer 400 and the network conditions are absent from `device`.

The new session's capabilities also carry `holtdroid:recording`
`{id, url}` while the session is recorded.

## Several tests on one device

Marker answers carry `url` (and `share` once the recording is shared):
the recording page with `#t={seconds}&marker={id}`, which the player
reads to seek to the marker and highlight it. Tests put the failure
marker's link into their report.

A device takes about half a minute to start, so the documented pattern
keeps one WebDriver session per test class (or suite) and brackets each test
with markers: `start` with the test's name, then `pass` or `fail` with the
assertion's message. The recording then reads as a list of tests, and the
share link goes into the test report. State between tests is reset from the
test with `POST app/clear-data` (or `clear-cache`, `restart`,
`reinstall`): the agent runs the app action, then opens a new chromedriver
session with the same start parameters and keeps answering to the session
id the client knows, so the test goes on with the same driver. Pages and a
DevTools connection opened before are gone. Lighter resets (cookies,
storage, DevTools' `Storage.clearDataForOrigin`) stay with the test. A recording keeps up to 200 markers. The public page
`tools/webdriver` has a JUnit 5 and Selenide example (a driver provider, a
small client for the extensions and an extension that sets the markers and
adds the recording link to Allure).

There are two kinds of bad network: `PATCH device {networkProfile}` is
`tc netem` on the tunnel for the whole device, with scenarios such as
`subway`; CDP `Network.emulateNetworkConditions` through `se:cdp` throttles
one browser.

## Contract changes

Agent API:

- `POST /v1/webdriver` `{target, chromedriverUrl, capabilities, process?, open?, link?}`
  → `{sessionId, capabilities}`; 409 when a WebDriver session exists (one
  per device). The api proxy refuses it from browsers.
- `DELETE /v1/webdriver`.
- `ANY /webdriver/session/{id}/…`, reachable only by the api.
- `GET /devtools/{socket}/json/version`, `/json/list`, `WS /devtools/{socket}/browser`.
- `GET /v1/dns/log?after=`, `GET /v1/connections/log?since=`.
- The fake agent answers a minimal WebDriver (new session, url, title,
  delete) so the gateway is tested in `internal/api/api_test.go`.

api: `/wd/hub/status`, `/wd/hub/session`, `/wd/hub/session/{sid}/*`,
`/wd/hub/session/{sid}/holtdroid/*`, `/wd/cdp/{token}`,
`/internal/chromedriver/{major}`.

Configuration: `webdriver.enabled` (default `false`),
`webdriver.startTimeout` (5m), `webdriver.chromeSource` (`chromium`),
`webdriver.chromedriver` (the Chrome for Testing index).

Audit: launches and stops as today with `client: webdriver`; location, DNS
and network changes are the events the UI already emits.

## Security

- Off by default.
- chromedriver listens on the agent's `127.0.0.1`; only the api reaches it,
  after the owner check.
- No shell and no adb through WebDriver; the extensions are a subset of
  what the owner can do in the UI.
- `se:cdp` tokens are short-lived and bound to one socket.
- An access token in the hub URL can end up in client logs; the docs use
  `ClientConfig.authenticateAs`.

## Phases

| #   | What                                                                                                                                                                                                                                            |
| --- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 0   | Decisions #196 and #197; access tokens (done)                                                                                                                                                                                                   |
| 1   | Agent: chromedriver download by major, start, proxy, `target: chrome`; api: `/wd/hub`, id encoding, waiting for `ready`, activity, stop, chromedriver cache; fake agent and tests; Selenium Java against a Chromium build on the cluster (done) |
| 2   | `se:cdp`: browser-level CDP in the agent and signed `/wd/cdp` (done)                                                                                                                                                                            |
| 3   | `target: webview` and `target: app`; no shim needed, Chromium's WebView has a browser target                                                                                                                                                    |
| 4   | Extensions, the `dns/log` and `connections/log` snapshots, launch-time `network`, `region`, `dns`, `device`, `name` (done)                                                                                                                      |
| 5   | Recording links and test markers; docs page "WebDriver (Selenium)" (`tools/webdriver`) in three languages with a JUnit 5 and Selenide example (done)                                                                                            |
| 6   | Integration in the first consumer's suite (a driver, a capabilities builder, a small client for the extensions)                                                                                                                                 |
| —   | Later: physical phones (chromedriver through the host adb server), a warm pool                                                                                                                                                                  |
