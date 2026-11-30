---
title: Frida scripts
description: Keep Frida hooks in the portal, with parameters filled in at launch, and load them into the app from its very start.
sidebar:
  order: 5
---

A Frida script hooks the app from inside its own process: point a WebView at
a test host, switch a feature flag, log a call. Holtdroid keeps such scripts
in a library and loads the ones you pick into the app before it starts, the
same moment as

```sh
frida -U -f com.example.app -l game_url.js
```

Holtdroid already starts apps under Frida to turn on WebView debugging, so
your scripts run next to its own script, every time the app starts in the
session (also after **Restart**). The APK is never modified.

## The library

**Scripts** in the dock lists two kinds:

- **Mine**: personal scripts, seen and run only by you.
- **Everyone's**: global scripts that everybody can run; only admins create
  and edit them. **Copy to mine** makes a personal copy to change.

A script has a name, a description, its parameters and its code. The editor
highlights JavaScript, completes `Java`, Frida's globals and your parameters,
and saves with <kbd>⌘S</kbd> / <kbd>Ctrl S</kbd>. A new script starts from a
working example.

## Parameters

Values that change between runs (a URL, a flag, a user id) are parameters
instead of constants in the code. Declare each under **Parameters** and read
it as `params.NAME`:

| Field    | Meaning                                                               |
| -------- | --------------------------------------------------------------------- |
| Name     | How the code reads it: `params.MY_URL`; letters, digits, `_` and `$`  |
| Label    | What the launch dialog shows instead of the name                      |
| Type     | Text, number or on/off; the code gets a string, a number or a boolean |
| Default  | Used when a launch gives no value                                     |
| Required | A launch without a value (and without a default) is refused           |

A script written for the `frida` CLI needs one change: its constant becomes a
parameter.

```js
Java.perform(function () {
  var WebView = Java.use("android.webkit.WebView")

  WebView.setWebContentsDebuggingEnabled(true)

  WebView.loadUrl.overload("java.lang.String", "java.util.Map").implementation = function (url, headers) {
    console.log("[loadUrl] " + url + "  ->  " + params.MY_URL)
    return this.loadUrl(params.MY_URL, headers)
  }
})
```

with a required text parameter `MY_URL`.

## Running scripts

**From the launch dialog.** On devices that load scripts (virtual devices),
the dialog has a **Frida scripts** section: tick the scripts and fill in
their parameters. Launch stays disabled until every required value is there.
The dialog remembers your choice and values per app in your browser.

**From the API.** `POST /api/v1/sessions` takes the same choice as a list,
with saved scripts by id or inline code:

```json
{
  "source": "uploads",
  "artifactId": "…",
  "scripts": [
    { "id": "3f9a…", "params": { "MY_URL": "https://test.example/game" } },
    { "name": "trace", "source": "console.log('started in', Process.id)" }
  ]
}
```

**From WebDriver tests.** The same list goes into `holtdroid:options.scripts`
(see [WebDriver](/tools/webdriver/)):

```java
caps.setCapability("holtdroid:options", Map.of(
    "target", "app",
    "source", "uploads",
    "artifact", artifactId,
    "scripts", List.of(Map.of("id", scriptId, "params", Map.of("MY_URL", testUrl)))));
```

The editor's **From tests** box shows the JSON for the script you have open.
Values may be strings or JSON numbers and booleans; Holtdroid converts them to
the parameter's type. An unknown parameter name, a missing required value or
a value of the wrong type fails the launch with 422 and says which.

## Output and errors

`console.log`, `console.warn` and `console.error` go to logcat with the tag
`frida:<script name>`, so they show in the [Logcat](/session-tools/logcat/)
tab and in [recordings](/concepts/recordings/). A script that throws is
logged there as an error, and the app keeps running without it. Scripts run
in order after Holtdroid's own script, sharing its Java bridge (two bridges
in one process crash the app), each in a function of its own: top-level
`var`s don't leak from one script into another.

`Java` is the [frida-java-bridge](https://github.com/frida/frida-java-bridge)
of Holtdroid's own script; `Interceptor`, `Module`, `Memory` and the
rest of Frida's JavaScript API are there as usual.

## Where it works

Scripts need a device that Holtdroid starts under Frida: virtual devices
(`provider-emulator`). Phones don't take them yet, and the launch dialog
hides the section there. A launch with scripts goes only to providers that
load them.

Editing a script changes it for the next launches; running sessions keep the
code they started with.

## Configuration

```yaml
scripts:
  enabled: true # default; false turns off the library and the launch option
  # storage: where scripts are kept, the api's storage when unset
  # storage: { type: s3, s3: { endpoint: …, bucket: …, prefix: scripts, … } }
```

Scripts are small JSON files: `global/<id>.json`, `users/<hash>/<id>.json`,
and the list each launch resolved in `launch/<id>.json`, removed after a
week. Give them a storage of their own when the api's storage is a cache
volume, or a restart loses them. Creating, editing and deleting a script are
[audit events](/operations/monitoring/#audit-log), and a launch's
`session.launch` event lists the scripts it loaded.
