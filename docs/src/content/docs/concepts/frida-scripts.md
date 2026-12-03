---
title: Scripts & JS automation
description: Frida hooks, JavaScript session automations and background watchers, traffic rules and DNS rewrites kept in the portal, bound to apps by package, referenced by unique slug and iterated live in a session.
sidebar:
  order: 5
---

Holtdroid's script library holds four kinds of reusable building blocks you can combine in the same session:

- [**JS automations (`automation`)**](#js-automations-and-watchers) — JavaScript `onStart` hooks (auto-login, onboarding skip, deep-link setup) and background `watch(...)` handlers (auto-dismissing Android permission dialogs, promo popups or WebView modals). Runs directly in the session agent over native UI accessibility and Chrome DevTools Protocol without Frida, root or APK changes.
- [**Frida scripts (`frida`)**](#frida-hooks) — JavaScript that hooks methods inside the app's process (`frida -U -f <package>`): override WebView URLs, flip flags, log calls or unpin certificates.
- [**Traffic rules (`mitm`)**](#traffic-rules) — block, mock, redirect, rewrite or delay HTTP(S) and SSE responses in the [MITM proxy](/session-tools/mitm/).
- [**DNS rewrites (`dns`)**](#dns-rewrites) — answer the device's DNS queries with test hosts, CNAMEs or NXDOMAIN.

## The library: slugs and app bindings

**Scripts** in the dock has two sections:

- **Mine**: personal scripts, seen and run only by you.
- **Everyone's**: global scripts that everybody can run; admins create and edit them. **Copy to mine** makes a personal copy you can adjust.

Every script defines:

- **Slug** — a unique lowercase identifier (`^[a-z0-9]+(?:-[a-z0-9]+)*$`, 1–64 chars, e.g. `auto-login` or `game-url-override`), checked for uniqueness (`409 Conflict`) on create and update. Use stable slugs in automated tests and MCP calls instead of opaque random IDs.
- **Apps** — optional list of Android package names (`com.example.app`). Leave **Apps** empty (`All apps`) so every APK sees the script; bind packages so app-specific hooks and logins do not clutter other apps in the launch dialog or session **Scripts** panel.
- **Parameters** — typed inputs (`string`, `number`, `boolean`) with optional defaults, passed as `params.NAME` in Frida and automation JS or `{{NAME}}` in traffic and DNS rules.

The editor supports <kbd>⌘S</kbd> / <kbd>Ctrl S</kbd> and provides tailored autocomplete for both Frida (`Java`, `Interceptor`, `params.`) and Automation scripts (`onStart`, `watch`, `ui.`, `web.`, `app.`, `device.`, `mitm.`, `params.`).

## JS automations and watchers

An automation script (`kind: "automation"`) executes in an embedded Go engine inside the session agent (`goja`) and drives native Android UI and open WebView/Chrome targets synchronously—on virtual devices and physical phones alike, with no APK modification or Frida required.

### Startup actions (`onStart` / `onReady`)

Define a function named `onStart` (or `onReady`). Holtdroid runs it when the session starts with the app, when the app restarts, and whenever you click **Run now** or invoke MCP `scripts.run`:

```js
// Slug: auto-login  |  Params: EMAIL (required), PASSWORD (required)
function onStart({ ui, web, params, log, sleep }) {
  log("checking login state")

  // Skip optional native promo/permission sheets if shown
  ui.dismissIf({ text: "Skip" })

  // Wait for native sign-in screen and fill credentials
  if (ui.exists({ text: "Sign in" })) {
    ui.tap({ text: "Sign in" })
    ui.wait({ id: "com.example.app:id/email" }, 10000)
    ui.type({ id: "com.example.app:id/email" }, params.EMAIL)
    ui.type({ id: "com.example.app:id/password" }, params.PASSWORD, true)
    ui.wait({ text: "Home", timeoutMs: 15000 })
    return
  }

  // Or complete sign-in inside an embedded WebView
  if (web.targets().length > 0 && web.exists("input[name='email']")) {
    web.fill("input[name='email']", params.EMAIL)
    web.fill("input[name='password']", params.PASSWORD)
    web.click("button[type='submit']")
    sleep(500)
  }
}
```

### Persistent background watchers (`watch` / `watchers`)

Register background rules that poll safely (~900 ms interval, automatically backing off whenever manual touches or active test steps are in progress) and dismiss recurring system dialogs, in-app banners or WebView overlays:

```js
// Imperative watchers (system dialogs & in-app promo banners)
watch(
  "dismiss-permissions",
  {
    scope: "system",
    textAny: ["While using the app", "Allow", "Allow notifications"],
    cooldownMs: 1500,
  },
  ({ ui, log }) => {
    ui.dismissIf({ text: "While using the app" }) ||
      ui.dismissIf({ text: "Allow notifications" }) ||
      ui.dismissIf({ text: "Allow" })
    log("dismissed OS permission dialog")
  },
)

// WebView DOM / JS watcher (cookie banners, upgrade modals)
watch(
  "close-cookie-modal",
  {
    scope: "web",
    selector: ".cookie-banner button.accept, [data-testid='close-promo']",
    cooldownMs: 3000,
  },
  ({ web, log }) => {
    if (web.exists(".cookie-banner button.accept")) {
      web.click(".cookie-banner button.accept")
    } else {
      web.click("[data-testid='close-promo']")
    }
    log("closed WebView overlay")
  },
)

// Or declarative style
export const watchers = [
  {
    name: "whats-new-modal",
    scope: "native",
    id: "com.example.app:id/whats_new_close",
    run({ ui }) {
      ui.tap({ id: "com.example.app:id/whats_new_close" })
    },
  },
]
```

### JavaScript Automation API

Both global bindings and the context argument `{ ui, web, app, device, mitm, params, log, sleep }` are available:

| Helper                                | Main methods                                                                                                                                                                                                                                                   |
| ------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ui` (Native Android)                 | `tree(find?)`, `exists(target)`, `wait(target, timeoutMs?)`, `tap(target)`, `long(target)`, `dismissIf(target)`, `type(target, text, submit?)`, `key(name)`, `swipe({x1,y1,x2,y2,durationMs?})`                                                                |
| `web` (WebView & Chrome DevTools CDP) | `targets()`, `find(query, opts?)`, `text(opts?)`, `exists(sel)`, `click(target)`, `tap(target)`, `fill(target, val)`, `select(target, val)`, `key(name)`, `type(text)`, `navigate(url)`, `wait(opts)`, `eval(js)`                                              |
| `app`                                 | `restart()`, `clearWebView()`, `open(uri)`, `info()` (`{ package, activity }`)                                                                                                                                                                                 |
| `device`                              | `back()`, `home()`, `press(name)`, `sleep(ms)`, `location(id)`, `networkProfile(name)`, `clipboard(text?)`                                                                                                                                                     |
| `mitm`                                | `flows({url?, host?, path?, method?, status?, contentType?, since?, sinceTime?, limit?, wait?})`: the proxy's finished flows without bodies, each with `seq` and `wallEnd`; `since: <seq>` plus `wait: <ms>` waits for the first matching flow after an action |
| `params` / `log` / `sleep`            | `params.KEY` (typed library params), `log(...args)` (streamed live to the Scripts panel & `scripts.log`), `sleep(ms)`                                                                                                                                          |

Targets in `ui.*` accept plain text strings, `{ text, id, desc, ref, x, y }`, or `{ gone: ... }` for `ui.wait`. Targets in `web.*` accept CSS selectors or `{ ref, selector, find, x, y }`.

## Running multiple scripts

You can attach multiple saved or inline scripts to the same session—both from the UI and from code. Holtdroid applies them in order:

1. **DNS rewrites** (`dns`)
2. **Traffic rules** (`mitm`, enabling HTTPS decryption automatically)
3. **Frida hooks** (`frida`, in every app start)
4. **JS automations** (`automation`, starting watchers and executing `onStart` once ready)

**From the launch dialog.** Tick as many compatible scripts as you want (automatically filtered to the selected app's package) and fill in their parameters. Launch stays disabled until every required parameter is set.

**From the API (`POST /api/v1/sessions`).** Pass saved scripts by `slug` (recommended) or `id`, plus optional inline entries (`source` for Frida, `automation` for JS automation, `rules` for MITM, or `dns` for DNS rewrites):

```json
{
  "source": "uploads",
  "artifactId": "…",
  "scripts": [
    { "slug": "game-url-override", "params": { "MY_URL": "https://test.example/game" } },
    { "slug": "auto-login", "params": { "EMAIL": "qa@example.com", "PASSWORD": "secret" } },
    {
      "name": "dismiss-perm",
      "automation": "watch('perm', {scope:'system', text:'Allow'}, ({ui}) => ui.tap({text:'Allow'}))"
    }
  ]
}
```

**From WebDriver tests (`holtdroid:options.scripts`).** See [WebDriver](/tools/webdriver/):

```java
caps.setCapability("holtdroid:options", Map.of(
    "target", "native",
    "source", "uploads",
    "artifact", artifactId,
    "scripts", List.of(
        Map.of("slug", "auto-login", "params", Map.of("EMAIL", user, "PASSWORD", pass)),
        Map.of("slug", "game-url-override", "params", Map.of("MY_URL", testUrl)))));
```

## Iterating live in a running session and via MCP

The session page's **Scripts** tab gives you live tabs for **Automation**, **Frida**, and **Traffic rules**, filtered to the session's running app package:

- **Enable multiple at once:** check multiple saved Automation, Frida or MITM scripts from the library bar and click **Apply** inside the running session.
- **Automation tab:** edit JS code live, fill parameters, click **Run now** (executes `onStart` immediately), **Run & keep watchers** (registers background watchers across app restarts), or **Restart with it**, pause/resume active watchers on the fly, read streamed `log()` lines and watcher triggers, and click **Save** / **Save as new** back to the library.
- **Frida tab:** inject hooks live or on restart; `console.*` streams to Logcat under `frida:<script name>` and appears directly under the editor.
- **Traffic rules tab:** compose live MITM rules or merge multiple saved rule sets without restarting the session.

### Managing and testing scripts from AI agents (MCP)

AI coding agents connected over [MCP](/tools/mcp/) have full library and live-session control:

- `holtdroid_inspect scripts.list {kind?, package?, query?, session?}` — discover saved scripts (auto-filtered by the app or running session) and inspect active automation watchers/Frida scripts.
- `holtdroid_inspect scripts.get {slug | id | name}` — read full code, rules, app bindings and parameters.
- `holtdroid_act scripts.run {session, slug|name|source, kind:"frida"|"automation", keep?, restart?, op:"run"|"state"|"pause-watchers"|"resume-watchers"|"clear"}` — test hooks or `onStart` + `watch(...)` code right inside a live session.
- `holtdroid_inspect scripts.log {session, limit?}` — read automation console output, watcher triggers and errors without scraping logcat.
- `holtdroid_act scripts.save {slug, name, kind, apps?, source?, rules?, dns?, params?}` & `scripts.delete` — persist tested scripts into the library once working.

## Parameters & Frida hooks

Values that change between runs belong under **Parameters**:

| Field    | Meaning                                                            |
| -------- | ------------------------------------------------------------------ |
| Name     | Variable key (`params.NAME` in JS, `{{NAME}}` in MITM/DNS rules)   |
| Label    | Human-friendly label shown in the launch dialog and Scripts panel  |
| Type     | `string`, `number` or `boolean` (verified and typed at launch/run) |
| Default  | Fallback when omitted                                              |
| Required | Launch/run fails cleanly when empty and no default exists          |

A Frida script written for the `frida` CLI works with Holtdroid directly—`Java` is preloaded with Holtdroid's shared `frida-java-bridge`:

```js
Java.perform(function () {
  var WebView = Java.use("android.webkit.WebView")
  WebView.loadUrl.overload("java.lang.String", "java.util.Map").implementation = function (url, headers) {
    console.log("[loadUrl] " + url + " -> " + params.MY_URL)
    return this.loadUrl(params.MY_URL, headers)
  }
})
```

## Traffic rules

A traffic script (`kind: "mitm"`) is an ordered list of rules matching host (`*.example.com`), path (`/api/*`) and methods (`GET`, `POST`, …): **Block**, **Mock**, **Redirect**, **Headers**, **Replace text** (bodies up to 8 MiB and SSE events), or **Delay**, with `{{NAME}}` placeholders. Launching with traffic rules turns **Decrypt HTTPS** on automatically.

## DNS rewrites

A DNS script (`kind: "dns"`) applies exact or `*.` rewrites (`address`, `cname`, `block`, `nxdomain`) before the app starts, supporting `{{NAME}}` parameters.

## Where each kind works

- **JS automations, Traffic rules and DNS rewrites** run in the session agent across providers (virtual devices and physical phones, no root or Frida needed).
- **Frida hooks** require a session started under Frida (virtual devices on `provider-emulator` or `provider-docker`, or rooted physical devices); a launch containing Frida scripts targets only Frida-capable providers.

## Configuration

```yaml
scripts:
  enabled: true # default; false turns off the library and launch scripts option
  # storage: dedicated object store (defaults to the api's storage)
```

Scripts are stored as JSON files (`global/<id>.json`, `users/<hash>/<id>.json`, and launch bundles in `launch/<id>.json` pruned after a week). Give `scripts.storage` persistent storage when the api's main storage is a cache volume.
