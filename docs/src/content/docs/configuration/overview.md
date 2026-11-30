---
title: Configuration files
description: How every Holtdroid service is configured, and the api's options.
sidebar:
  order: 1
---

Every service reads one YAML file passed with `--config` (the Helm chart
renders them for you). Any key can be overridden by an environment variable:
`HOLTDROID_` + the key path in upper case with `__` between levels. Matching
is case-insensitive.

```sh
HOLTDROID_SESSIONS__IDLETIMEOUT=45m
HOLTDROID_AUTH__PROVIDER=none
```

Logging is configured with flags or environment, not the file:
`--log-level` / `HOLTDROID_LOG_LEVEL` (`debug`, `info`, `warn`, `error`) and
`--log-format` / `HOLTDROID_LOG_FORMAT` (`json`, `text`).

Fields that hold credentials only accept **secret references**, never plain
values — see [Secrets](/configuration/secrets/).

Every service also reads two shared sections: `telemetry` (Prometheus
metrics on a separate port, OpenTelemetry tracing) and, in the api and the
ssh-gateway, `audit` (the audit log). Both are described in
[Monitoring and audit](/operations/monitoring/).

```yaml
telemetry:
  metrics: { listen: ":9090" }
  tracing: { enabled: true, endpoint: http://otel-collector:4318 }
audit:
  stdout: true
```

## api

```yaml
listen: ":8080" # browser-facing: UI, /api, /s/{provider}/{id}
internalListen: ":8081" # cluster-only: artifact downloads for agents
publicURL: https://android.example.com
internalURL: http://holtdroid-api-internal:8081 # how agents reach internalListen

auth:
  mode: anonymous # anonymous | password | oidc | header | none
  sessionKey: env:SESSION_KEY

sessions:
  idleTimeout: 30m
  maxTTL: 8h
  reapInterval: 30s

storage:
  type: filesystem # filesystem | s3
  filesystem:
    dir: /var/cache/holtdroid

cache:
  maxSize: 20GiB
  warm: 10

database:
  type: memory

secrets:
  openbao:
    address: https://bao.example.com
    kubernetes: { role: holtdroid }

sources:
  - name: local
    type: filesystem
    filesystem: { dir: /var/lib/holtdroid/apks }
uploads:
  enabled: true
  maxSize: 1GiB
  temporaryTTL: 168h
downloads:
  adminOnly: false
appData:
  enabled: false
recordings:
  enabled: false
pixelPerfect:
  enabled: true
adb:
  browser: true
  ownerOnly: true
providers:
  - name: emulator
    url: http://holtdroid-provider-emulator:8080
```

| Key                          | Default                 | Meaning                                                                                                                                                            |
| ---------------------------- | ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `listen`                     | `:8080`                 | Address for the UI, REST API and session proxy                                                                                                                     |
| `internalListen`             | `:8081`                 | Address for endpoints only agents use; never expose it through the ingress                                                                                         |
| `publicURL`                  | –                       | External URL of the portal, used to build DevTools WebSocket URLs                                                                                                  |
| `internalURL`                | –                       | URL agents use to reach `internalListen`                                                                                                                           |
| `auth.*`                     | `anonymous`             | See [Authentication](/configuration/authentication/)                                                                                                               |
| `secrets.openbao`            | –                       | Enables `openbao:` references, see [Secrets](/configuration/secrets/)                                                                                              |
| `sessions.idleTimeout`       | `30m`                   | Delete a session after this long without activity                                                                                                                  |
| `sessions.maxTTL`            | `8h`                    | Delete a session after this long regardless of activity                                                                                                            |
| `sessions.reapInterval`      | `30s`                   | How often the reaper runs                                                                                                                                          |
| `sessions.maxPerUser`        | `0`                     | Devices one user may run at once, 0 for no limit; per user in the `users` auth mode                                                                                |
| `storage.*`                  | filesystem              | See [Artifact storage](/configuration/storage/)                                                                                                                    |
| `cache.maxSize`              | `20GiB`                 | Least recently used APKs are evicted beyond this                                                                                                                   |
| `cache.warm`                 | `10`                    | Newest uncached APKs per listing to download and keep in the background; older ones are only parsed                                                                |
| `cache.metadata`             | the api's               | Where parsed APK metadata and icons are kept; give it an S3 prefix when `storage` is a cache volume, or every restart parses all APKs again                        |
| `database.*`                 | `memory`                | SQLite in RAM, or a file replicated to S3, see [Database](/configuration/database/)                                                                                |
| `sources[]`                  | `local`                 | Folders or S3 buckets with APKs, see [Artifact sources](/sources/overview/)                                                                                        |
| `uploads.*`                  | enabled                 | Uploads from the UI, see [Artifact sources](/sources/overview/#uploads)                                                                                            |
| `downloads.adminOnly`        | `false`                 | Only admins may download APKs, see [Downloads](/sources/overview/#downloads)                                                                                       |
| `appData.*`                  | off                     | Save app data between sessions, see [App data](/concepts/app-data/)                                                                                                |
| `recordings.*`               | off                     | Record sessions on the server, see [Recordings](/concepts/recordings/)                                                                                             |
| `pixelPerfect.*`             | on                      | Reference images for the Pixel perfect tab, see [Pixel perfect](/session-tools/pixel-perfect/)                                                                     |
| `media.*`                    | on, 5 GiB a user        | Audio, video and image files for a session's microphone and camera, see [Microphone](/concepts/microphone/)                                                        |
| `devTools.frontend`          | Google's host           | Where the portal fetches the DevTools frontend from; empty lets the session's agent serve it                                                                       |
| `devTools.storage`           | the api's               | Where crawled DevTools frontends are archived, one tar.gz per revision; give it an S3 prefix when `storage` is a cache volume, see [DevTools](/concepts/devtools/) |
| `apps.storage`               | the api's               | Where app descriptions are kept; give it an S3 prefix when `storage` is a cache volume, or a restart loses them                                                    |
| `webview.storage`            | off                     | The WebView catalog, see [WebView versions](/concepts/webview-versions/)                                                                                           |
| `webview.catalogs`           | `[]`                    | More WebView catalogs listed next to it, one per job that fills one (Google WebView)                                                                               |
| `webview.defaultPackage`     | `com.android.webview`   | The kind of WebView a launch starts on, when the catalog has builds of it; `com.google.android.webview` for Google WebView                                         |
| `map.url`                    | OpenFreeMap             | Tile server for the GPS map, proxied by the api; empty turns the map off, see [below](#gps-map)                                                                    |
| `routing.url`                | FOSSGIS Valhalla        | Valhalla server for GPS routes along roads; empty draws straight lines, see [below](#gps-map)                                                                      |
| `geoIP.country`, `geoIP.asn` | DB-IP Lite in the image | MaxMind-format databases that place servers in the Routes and DNS tabs; a missing file leaves its fields empty, see [below](#ip-geolocation)                       |
| `webdriver.enabled`          | `false`                 | The WebDriver endpoint `/wd/hub` for Selenium tests, see [below](#webdriver)                                                                                       |
| `adb.browser`                | `true`                  | ADB tools on the session page, see [ADB tools](/concepts/adb/)                                                                                                     |
| `adb.ownerOnly`              | `true`                  | Only a session's owner and admins may use its ADB tools                                                                                                            |
| `providers[]`                | `[]`                    | Device providers: unique `name` and base `url`; **Any** in the launch dialog tries them in this order                                                              |

### GPS map

The GPS panel of a session shows a map: click it or drag the marker to fake
the device's position there, or click points for it to walk, run or drive
through. The tiles come from
[OpenFreeMap](https://openfreemap.org), which needs no API key, through the
api: the browser only talks to the portal, and the tile server sees the
api's address and User-Agent, never the user's cookies.

```yaml
map:
  url: https://tiles.openfreemap.org # empty turns the map off
  style: styles/liberty # path of the MapLibre style under url
  darkStyle: styles/dark # for the portal's dark theme; defaults to style
```

Any server that keeps a MapLibre style, its TileJSON, tiles, sprites and
glyphs under one base URL works, a self-hosted one included: the api rewrites
`map.url` in JSON responses to its own proxy path. The api needs outbound
HTTPS to it; nothing is stored, browsers cache the tiles.

GPS routes along roads come from a [Valhalla](https://github.com/valhalla/valhalla)
server, through the api as well: by default the public FOSSGIS one, free
and keyless under fair use. Walking and running use its `pedestrian`
profile, driving `auto`; a route takes up to 18 clicked points.

```yaml
routing:
  url: https://valhalla1.openstreetmap.de # empty: straight lines only
```

A self-hosted Valhalla works the same; run your own if many people plan
long routes, since the public server limits the rate and the distance.

### IP geolocation

The [Routes](/session-tools/routes/) and DNS tabs show the country and
network of each server. The api looks them up in two MaxMind-format
databases, which the image ships: this month's
[DB-IP Lite](https://db-ip.com/db/lite.php) country and ASN databases
(CC BY 4.0), taken when the image was built.

```yaml
geoIP:
  country: /usr/share/holtdroid/geoip/dbip-country-lite.mmdb
  asn: /usr/share/holtdroid/geoip/dbip-asn-lite.mmdb
```

Point them at other files to use newer databases or MaxMind's GeoLite2
(`GeoLite2-Country.mmdb`, `GeoLite2-ASN.mmdb`), for example from a volume
that `geoipupdate` refreshes; the api reads them at start. A file that
isn't there leaves its fields empty, which is what `holtdroid dev` gets
unless you download them. Lookups stay inside the api; no address is sent
anywhere.

### WebDriver

Selenium and Selenide suites can run on Holtdroid devices through a W3C
WebDriver endpoint, the way they use Selenoid, Moon or BrowserStack. Each
WebDriver session launches a device with a Chromium build and drives its
Chrome through chromedriver inside the session; quitting the driver stops
the device. It needs the `users` sign-in mode: tests authenticate with an
[access token](/configuration/authentication/#access-tokens) that has the
`webdriver` scope.

```yaml
webdriver:
  enabled: true
  startTimeout: 5m # how long a new session may wait for a slot and the device
  chromeSource: chromium # the source with Chromium builds, picked by their milestone and channel tags
  webviewSource: github # the source with Holtdroid WebView releases for target webview
  # chromedriver: a JSON index in Chrome for Testing's
  # latest-versions-per-milestone-with-downloads format, Google's by default
```

```java
var caps = new ChromeOptions();
caps.setCapability("holtdroid:options", Map.of("build", "stable", "location", "lv"));
var driver = RemoteWebDriver.builder()
    .oneOf(caps)
    .address("https://android.example.com/wd/hub")
    .config(ClientConfig.defaultConfig()
        .authenticateAs(new UsernameAndPassword("ci", System.getenv("HOLTDROID_TOKEN")))
        .readTimeout(Duration.ofMinutes(5)))
    .build();
```

`holtdroid:options.target` says what the test drives:

| `target`           | What starts                                                                                                                                                                                                                                                 |
| ------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `chrome` (default) | A Chromium build; the test drives the browser                                                                                                                                                                                                               |
| `webview`          | [Holtdroid WebView](/tools/webview/) opens `url` with a `preset` and `webviewSettings` (the settings of its [adb control](/tools/webview/#control-from-adb)); the test drives that WebView. `webview` picks the WebView build, as at launch                 |
| `app`              | Any app given by `source` and `artifact`; the test drives its WebView, and `process` names the process when it isn't the main one. The app must show a WebView page within a minute; `url` opens a deep link in it for apps that start with a native screen |

For `chrome`, `holtdroid:options` takes `build` (a milestone such as `158`, a channel tag
such as `stable` or `beta`, or `latest`; `stable` by default), or a
`source` and `artifact` of your own, and the launch choices `provider`,
`android`, `screen`, `location`, `darkMode`, `record` and `queue` (`true`
by default: wait for a free slot within `startTimeout`). The response's
`holtdroid:session.url` opens the session page with the live screen.

Selenium DevTools work as with a local Chrome
(`((HasDevTools) new Augmenter().augment(driver)).getDevTools()`): the
response carries `se:cdp`, a link to the browser's DevTools signed for that
session, so Selenium connects to it without the token. It needs
`auth.sessionKey`.

The device's network and settings can be set before the first page loads,
with the same `holtdroid:options`: `network` (a network profile such as
`lte-good` or the `subway` scenario), `region` (`{region, server?,
backends?}`), `device` (any device setting, such as `{"darkMode": true,
"timeZone": "Europe/Riga"}`) and `dns` (`{"ttlMode": "keep", "rewrites":
[…]}`, as on the [DNS tab](/session-tools/dns/)). `name` labels the test:
it is written to the audit log and pinned as the first marker of the
session's recording.

During a test, plain JSON calls under the session reach the device, with
the same token:

| Call                                        | What                                                                                                                  |
| ------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| `GET network`                               | VPN location, external IP and country                                                                                 |
| `PUT network/location` `{"location": "pl"}` | Switch the VPN location                                                                                               |
| `GET`, `PATCH device`                       | Device settings; `{"networkProfile": "subway"}` emulates a bad network, `"full"` turns it off                         |
| `GET`, `PUT dns`, `POST dns/flush`          | DNS rewrites and TTL, clearing Android's DNS cache                                                                    |
| `GET dns/log?after=…`                       | DNS queries newer than a cursor; the answer's `last` is the next cursor                                               |
| `GET connections?since=…`                   | The device's connections (host, address, port, VPN location, CDN edge, bytes) since a time, with where each server is |
| `GET screenshot`, `GET ui`                  | The whole screen as PNG, the native views on it                                                                       |
| `GET`, `POST clipboard`                     | The device's clipboard                                                                                                |
| `POST markers` `{"label": "…"}`             | A marker on the session's recording                                                                                   |

```sh
S=https://android.example.com/wd/hub/session/$SESSION_ID/holtdroid
curl -u "ci:$HOLTDROID_TOKEN" -X PUT -d '{"location":"pl"}' $S/network/location
curl -u "ci:$HOLTDROID_TOKEN" "$S/dns/log?after=0"
curl -u "ci:$HOLTDROID_TOKEN" "$S/connections?since=2026-12-01T10:00:00Z"
```

DNS and connections need the session's VPN sidecar.

The api downloads chromedriver for each Chromium milestone once, from
[Chrome for Testing](https://googlechromelabs.github.io/chrome-for-testing/),
and keeps it in its storage; agents fetch it from the api. Point
`webdriver.chromedriver` at a mirror of that index where the api has no
internet access.
