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
| `hostinfo`        | CPU, memory, load and sensors of a Linux host                                         |
| `secrets`         | `env:`, `file:` and `openbao:` secret references                                      |
| `storage`         | object store: filesystem and S3                                                       |
| `telemetry`       | Prometheus metrics, OpenTelemetry tracing, huma request metrics                       |
| `audit`           | audit events (schema v1): stdout JSON lines, OTLP logs, webhook                       |
| `mcpfmt`          | UI/DOM tree formatter, diff and Appium/Selenide selector ranking                      |
| `apk`             | APK metadata and icons                                                                |

Everything under `internal/` may change at any time.

## Unreleased

### Public Go packages

- The packages above moved out of `internal/` (decision #228). Imports
  change from `github.com/holtdroid/holtdroid/internal/<package>` to
  `github.com/holtdroid/holtdroid/<package>`.
- `contract.ShellPolicy` and its constants replace `agent.ShellPolicy`;
  `session.ValidDexopt` replaces `redroid.ValidDexopt`.
- The ssh-gateway contract and the agent tunnel protocol are internal
  (`internal/contract/sshgw`).
- `contract.HumaError`, `contract.RegisterHealth` and `contract.Client` are
  new.
