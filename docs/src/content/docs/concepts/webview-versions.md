---
title: WebView versions
description: Start a virtual device with a chosen Chromium or Google WebView instead of the one built into Android.
sidebar:
  order: 3
---

Many WebView bugs depend on the WebView version, not on the Android version.
Each virtual device comes with the WebView built into its Android image:
Chromium 125 on Android 11 up to 128 on Android 15. With a WebView catalog,
the launch dialog offers other versions too. The agent installs the chosen
build over the built-in WebView before the app starts, so every app on the
device, including yours, uses it.

## Choosing a version

On a virtual device, the launch dialog has a **WebView** section under the
screen. Its cards are the kinds of WebView:

- **Built-in**, the WebView shipped with the Android image;
- **Chromium WebView** (`com.android.webview`), the open-source builds;
- with a Google WebView catalog, **Chrome WebView**
  (`com.google.android.webview`), with the proprietary codecs (H.264, AAC).

Picking a kind selects its newest Stable build and lists its versions below
the cards, newest first: one row per build with its version, the release
channels it is on today (Stable, Beta, Dev, Canary), its release date and
size. The four newest are shown; the rest open with **N older versions**. The
preview column on the right repeats the chosen version.

The launch dialog preselects the newest Stable build of the default kind,
`webview.defaultPackage` (Chromium WebView unless configured), and restores
nothing. When that kind has no build for the chosen Android version, it takes
the other kinds. Quick launch uses the version you last launched with, or the
same default. Built-in is never remembered: picking it applies to that launch only.

`webview.builtIn: false` takes **Built-in** out of the dialog, so every
virtual device starts on a catalog build: the default one, unless you pick
another. A launch through the API or MCP without `webview` gets the newest
Stable build that installs there; a provider that takes no builds, like
physical phones, keeps its own. When a single kind of WebView is left, the
dialog shows no cards, only that kind's name over its versions.

Only builds that work on the chosen Android version are shown. Chromium 149
and later need Android 14 or 15. On Android 11, 12 and 13 they abort as
soon as an app creates a WebView, so there the newest choice is Chromium
145 (148 with `extra: [148]`). The choice
is remembered per provider and reused by quick launch, except Built-in. While the session
starts, the progress shows "Installing WebView …", which adds a few seconds.
The session header then shows the installed version. To compare versions,
start one session per version.

The Device row still shows the WebView provider and can switch it during a
session. Uninstalling the update with `pm uninstall com.android.webview`
(over ADB, or in the Terminal tab where it is offered) brings back the
built-in WebView.

## Prebuilt releases

The [chromium-builds](https://github.com/holtdroid/chromium-builds) releases
go back to Chromium 83, with proprietary codecs, for x86_64 and arm64.
[holtdroid-chromium-builds-sync](/sources/chromium/#prebuilt-releases) fills
the catalog from them. The launch dialog offers only the builds an Android
version accepts as its WebView, which depends on the build's `targetSdk`:

| `targetSdk`   | Works on          |
| ------------- | ----------------- |
| 33 and higher | every version     |
| 31 and 32     | Android 11 and 12 |
| 30 and lower  | none, not listed  |

## Where the snapshot builds come from

The builds are Chromium's own snapshot builds of Android System WebView for
x86_64, published in the public `chromium-browser-snapshots` bucket. They
are `com.android.webview`, signed with Chromium's public debug key. The
[holtdroid-redroid](https://github.com/holtdroid/holtdroid-redroid) images
re-sign the built-in WebView with the same key. Without that, Android would
refuse to install a snapshot as an update of the built-in WebView.

For each milestone, the catalog holds the snapshot closest before that
milestone's last Canary release. Compared with what users get from the Play
Store:

- it is a main-branch build, so fixes merged into the release branch later
  are missing;
- it has no Google-only parts such as Safe Browsing;
- it carries the same Blink, V8 and WebView code, which is what page
  behaviour depends on.

Snapshots for x86_64 go back to Chromium 129, so older versions are only
available as the built-in WebView of some Android image.

DevTools work as usual. Snapshot builds don't report which DevTools frontend
fits them, so the catalog records the commit of that milestone's Canary
release and the agent serves that frontend.

## Google WebView

Chromium's snapshots are built without proprietary codecs: H.264, AAC and
HEVC in `<video>` and Media Source Extensions don't play in them. The
WebView built into the Android images does play them, and so does Google's
Android System WebView, `com.google.android.webview`, which a second
catalog can hold: the APKs of Google WebView from APKMirror, with the same
tags as the Chromium catalog plus `package` and `abis`.

A Google WebView build doesn't replace the built-in one. The agent installs
it next to `com.android.webview` and makes it the device's WebView with
`cmd webviewupdate set-webview-implementation`. Android accepts it because
the [holtdroid-redroid](https://github.com/holtdroid/holtdroid-redroid)
images list it as a WebView provider (not a default one, so a session
without a choice keeps the built-in WebView). Uninstalling
`com.google.android.webview` brings the built-in one back.

### On phones

A phone's Android takes only WebViews signed by Google, so the launch
dialog offers phones only Google WebView builds for their processor
(`arm64-v8a`), never Chromium snapshots. The agent installs the build as an
update of the phone's own `com.google.android.webview`, which works only for
a version newer than the phone's: a failed install fails the session. When
the phone is cleaned (before a session and after it ends) every system
WebView with an update installed over it goes back to its factory version,
including an update the Play Store installed. Quick launch keeps a phone's
built-in WebView unless one was picked for it before.

Fill it with a job of your own that writes APKs and sidecars to a prefix of
its own (each job prunes its prefix), and list that prefix under
`webview.catalogs`:

```yaml
# holtdroid chart, config:
webview:
  storage: { type: s3, s3: { …, prefix: webview } }
  catalogs:
    - { type: s3, s3: { …, prefix: apkmirror/google-inc/android-system-webview } }
```

A build's sidecar needs the tags `version` and `milestone`, `package:
com.google.android.webview`, `minSdk` or `requiresSdk` for the Android
versions it runs on, and `abis` (comma-separated, e.g.
`arm64-v8a,armeabi-v7a`). A device is offered only builds whose `abis` it
runs natively; WebView crashes under ARM translation. Without `abis` a build
is offered everywhere. Android 15 and later refuse to install a WebView with
only 32-bit libraries, so a build whose `abis` has no 64-bit ABI is offered
up to Android 14. ARM builds for phones go to a prefix of their own,
listed as one more catalog.

## Filling the catalog

The catalog is a folder or S3 prefix written by
[holtdroid-webview-sync](https://github.com/holtdroid/holtdroid-sync/blob/main/docs/webview.md)
(`job: webview` in the chart `deploy/helm/holtdroid-sync`). It reads
[Chromium Dash](https://chromiumdash.appspot.com) and keeps:

- the milestones on the Stable, Beta, Dev and Canary channels now;
- the newest `milestones.latest` (6);
- every milestone divisible by `milestones.every` (5);
- any `milestones.extra`.

From each snapshot zip (about 500 MB) it downloads only the WebView APK,
using HTTP range requests. Each build takes about 420 MB in storage, about
4.5 GB with the defaults. Builds of milestones that drop out of the
selection are deleted.

```yaml
# holtdroid-sync chart
job: webview
existingSecret: holtdroid-webview-sync
config:
  milestones: { latest: 6, every: 5 }
  target:
    type: s3
    s3:
      endpoint: https://s3.example.com
      bucket: holtdroid
      prefix: webview
      accessKey: env:S3_ACCESS_KEY
      secretKey: env:S3_SECRET_KEY
```

Then point the api at the same place:

```yaml
# holtdroid chart, config:
webview:
  storage:
    type: s3
    s3:
      endpoint: https://s3.example.com
      bucket: holtdroid
      prefix: webview
      accessKey: env:S3_ACCESS_KEY
      secretKey: env:S3_SECRET_KEY
```

The catalog is not an APK source: its builds don't appear in the build list.
The api lists them from their sidecars alone and streams the chosen one to
the session's agent over its internal port, without putting it in the APK
cache.

## Limits

- Phones take only Google WebView builds for ARM, newer than their own
  WebView. Chromium snapshots are virtual devices only.
- Chromium builds have no proprietary codecs; Google WebView builds do.
- Snapshot builds: x86_64 from Chromium 129 on; earlier versions only as a built-in
  WebView.
- Chromium 149 and later only on Android 14 and 15. The sync job's
  `requirements` rules record this as `requiresSdk` in the catalog, and the
  api refuses a build the chosen Android version can't run.
- A WebView that fails to install fails the session, and the reason says
  why.
