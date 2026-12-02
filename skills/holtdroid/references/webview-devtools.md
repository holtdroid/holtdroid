# Embedded WebView & Mobile Chrome Debugging (CDP)

Use this reference whenever an Android app opens an embedded WebView (`android.webkit.WebView`) or when automating mobile Chromium directly.

## 1. Inspect open targets first

```json
{"action": "web.targets", "session": "<p>/<id>"}
```
Returns each CDP socket, WebView process (`com.example.app` or `com.example.app:web`), page `target` ID, title, and URL. When only one page target is active, all `web.*` actions target it automatically; pass `target` + `socket` explicitly if several WebViews are open.

## 2. Read & search the DOM without flooding context

- **Search by role, visible text, or label (returns refs `[w12]`):**
  ```json
  {"action": "web.find", "session": "<p>/<id>", "params": {"query": "Place Bet"}}
  ```
- **Read visible page text (fast assertions):**
  ```json
  {"action": "web.text", "session": "<p>/<id>"}
  ```
- **Inspect a specific panel/subtree with raw DOM attributes & ready selectors:**
  ```json
  {
    "action": "web.dom",
    "session": "<p>/<id>",
    "params": {"ref": "w42", "attrs": ["data-test-id", "class", "id", "aria-label"]}
  }
  ```
- **Rank unique CSS & XPath selectors for automated tests:**
  ```json
  {"action": "web.selectors", "session": "<p>/<id>", "params": {"ref": "w42"}}
  ```
- **Crop a WebView element screenshot (useful for `<canvas>` widgets):**
  ```json
  {"action": "web.shot", "session": "<p>/<id>", "params": {"ref": "w42", "padding": 12}}
  ```

## 3. Drive WebViews & `<canvas>` controls in `web.run`

`web.run` supports batched steps with `observe: "diff"` / `shot: true` and global `timeoutMs`:

- **Form controls:**
  - `{"fill": {"target": "w15", "value": "qa@example.com"}}` (also works with CSS selector strings or checkbox booleans)
  - `{"select": {"target": "w21", "value": "EUR"}}` (`<select>`)
  - `{"click": "w30"}` (DOM click)
- **Canvas / coordinate touch & scroll (real CDP Touch/Input events):**
  - `{"tap": [180, 420]}` or `{"tap": {"ref": "w42"}}`
  - `{"scroll": "down"}` or `{"scroll": {"ref": "w50", "dir": "down"}}`
  - `{"type": "50", "submit": true}` and `{"key": "Escape"}` / `"Enter"` / `"Tab"`
- **Synchronization waits:**
  - `{"wait": {"text": "Confirmed", "timeoutMs": 10000}}`
  - `{"wait": {"selector": ".ready-banner", "timeoutMs": 10000}}`
  - `{"wait": {"gone": ".spinner", "timeoutMs": 10000}}`
  - `{"wait": {"js": "window.__APP_READY === true", "timeoutMs": 15000}}`
- **Direct JS evaluation** (when `mcp.allowEval` is true):
  - `{"eval": "document.querySelector('[data-balance]')?.textContent"}`

## 4. Target-scoped Console & Network

Filter WebView logs cleanly to one target before pulling heavy MITM payloads:

- Errors only from JS console / uncaught exceptions:
  ```json
  {"action": "web.console", "session": "<p>/<id>", "params": {"onlyErrors": true, "pattern": "TypeError|fetch"}}
  ```
- Matching XHR/fetch requests:
  ```json
  {"action": "web.network", "session": "<p>/<id>", "params": {"urlPattern": "/api/checkout", "failedOnly": false}}
  ```
- Full headers + response body of one request:
  ```json
  {"action": "web.network", "session": "<p>/<id>", "params": {"requestId": "req-2"}}
  ```

## 5. Resetting WebView state vs escalation

- **Reset only WebView cookies & storage (preserve native login!):**
  ```json
  {"action": "app.control", "session": "<p>/<id>", "params": {"op": "clear-webview"}}
  ```
- **Escalate to full `chrome-devtools-mcp` (Lighthouse, Performance traces, heap snapshots):**
  `connect.setup` `{session: "<p>/<id>", need: "devtools"}` prints the exact authenticated `--browserUrl` / `--wsEndpoint` command.
