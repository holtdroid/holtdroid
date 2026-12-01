# Investigating Apps & Authoring Automated Tests

Use this workflow when turning manual exploration of an Android app, WebView, or browser flow into reliable Appium / `selenide-appium` / Selenium tests running on Holtdroid (`/wd/hub`).

## Phase 1 — Launch for full visibility

Launch with HTTPS inspection and recording enabled so every native screen, WebView transition, and API call is captured:

```json
{
  "action": "sessions.launch",
  "params": {
    "build": "<source/id or app query>",
    "inspectHttps": true,
    "record": true,
    "wait": true
  }
}
```

## Phase 2 — Map native screens and variants

1. Call `holtdroid_inspect` `ui.tree` to see the focused activity (`pkg/.MainActivity`) and active elements (`[e1]`, `[e2]`, ...).
2. Always probe **stable selectors** before hardcoding them in test code:
   ```json
   {"action": "ui.selectors", "session": "<p>/<id>", "params": {"ref": "e5"}}
   ```
   - Prefer `id` (`AppiumBy.id`) or `accessibility id` (`AppiumBy.accessibilityId`) when marked `[unique]`.
   - Use `-android uiautomator` (`new UiSelector()...`) over brittle positional XPaths (`//FrameLayout[2]/LinearLayout[1]/...`).
   - Use `ui.selectors` with `{strategy, selector}` to test multi-screen fallback locators (e.g. a home screen that shows an inline `"Sign in"` button on some cold starts and a popup dialog on others).
3. Step through permissions, onboarding, and login in batches (`ui.run` with `observe: "diff"`). Check `device.state {clipboard: true}` or `setClipboard` if the app uses OTP/clipboard paste.

## Phase 3 — Native -> WebView transition

Once a button or deep link launches an in-app game/checkout/page inside a WebView:
1. Call `holtdroid_inspect` `web.targets` to inspect the WebView process name (`com.example.app` or `com.example.app:game`), socket, and URL.
2. Call `holtdroid_inspect` `web.dom` `{target: "<id>"}` to read accessible DOM roles, names, values, and `w<backendNodeId>` refs.
3. Verify interactions via `holtdroid_act` `web.run` (`fill`, `click`, `wait`) and watch `logs.console` / `mitm.flows` to learn which XHR/WebSocket events confirm completion (instead of arbitrary `Thread.sleep`).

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
