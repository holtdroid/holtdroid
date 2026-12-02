# Interactive Android, Device Controls, Recordings & Bridges

Use this workflow when launching builds, driving Android UI interactively, changing VPN/network conditions, recording bug repros, or wiring local `adb` / reverse ports.

## 1. Pick builds & launch capabilities cleanly

1. Search APKs or grouped apps:
   ```json
   {"action": "builds.list", "params": {"query": "chrome", "limit": 10}}
   ```
   Or inspect grouped packages: `{"action": "apps.list", "params": {"query": "..."}}`.
2. Inspect available providers, free slots, Android versions, screen presets, and VPN exit countries:
   ```json
   {"action": "providers.list"}
   ```
3. Launch (using `wait: true` so the device boots and installs cleanly):
   ```json
   {
     "action": "sessions.launch",
     "params": {
       "build": "local/app.apk",
       "location": "pl",
       "webview": "stable",
       "inspectHttps": true,
       "record": true,
       "wait": true
     }
   }
   ```
   - `webview`: accepts `"stable"`, `"beta"`, or an explicit WebView milestone/APK ID from `discover {action: "sessions.launch"}`.
   - **Mandatory live view:** immediately open the returned `watchUrl` (`/watch/<token>`) in your built-in browser/preview panel (~420x860 window; no portal login needed).

## 2. Navigate native UI cleanly in batches

1. Inspect the active UI hierarchy instead of guessing coordinates:
   ```json
   {"action": "ui.tree", "session": "<p>/<id>", "params": {"find": "Sign in"}}
   ```
2. Chain taps, inputs, waits, and visual verification in one `ui.run` call (`ui.run` automatically raises total `timeoutMs` above step waits when omitted):
   ```json
   {
     "action": "ui.run",
     "session": "<p>/<id>",
     "params": {
       "observe": "diff",
       "shot": true,
       "steps": [
         {"tap": {"text": "Email"}},
         {"type": "qa@example.com"},
         {"tap": {"id": "com.example.app:id/next_btn"}},
         {"wait": {"text": "Home", "timeoutMs": 15000}}
       ]
     }
   }
   ```
3. Only call `ui.shot` directly on non-accessibility surfaces (Unity/Flutter/OpenGL). Scale pixel coordinates by the returned `scale` factor if tapping raw pixels.

## 3. Environment, device state & direct ADB

- **Switch VPN exit country (GPS + timezone follow automatically):**
  `holtdroid_act` `device.set` `{session: "<p>/<id>", location: "de"}`
- **Hardware keys, dark mode, rotation, locale, clipboard:**
  `device.set` `{darkMode: true, locale: "uk-UA", clipboard: "otp-code", action: "back"}`
- **Direct ADB shell diagnostics (blocked dangerous commands like reboot are refused):**
  `adb.run` `{cmd: "dumpsys window windows | grep mCurrentFocus"}` or `{cmd: "pm list packages -3"}`
- **Re-install updated APK without losing session or data:**
  `sessions.install` `{source: "uploads", artifactId: "...", keepData: true}`
- **Clean up when done:**
  Always call `sessions.stop` so the slot returns to the pool.

## 4. Recordings & markers

- Pin timeline markers before/after key actions:
  `recording.mark` `{op: "mark", label: "Checkout error dialog", icon: "bug"}`
- Fetch shareable public recording URL (with exact `#t=...&marker=...` links):
  `recording.get` `{share: true}`

## 5. Local workstation bridge (`holtdroid mcp`)

When connected via the local bridge (`~/.cache/holtdroid/holtdroid mcp`):
- Attach local `adb`: `connect.setup` `{session: "<p>/<id>", need: "adb"}`
- Expose local dev server port (`localhost:3000` -> device `localhost:3000`):
  `connect.setup` `{session: "<p>/<id>", need: "ports", publish: [3000]}`
