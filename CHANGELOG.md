# Changelog

Holtdroid is in active development: configuration, the portal's HTTP API and
the database may change between releases on a best-effort basis (decision
#211 in `design/decisions.md`).

The public Go packages are stricter (decision #228). They are versioned with
the module's `vX.Y.Z` tags: a patch release never breaks their exported API,
and a breaking change comes with a minor release and an entry under
"Public Go packages → Breaking" below, with the way to migrate.

Public packages of `github.com/holtdroid/holtdroid`:

| Package           | What                                                                                  |
| ----------------- | ------------------------------------------------------------------------------------- |
| `contract`        | Provider, Agent and Node contracts: types, huma registration, Go clients, ShellPolicy |
| `session`         | runtime-neutral redroid session spec shared by the emulator and Docker providers      |
| `provider/docker` | Provider on the Docker Engine API                                                     |
| `provider/fake`   | simulated devices for development and tests                                           |
| `vpn`             | sing-box sidecar config: locations as sing-box outbounds                              |
| `hostinfo`        | CPU, memory, swap, load and sensors of a Linux host                                   |
| `secrets`         | `env:`, `file:` and `openbao:` secret references                                      |
| `storage`         | object store: filesystem and S3                                                       |
| `telemetry`       | Prometheus metrics, OpenTelemetry tracing, huma request metrics                       |
| `audit`           | audit events (schema v1): stdout JSON lines, OTLP logs, webhook                       |
| `mcpfmt`          | UI/DOM tree formatter, diff and Appium/Selenide selector ranking                      |
| `apk`             | APK metadata and icons                                                                |
| `agentproxy`      | reverse proxy to a session's agent with header hygiene and an allowlist hook          |

Everything under `internal/` may change at any time.

## Unreleased

### Sign-in

- The `users` mode signs people in through `auth.users.providers` (Slack,
  GitLab or OIDC) instead of passkeys and invite links (decision #245).
  Configure a provider and `auth.users.admins` before upgrading; the api
  refuses to start without a provider. Accounts stay and are found by
  verified email; passkeys and invites are deleted.
- `auth.mode: password` signs people in from a link: `#auth=<password>` on any
  page of the portal.

### Web packages

- New bun workspace package `@holtdroid/device-screen` in
  `web/packages/device-screen` (decision #230): `DeviceScreen`,
  `useDeviceScreen`, `DeviceScreenHandle`, `LiveScreen`, `useAudioStream`
  and the scrcpy and audio helpers. It isn't published to npm; take the
  sources from the Go module of the same version. Its exported API follows
  the public Go packages' rules.

### Public Go packages

- Breaking: `audit` drops `UserRecovery`, `InviteCreate`, `InviteDelete`,
  `PasskeyAdd` and `PasskeyDelete`, and adds `IdentityConnect` and
  `IdentityDisconnect`. Remove uses of the old actions.
- `docker.Config.PublicURL`, `Token`, `TLS` (`docker.TLSConfig`) and
  `Relay` (`docker.RelayConfig`) and `(*docker.Provider).AgentHandler` are
  new: a provider on a network the api doesn't trust, with agents proxied
  under `/agents/{id}` (decision #242).
- `provider/docker` creates `/etc/sing-box` in the VPN sidecar itself:
  sessions with VPN locations failed to start on the stock sing-box image,
  which lacks it.
- `provider/docker` accepts `resources.limits.swap`: swap for the Android
  container on top of its memory limit (decision #240); it needs
  `resources.limits.memory`.
- `contract.DeviceResources.Swap` is new: a device's swap on top of its
  memory, `0` for none; `provider/docker` applies it in place of
  `resources.limits.swap` and refuses it when the device has no memory
  limit (decision #241).
- `contract.HostInfo.SwapTotal`, `SwapFree` and `Zram` are new, and
  `hostinfo.Read` fills them from `/proc/meminfo` and `/proc/swaps`: the
  host's swap and how much of it is on zram devices (decision #241).
- `contract.HostLoad.SwapUsed` and `SwapLimit` are new: the Android
  container's swap from its cgroup (`memory.swap.current`,
  `memory.swap.max` capped at the node's swap), both omitted when it has
  none (decision #241).
- `docker.DaemonInfo.SwapLimit` is new (Docker's `/info` field);
  `provider/docker` warns at startup when `resources.limits.swap` is set
  but the daemon can't limit swap or the host has none (decision #241).
- `contract.DeviceState.AnimationScale` and `DeviceSettings.AnimationScale`
  are new (decision #239).
- `session.DMAHeap` is new; `provider/docker` passes it into the Android
  container with software rendering when the Docker host has it
  (decision #238).
- The packages above moved out of `internal/` (decision #228). Imports
  change from `github.com/holtdroid/holtdroid/internal/<package>` to
  `github.com/holtdroid/holtdroid/<package>`.
- `contract.ShellPolicy` and its constants replace `agent.ShellPolicy`;
  `session.ValidDexopt` replaces `redroid.ValidDexopt`.
- The ssh-gateway contract and the agent tunnel protocol are internal
  (`internal/contract/sshgw`).
- `contract.HumaError`, `contract.RegisterHealth` and `contract.Client` are
  new.
- Persistent devices (decision #229): `contract.DeviceProvider`, `Device`,
  `DeviceSpec`, `DeviceResources`, `DeviceMode`, `DeviceRunState`,
  `Snapshot`, `CreateSnapshot`, `DeviceList`, `RunState`, `ValidDeviceID`
  and the `ProviderClient` methods for `/v1/devices`; `provider/docker` and
  `provider/fake` implement them. `Capabilities.Devices`.
- Device snapshots (decision #233), a minor-level change:
  `contract.DeviceProvider` gains `DeleteSnapshot` (and
  `DELETE /v1/devices/{id}/snapshots/{snapshot}` with
  `ProviderClient.DeleteSnapshot`), so other implementations of the
  interface must add it (returning `contract.ErrUnsupported` is enough).
  `provider/docker` and `provider/fake` now implement create, restore and
  delete instead of answering 501; both refuse a device with a run with
  `contract.ErrBusy`. `docker.Engine` gains `WaitContainer`, so custom
  engines must add it; `docker.ContainerCreate` gains `User` and
  `Entrypoint`. `ProviderClient.CreateSnapshot` and `RestoreSnapshot` no
  longer time out. While a copy runs, `provider/docker` answers
  `contract.ErrBusy` for every operation on that device and keeps serving
  the others.
- Snapshot export/import, sizes and a disk guard (decision #236), a
  minor-level change: `contract.DeviceProvider` gains `ExportSnapshot` and
  `ImportSnapshot` (`GET /v1/devices/{id}/snapshots/{snapshot}/export`,
  `POST /v1/devices/{id}/snapshots/import`, with the `ProviderClient`
  methods), so other implementations must add them (returning
  `contract.ErrUnsupported` is enough). New: `contract.ErrNoSpace` (507),
  `SnapshotManifest`, `ImportSnapshot`, `WriteSnapshotManifest`,
  `ReadSnapshotManifest` and the `SnapshotManifestName`,
  `SnapshotArchiveVersion` and `SnapshotArchiveType` constants.
  `docker.Engine` gains `CopyToContainer` and `CopyFromContainer`, so
  custom engines must add them; `docker.Config.Snapshots`
  (`SnapshotLimits`: `MinFree`, `MinFreePercent`, `MaxImport`) refuses
  snapshots and imports that would fill the host. `provider/docker`
  snapshots now report `Size`, and `CreateSnapshot` may answer
  `contract.ErrNoSpace`.
- `contract.Version`, `Capabilities.ContractVersion` and
  `StatusEvent.ContractVersion`; `contract.ErrUnsupported` maps to 501.
- `CreateSession.ArtifactURL`, `ArtifactRef` and `Package` are optional:
  all three empty is a device-mode session; `CreateSession.DeviceMode` and
  `CreateSession.Validate`.
- New package `agentproxy`, the api's proxy to the agent.
- Traffic proxy windows (decision #235), a minor-level change:
  `contract.MITMAgent.MITMFlows` and `AgentClient.MITMFlows` take a
  `contract.MITMQuery` (filters `since`, `sinceTime`, `host`, `path`,
  `contains`, `method`, `status`, `contentType`, `limit` and the long-poll
  `wait`); pass `contract.MITMQuery{}` for the old answer. `MITMFlows`
  gains `Last` and `More`, `DevToolsRequest` gains `Seq` and `WallEnd`,
  and `MITMQuery.Matcher` and `contract.MaxMITMWait` are new.
  `vpn.Config.MITMLimits` bounds the agent's ring, which now holds 32 MiB
  of bodies and cuts each at 256 KiB (response) and 64 KiB (request)
  instead of dropping bodies over 1 MiB; binary response bodies keep only
  their size.
- Camera uploads (decision #237), a minor-level change: `contract.Agent`
  gains `UploadCamera`, so other implementations must add it (returning
  `contract.ErrUnsupported` is enough). `PUT /v1/camera/file` takes an image
  or a video in the request body and shows it; `AgentClient.UploadCamera`
  streams it. New: `contract.CameraUpload` and `contract.CameraFileMaxSize`
  (64 MiB). `provider/fake` implements it.
