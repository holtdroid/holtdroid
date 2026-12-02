# App Debugging & QA Verification Recipes

## Diagnose crashes & native errors
- **Crash stack traces:** `holtdroid_inspect` `logs.crash` `{limit: 50}`.
- **App warnings & errors incrementally:** `logs.logcat` `{level: "W", packageOnly: true}` -> save returned `cursor` -> poll only new lines with `{cursor: "..."}`.
- **Direct ADB shell inspection/commands (`adb.run`):** `holtdroid_act` `adb.run` `{cmd: "dumpsys window windows"}` (works directly over HTTP MCP without requiring local SSH/connect; supports `pm`, `dumpsys`, `settings`, `getprop`, `wm`, `ls`, `cat`, etc.).

## Inspect & manipulate HTTP(S) traffic (MITM)
- **Check failures first:** `mitm.flows` `{failedOnly: true}` -> drill into bodies via `mitm.flow` `{id: "..."}`.
- **Enable HTTPS decryption live:** `holtdroid_act` `mitm.set` `{inspectHttps: true}` (note: if the app pins certificates, use `scripts.run` to unpin during debugging).
- **Mock or fault-inject an endpoint without touching backend servers:**
  ```json
  {
    "action": "mitm.set",
    "session": "<p>/<id>",
    "params": {
      "rules": [
        {"name": "Slow API", "enabled": true, "match": {"host": "api.example.com", "path": "/v1/bet"}, "action": "delay", "side": "response", "delayMs": 4000},
        {"name": "Force 503", "enabled": true, "match": {"path": "*/feature-flags"}, "action": "mock", "status": 503, "body": "{\"error\":\"maintenance\"}", "contentType": "application/json"}
      ]
    }
  }
  ```

## Test geo, VPN & flaky mobile networks
- **Switch exit country (GPS + timezone follow automatically):**
  `device.set` `{location: "de"}` -> verify via `device.state` and `connections.log`.
- **Simulate subway / packet loss / slow 3G:**
  `device.set` `{networkProfile: "subway"}` (or `"edge"`, `"lte"`, `"offline"`, `"full"` to reset).
- **Override DNS for staging hosts:**
  `dns.set` `{rewrites: [{"pattern": "api.example.com", "kind": "address", "addresses": ["10.0.0.5"], "ttl": 30, "enabled": true}], flush: true}`.

## Probe runtime Java/WebView behavior with Frida or JS Automation
1. Run an inline Frida hook on the live app (output appears under logcat tag `frida:<name>`):
   ```json
   {
     "action": "scripts.run",
     "session": "<p>/<id>",
     "params": {
       "name": "trace-webview",
       "kind": "frida",
       "source": "Java.perform(() => { const WV = Java.use('android.webkit.WebView'); WV.loadUrl.overload('java.lang.String').implementation = function(u) { console.log('loadUrl:', u); return this.loadUrl(u); }; });"
     }
   }
   ```
2. Or iterate on a live JS `automation` script (`onStart` + background `watch(...)` popups/modals), inspect output with `scripts.log`, and persist to the library with `scripts.save`:
   ```json
   {
     "action": "scripts.run",
     "session": "<p>/<id>",
     "params": {
       "name": "dismiss-popups",
       "kind": "automation",
       "keep": true,
       "source": "watch('perm', {scope: 'system', textAny: ['Allow', 'While using the app']}, ({ui}) => ui.tap({text: 'While using the app'}))"
     }
   }
   ```
3. Read output: `holtdroid_inspect` `logs.logcat` `{level: "I", grep: "frida:trace-webview"}` for Frida, or `holtdroid_inspect` `scripts.log` `{limit: 50}` for automation scripts & active watchers. Save polished scripts with `scripts.save` (`slug`, optional `apps: ["com.example.app"]`).

## Escalate to full `chrome-devtools-mcp` (Lighthouse / Traces)
When built-in `web.dom` + `logs.console` + `mitm.flows` aren't enough (e.g. CPU profiles or memory snapshots):
- Call `holtdroid_act` `connect.setup` `{session: "<p>/<id>", need: "devtools"}`.
- Under local `holtdroid mcp`, it starts an authenticated `--browserUrl http://127.0.0.1:<port>` relay; remotely, it prints the exact `--wsEndpoint` command using `${HOLTDROID_TOKEN}`.
