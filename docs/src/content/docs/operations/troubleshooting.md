---
title: Troubleshooting
description: Problems and fixes for Holtdroid hosts, devices, builds, sign-in, the connect client, storage, DevTools, VPN and monitoring.
sidebar:
  order: 3
---

Each entry is the symptom you see, why it happens and what to do. Logs are the first stop:

```sh
docker compose logs --tail=100 api provider-docker            # Docker Compose
kubectl -n holtdroid logs deploy/holtdroid-api --tail=100       # Kubernetes
```

## Host and installation

### `no binder character device in /proc/devices`

A launch fails with `no binder character device in /proc/devices: the kernel needs CONFIG_ANDROID_BINDERFS`. The
Docker host's kernel has no binder driver loaded.

```sh
grep -w binder /proc/devices || sudo modprobe binder_linux
```

- `modprobe` can't find the module: install your distribution's extra modules (Ubuntu and Debian:
  `sudo apt install linux-modules-extra-$(uname -r)`) or a kernel that has binder; see
  [Requirements](/start/requirements/#binder).
- The module loads but `/proc/devices` still has no `binder` line: mount binderfs once, which registers the device:

  ```sh
  sudo mkdir -p /dev/binderfs
  sudo mount -t binder binder /dev/binderfs
  ```

### Binder is gone after a reboot

The module was loaded by hand and nothing loads it at boot. Add it to `modules-load.d`:

```sh
echo binder_linux | sudo tee /etc/modules-load.d/holtdroid.conf
```

After a kernel update on Ubuntu or Debian, the extra modules have to exist for the new kernel too: run
`sudo apt install linux-modules-extra-$(uname -r)` again after booting into it.

### Devices never start in Docker Desktop, OrbStack or Colima

Their VMs run kernels without binder, so every launch ends with the binder error above. Nothing in Holtdroid can work
around that. On a Mac use the [Lima VM](/start/get-started/); on Windows run Holtdroid on a Linux machine or VM.

### `limactl start` fails or hangs

- `binderfs available in /proc/devices` never succeeds: installing `linux-modules-extra` inside the VM failed, usually
  without network access. Read the VM's provisioning log:

  ```sh
  limactl shell holtdroid sudo tail -n 50 /var/log/cloud-init-output.log
  ```

  Fix the network, then `limactl stop holtdroid && limactl start holtdroid`.

- Lima says the template needs a newer version: the template requires Lima 2.0 or later. `brew upgrade lima`.
- Anything else: Lima's own log is `~/.lima/holtdroid/ha.stderr.log`.

### `docker` talks to the wrong engine on macOS

`Cannot connect to the Docker daemon`, or containers show up in Docker Desktop instead of the VM: `DOCKER_HOST` isn't
set in this terminal.

```sh
export DOCKER_HOST="unix://$HOME/.lima/holtdroid/sock/docker.sock"
docker info --format '{{.Name}}'
```

Add the `export` to `~/.zshrc`. Don't run the VM under Rosetta: `x86_64` Frida fails there.

### Port 8080 is already in use

`docker compose up` fails with `port is already allocated` or `address already in use`. Find what holds it:

```sh
sudo ss -ltnp | grep ':8080'      # Linux
lsof -nP -iTCP:8080 -sTCP:LISTEN  # macOS
```

Or publish the portal on another port in `compose.yaml` (`"9000:8080"`) and open `http://localhost:9000`.

### The first launch takes minutes

The first launch of an Android version pulls its image (about 1 GB, twice that unpacked) and the session image; the
session shows `Pulling image …` meanwhile. Later launches start in seconds. Pull ahead of time on Docker:

```sh
docker pull ghcr.io/holtdroid/holtdroid-redroid:15
docker pull ghcr.io/holtdroid/holtdroid-session:main
```

On Kubernetes keep the pre-pull DaemonSet on (`providers.emulator.prepull.enabled`).

## Devices

### Session stuck in `provisioning`

- `kubectl -n holtdroid describe pod <session>`: usually the redroid image is
  still being pulled (about 1.5 GB) or no node matches `nodeSelector`/
  `tolerations` with a free slot.
- Enable the pre-pull DaemonSet to avoid the pull on first use.

### Session fails in `booting`

- `CreateContainerError: … path escapes from parent`: the cluster doesn't
  honour `supplementalGroupsPolicy: Strict` (Kubernetes 1.31+, containerd
  2.x).
- Android never boots: the node's kernel needs binder
  (`CONFIG_ANDROID_BINDERFS`). The `android` container's log is Android's
  own (`kubectl -n holtdroid logs <session> -c android`); Android also
  writes to the node's kernel log.
- No screen, or a black one: on hosts without a Mesa GPU at `redroid.gpu`
  (`/dev/dri/renderD128`), set `redroid.gpu: ""` to use software rendering
  (`provider-docker` falls back to `guest` mode automatically).
- The agent's log: `kubectl -n holtdroid logs <session> -c agent` (or
  `docker logs holtdroid-session-<id>-agent` on Docker).
- Android 11 on `arm64`: `holtdroid-redroid` publishes `linux/amd64` and
  `linux/arm64` for Android 12–16, while Android 11 is `linux/amd64` only
  (AOSP 11's audio HAL is 32-bit ARM only).

### Session waits with “Join the queue”

Every slot is busy, offline or held for maintenance; the launch button says **Join the queue**. The launch starts when a
slot frees up, first come first served, as long as the launch page stays open.

- Admins see each slot's state on the **Inventory** page.
- Raise the number of devices: `slots` for [Docker](/configuration/docker/) (2 in `compose.yaml`), `slotsPerNode` or
  `slots` for the [emulator provider](/configuration/emulator/). Each device needs about a core and 1.5 GB of memory.
- Idle devices free their slot after `sessions.idleTimeout` (30 minutes).
- The line lives in the api's memory: an api restart drops everybody's place.

### “You already run as many devices as you may; stop one first”

That user hit `sessions.maxPerUser`, or in the `users` mode their role's or their own `maxSessions`. Stop a device or
raise the limit.

### Launch dialog says “Doesn't run this build”

The build only has native code for a processor the device can't run, such as an `x86_64`-only APK on an `arm64` host.
See [Install fails with `INSTALL_FAILED_NO_MATCHING_ABIS`](#install-fails-with-install_failed_no_matching_abis).

### Install fails with `INSTALL_FAILED_NO_MATCHING_ABIS`

- On **`x86_64`** hosts, redroid runs `x86_64`/`x86` natively and translates
  `arm64-v8a` via `libndk_translation`; 32-bit ARM (`armeabi-v7a` without
  `arm64-v8a`) is not translated on Android 12–16.
- On **`arm64`** hosts (including Apple Silicon), redroid uses `_64only` images
  and runs `arm64-v8a` natively; `x86_64`-only and `armeabi-v7a`-only APKs
  cannot be installed.

Ask for a build that includes `arm64-v8a` (or `x86_64` on `x86_64` hosts).

### App installs but crashes immediately

- ARM-only native libraries run through Android's ARM translation layer;
  a few libraries (heavy NEON assembly, JIT engines, some DRM) don't work
  under it. `adb logcat` from your [connected computer](/concepts/ssh/)
  shows `libndk_translation` in the crash's backtrace. When the same
  version is also listed as an `x86_64` build, Holtdroid launches that one
  on `x86_64` emulators instead, whichever APK you picked.
- The app may detect root, an emulator or Frida and exit. The agent log shows
  the Frida spawn and the app's exit. Holtdroid never repackages an APK, so
  such apps need a build without the checks.

## Builds and WebViews

### Chromium doesn't show up on the Apps page

- The sync job is still copying: the first pass downloads the builds one after another. Watch it:

  ```sh
  docker compose logs -f sync-chromium
  ```

- The job keeps only `CHROMIUM_ARCHES`. A host of the other architecture can't run those builds.
- The `chromium` source rereads its folder every minute (`pollInterval: 1m`); give it a moment after the job writes.
- A Chromium version is listed but some Android versions are greyed out: Chromium 149 and newer need Android 14+, 157
  and newer need Android 15+. Add a newer Android version under `redroid.images`.

### The WebView picker only offers Built-in

- No WebView catalog is configured: `webview.storage` is empty. `compose.yaml` points it at the Chromium sync job's
  `webview/` folder; see [WebView versions](/concepts/webview-versions/).
- The catalog is empty because the sync job hasn't finished, or only has builds for the other architecture.
- The chosen Android version is too old for the newer builds, or (phones) the build isn't a Google-signed WebView. The
  dialog only offers what the device can run.

## Portal access and sign-in

### “This browser can't decode the screen stream (WebCodecs is missing)”

Usually the portal was opened over plain HTTP from another machine (`http://192.168.1.20:8080`). Browsers only offer
WebCodecs on secure origins: `https://…` or `http://localhost`. Put the portal behind HTTPS, see
[Exposing the portal](/operations/exposing/). If it happens on HTTPS too, the browser is too old.

### Signed out after every restart

The api logs `auth.sessionKey is not set: using a random key, sign-ins won't survive restarts or work across replicas`.
Set a fixed key:

```sh
openssl rand -base64 48
```

and reference it as `auth.sessionKey: env:SESSION_KEY`; see [Authentication](/configuration/authentication/).

### The sign-in cookie doesn't stick

Behind HTTPS, set `publicURL` to the `https://` address: the cookie is only marked `Secure` when `publicURL` starts with
`https://`. Opening the portal on another host name than `publicURL` breaks OIDC redirects and passkeys.

### Everyone is signed in as `local`

That is `auth.mode: none`, the `compose.yaml` default: every visitor is one admin. Fine on your own machine; pick
another [mode](/configuration/authentication/) before anyone else can reach the port.

### Accounts are gone after a restart

The api logs `auth.mode is users but the database is in memory: users and passkeys are lost on every restart`. Set
`database.type: sqlite` with a persistent `database.path`; see [Database](/configuration/database/).

### A new `users` portal has no way in

The first admin registers through a single-use link the api prints while no admin exists:

```sh
docker compose logs api | grep "first admin"
kubectl -n holtdroid logs deploy/holtdroid-api | grep "first admin"
```

A locked-out admin gets a recovery link from another admin, or from the command line:

```sh
kubectl -n holtdroid exec deploy/holtdroid-api -- holtdroid --config /etc/holtdroid/config.yaml \
  users recover --email you@example.com
```

### Passkeys stop working after a hostname change

Passkeys are bound to the host name in `publicURL`. After moving the portal to a new name, browsers don't offer the old
passkeys. Each person needs a recovery link (from an admin on the **Users** page, or `holtdroid users recover`) to
register a passkey for the new host. Keep a redirect from the old name for links, but it won't bring the passkeys back.

## Connect client

### `x509: certificate signed by unknown authority`

The portal uses a self-signed or private-CA certificate. Best: give it a trusted certificate
([Exposing the portal](/operations/exposing/)). For a test portal, set `ssh.insecureTLS: true` (chart:
`sshGateway.insecureTLS`), so the portal's connect command includes the flag, or start the client with `--insecure`.
The choice is remembered for that portal. It hides a man-in-the-middle, so don't use it on a public network.

### The client can't reach the SSH gateway

The client talks HTTPS to the portal and SSH to the gateway, on `sshGateway.publicHost`:`sshGateway.publicPort`
(`publicURL`'s host and the service port by default). That TCP port must be reachable from users' computers; an HTTP
reverse proxy doesn't carry it. See [Firewall checklist](/operations/exposing/#firewall-checklist).

### Every computer has to enroll again after a restart

The api logs `ssh.caKey is not set: using a temporary key, enrolled computers must enroll again after a restart`. Set
`sshGateway.caKey` (and `sshGateway.hostKey`) to secret references.

## Storage

### The database replica loops on `ltx file missing`

After the replica changed (a new prefix or bucket, a restored volume, two api pods briefly overlapping), Litestream's
local state next to the database no longer matches the replica. Restart the api once cleanly:

```sh
kubectl -n holtdroid rollout restart deploy/holtdroid-api   # Kubernetes
docker compose restart api                                  # Docker Compose
```

Don't delete the `.holtdroid.db-litestream` folder next to the database while the api runs.

### The disk is full

Devices fail to start, uploads fail, or the logs show `no space left on device` (the operating system's error). Find the culprit and its setting in
[Disk usage](/operations/disk-usage/); the quick wins are `docker image prune`, a shorter `CHROMIUM_MAX_AGE` and old
recordings.

### Sessions start without a recording

The user's `recordings.quota` is full of recordings marked **Keep**, so nothing can be deleted to make room: new
sessions start unrecorded and a running recording stops (the api logs `recording stopped by the quota`). Unkeep or
delete recordings on the **Recordings** page, or raise the quota (per role with `recordingsQuota` in the `users`
mode). See [Recordings](/concepts/recordings/#keeping-and-space).

### Recordings or app data vanish after a restart

They are in the shared `storage`, which is a cache: the `holtdroid-cache` volume in Compose, an `emptyDir` in the Helm
chart. Give `recordings.storage` and `appData.storage` a persistent place; see
[Backup and restore](/operations/backup/).

## DevTools, Frida, VPN and monitoring

### Frida doesn't attach

The agent starts the app under Frida to turn on WebView debugging; nothing
in the APK changes.

- The session fails with `adb root: …` or `start frida-server: …`: after
  boot the agent runs `adb root`, pushes `frida-server` and starts it
  (the push starts while Android boots).
  The redroid images are userdebug builds, so `adb root` works; a different
  image in `redroid.images` must be one too.
- Only the app's main process is instrumented. A WebView in another
  process of the app may show up without debugging enabled.
- Apps started from the launcher are instrumented too: the agent notices the
  new process within about a second and attaches to it. A WebView created in
  that first second gets debugging once the script loads.
- Upgrading Frida means bumping `frida-go` and `FRIDA_VERSION` in
  `images/session.Dockerfile` together: the agent's devkit and the device's
  `frida-server` must be the same version.
- On Apple Silicon macOS, run the native `linux/arm64` session and redroid
  images inside Lima (`deploy/docker/lima-holtdroid.yaml`) rather than under
  Rosetta (`x86_64` Frida fails under Rosetta because of `eventfd`).

### DevTools shows no targets

- The app has not created a WebView yet; targets appear as soon as it does.
- If the app starts WebViews in a separate process, pick that process in the
  target selector.
- Check the agent's `/v1/devtools/targets` through the portal:
  `https://<portal>/s/<session>/v1/devtools/targets`.

### DevTools panel stays blank

The portal fetches the DevTools frontend from Google's frontend host and keeps
it in `devTools.storage` (the api's `storage` when unset; a cache volume there
means a crawl after every restart, so point it at an S3 prefix). It does so
ahead of sessions for every Chromium and WebView build it lists, and on the
first open of any other revision, which can take a minute. The api needs
outbound HTTPS for that; session Pods don't.

### VPN location doesn't change the IP

- `bypassCIDRs` must not contain the address range of the VPN servers.
- The sidecar logs `lookup ….cluster.local: … mdns: query timeout`: sing-box
  sends `*.local` names to mDNS. Set `vpn.resolver` to your cluster DNS IP
  (`kubectl -n kube-system get svc kube-dns`).
- A WireGuard tunnel that drops whenever another session starts: the same
  key is in use from several places (other session Pods, or a client outside
  Holtdroid on the same server). Move WireGuard into a
  [shared VPN gateway](/operations/vpn-gateway/) and give it
  servers nobody else uses with that key.
- WireGuard logs `sendmmsg: message too long`: lower its `mtu` to 1280 on
  overlay networks.

### No metrics or audit lines

- Metrics are off until `telemetry.metrics.listen` is set (chart:
  `telemetry.metrics.enabled`). `curl <pod>:9090/metrics` from inside the
  cluster; session pods only accept scrapes from `telemetry.metrics.from`.
- The `PodMonitor` needs the Prometheus Operator CRDs, and your Prometheus
  usually only picks monitors with its own release label
  (`telemetry.metrics.podMonitor.labels`).
- Audit lines go to **stdout**, regular logs to stderr. A collector that only
  reads one stream misses the other. Filter on `"log":"audit"`.
- `holtdroid_audit_dropped_total{sink="webhook"}` growing: the webhook is
  down or slow; the api log says why (`audit sink dropped a batch`).
