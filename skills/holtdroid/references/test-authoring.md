# Investigating Apps & Authoring Automated Tests

Use this workflow when turning manual exploration of an Android app, WebView, or browser flow into reliable Appium / `selenide-appium` / Selenium tests running on Holtdroid (`/wd/hub`).

## Phase 1 — Launch for full visibility

1. Check saved Frida hooks, JS automation scripts, traffic rules, and DNS rewrites first with `holtdroid_inspect` `scripts.list` `{package: "<com.example.app>"}` (for URL/environment overrides, auto-login `onStart` hooks, or popup watchers).
2. Launch with HTTPS inspection and recording enabled (passing any helpful `{slug, params}` entries in `scripts[]`), then **immediately open `watchUrl` in your built-in browser/preview panel before running other device actions**:

```json
{
  "action": "sessions.launch",
  "params": {
    "build": "<source/id or app query>",
    "inspectHttps": true,
    "record": true,
    "scripts": [{"slug": "auto-dismiss-permissions"}],
    "wait": true
  }
}
```

## Phase 2 — Map native screens, overrides, and variants

1. If the test targets a dev/staging endpoint or needs auto-login/watchers on a live session, run or iterate on saved scripts by `slug`:
   ```json
   {"action": "scripts.run", "session": "<p>/<id>", "params": {"slug": "<script-slug>", "params": {"url": "..."}, "keep": true, "restart": true}}
   ```
2. Call `holtdroid_inspect` `ui.tree` to see the focused activity (`pkg/.MainActivity`) and active elements (`[e1]`, `[e2]`, ...). Use `ui.run` with `tap` by `{text, id, desc}` or `ref`, and prefer guest/demo/preview entry points when exploring embedded views without credentials.
3. Always probe **stable selectors** before hardcoding them in test code:
   ```json
   {"action": "ui.selectors", "session": "<p>/<id>", "params": {"ref": "e5"}}
   ```
   - Prefer `id` (`AppiumBy.id`) or `accessibility id` (`AppiumBy.accessibilityId`) when marked `[unique]`.
   - Use `-android uiautomator` (`new UiSelector()...`) over brittle positional XPaths (`//FrameLayout[2]/LinearLayout[1]/...`).
   - Use `ui.selectors` with `{strategy, selector}` to test multi-screen fallback locators (e.g. a home screen that shows an inline `"Sign in"` button on some cold starts and a popup dialog on others).
3. Step through permissions, onboarding, and login in batches (`ui.run` with `observe: "diff"`). Check `device.state {clipboard: true}` or `setClipboard` if the app uses OTP/clipboard paste.

## Phase 3 — Native -> WebView transition

Once a button or deep link launches an in-app game/checkout/page inside a WebView:
1. Call `holtdroid_inspect` `web.targets` to inspect the WebView process name (`com.example.app` or `com.example.app:game`), socket, and URL. When a single page target is active, `web.*` actions select it automatically.
2. Explore and rank WebView locators quickly:
   - Use `web.find {query}` to locate elements with refs (`[w202]`), attributes, and selectors, or `web.text` for fast visible-text assertions.
   - Use `web.dom {ref: "w42", attrs: ["data-test-id", "class", "aria-label"]}` to expand only a specific panel/subtree with raw DOM attributes, and `web.selectors {ref: "w202"}` to get ranked, live-verified CSS and XPath locators.
   - Use `web.shot {ref}` to crop/zoom a WebView element or `<canvas>` region without full-device screen coordinates.
3. Verify interactions via `holtdroid_act` `web.run` (`click`, `tap` for real canvas/coordinate touch, `fill`, `select`, `scroll`, `key`, `type`, `wait` with `selector`/`text`/`js`/`gone`, `eval` with `timeoutMs`, defaulting to `observe: "diff"` or `"diff+shot"`). Watch `web.console {onlyErrors: true}`, `web.network {urlPattern, requestId}` (with response bodies even without MITM), or `mitm.flows` to confirm completion instead of arbitrary `Thread.sleep`.

## Phase 4 — Verify test isolation (`clear-webview` vs `clear-data`)

When an app requires heavy native login, resetting full app data before every test slows down suites or triggers anti-abuse rate limits:
1. Test `{"action": "app.control", "session": "<p>/<id>", "params": {"op": "clear-webview"}}` after reaching a logged-in WebView state.
2. Inspect `ui.tree` + `web.targets`: verify whether native auth (`shared_prefs`/tokens) remained intact while WebView cookies/cache were wiped cleanly.
3. Only fall back to `"clear-data"` when tests specifically validate fresh install or login flows.

## Phase 5 — Output ready Holtdroid `/wd/hub` capabilities

Use Holtdroid's standard W3C extensions so CI tests reuse one device session per class with markers and recording links:
- **`target: "native"`** (with `appium:automationName: "UiAutomator2"`): drives native Android login & switches cleanly into `WEBVIEW_<process>` contexts via `driver.context(...)`.
- **`target: "app"`**: skips native steps by deep-linking (`link`) straight into an app's WebView and driving it via chromedriver.
- **`target: "chrome"` / `"webview"`**: drives Chromium directly (e.g. mobile web or standalone WebView harness).
- Between tests on the same session: call `POST /wd/hub/session/{sid}/holtdroid/app/clear-webview` (or `clear-data`) and pin `start`/`pass`/`fail` markers via `/holtdroid/marker`.
