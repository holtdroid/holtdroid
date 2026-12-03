# JS Automation Scripts, Background Watchers & Script Library

Use this guide when writing reusable scripts (`automation`, `frida`, `mitm`, `dns`), iterating on them inside a live session via MCP, and saving them with stable `slug`s and `apps` bindings.

## 1. Script library organization (`slug` & `apps`)

- **`slug`**: unique kebab-case identifier (`^[a-z0-9]+(?:-[a-z0-9]+)*$`, e.g. `auto-login`, `dismiss-popups`). Always pass `slug` in `sessions.launch`, WebDriver `holtdroid:options.scripts`, and `scripts.run` instead of opaque hex IDs.
- **`apps`**: optional array of Android package names (`["com.example.app"]`). Leave empty (`[]`) so the script works across all apps; bind specific packages so irrelevant scripts don't clutter other apps.
- **Combining kinds:** pass multiple entries in `sessions.launch` `scripts[]` — applied in order: `dns` -> `mitm` (turns HTTPS decryption on) -> `frida` hooks -> `automation` (`watch()` + `onStart`).

## 2. Writing `kind: "automation"` JavaScript

Automation scripts execute inside the session agent (`goja`) and work on **every provider** (virtual devices and physical phones, without Frida or root).

### Global / Context API (`{ ui, web, app, device, mitm, params, log, sleep }`)

- `ui`: `tree(find?)`, `exists(target)`, `wait(target, timeoutMs?)`, `tap(target)`, `long(target)`, `dismissIf(target)`, `type(target, text, submit?)`, `key(name)`, `swipe({x1,y1,x2,y2,durationMs?})`
- `web`: `targets()`, `find(query, opts?)`, `text(opts?)`, `exists(sel)`, `click(target)`, `tap(target)`, `fill(target, val)`, `select(target, val)`, `key(name)`, `type(text)`, `navigate(url)`, `wait(opts)`, `eval(js)`
- `app`: `restart()`, `clearWebView()`, `open(uri)`, `info()`
- `device`: `back()`, `home()`, `press(name)`, `sleep(ms)`, `location(id)`, `networkProfile(name)`, `clipboard(text?)`
- `mitm`: `flows({url?, host?, path?, method?, status?, contentType?, since?, sinceTime?, limit?, wait?})`: the proxy's finished flows without bodies, each with `seq` and `wallEnd`; `since: <seq>` plus `wait: <ms>` waits for the first matching flow after an action
- `params`: values typed per script definition (`params.EMAIL`)
- `log(...args)` & `sleep(ms)`: streamed directly to the live **Scripts -> Automation** log and `scripts.log`.

### Example A — Auto-login at app startup (`onStart`)

```js
export function onStart({ ui, web, params, log }) {
  log("auto-login start for " + params.EMAIL)
  ui.dismissIf({ text: "Skip" })

  if (ui.exists({ text: "Sign in" })) {
    ui.tap({ text: "Sign in" })
    ui.wait({ id: "com.example.app:id/email" }, 10000)
    ui.type({ id: "com.example.app:id/email" }, params.EMAIL)
    ui.type({ id: "com.example.app:id/password" }, params.PASSWORD, true)
    ui.wait({ text: "Home", timeoutMs: 15000 })
    return
  }

  if (web.targets().length > 0 && web.exists("input[name='email']")) {
    web.fill("input[name='email']", params.EMAIL)
    web.fill("input[name='password']", params.PASSWORD)
    web.click("button[type='submit']")
  }
}
```

### Example B — Persistent background watchers (`watch`)

Watchers poll every ~900 ms across `"system"`, `"native"`, or `"web"` scopes and yield automatically while `ui.run` / mutating `web.run` actions execute:

```js
watch(
  "os-permissions",
  { scope: "system", textAny: ["While using the app", "Allow notifications", "Allow"], cooldownMs: 1500 },
  ({ ui, log }) => {
    ui.dismissIf({ text: "While using the app" }) ||
      ui.dismissIf({ text: "Allow notifications" }) ||
      ui.dismissIf({ text: "Allow" })
    log("closed permission popup")
  },
)

watch(
  "web-cookie-banner",
  { scope: "web", selector: ".cookie-banner button.accept", cooldownMs: 3000 },
  ({ web, log }) => {
    web.click(".cookie-banner button.accept")
    log("accepted WebView cookies")
  },
)
```

## 3. Live development loop over MCP

1. **Discover existing scripts for the app:**
   ```json
   {"action": "scripts.list", "params": {"package": "com.example.app"}}
   ```
   (Or read one: `scripts.get {slug: "auto-login"}`.)
2. **Test inline or saved scripts in the running session:**
   ```json
   {
     "action": "scripts.run",
     "session": "<p>/<id>",
     "params": {
       "name": "auto-login",
       "kind": "automation",
       "keep": true,
       "params": {"EMAIL": "qa@example.com", "PASSWORD": "secret"},
       "source": "function onStart({ ui, params, log }) { log(params.EMAIL); }"
     }
   }
   ```
   Pass `restart: true` to test cold startup, `op: "pause-watchers"` / `"resume-watchers"` while inspecting UI manually, `op: "state"` to see loaded scripts/watchers, or `op: "clear"` to reset.
3. **Inspect live logs & watcher fires:**
   ```json
   {"action": "scripts.log", "session": "<p>/<id>", "params": {"limit": 50}}
   ```
4. **Save or update the tested script in the library:**
   ```json
   {
     "action": "scripts.save",
     "params": {
       "slug": "auto-login",
       "name": "Auto Login",
       "kind": "automation",
       "apps": ["com.example.app"],
       "params": [
         {"name": "EMAIL", "type": "string", "required": true},
         {"name": "PASSWORD", "type": "string", "required": true}
       ],
       "source": "function onStart({ ui, params }) { /* ... */ }"
     }
   }
   ```
   Use `scripts.delete {slug: "auto-login"}` when cleaning up experimental scripts.
