# Holtdroid — instructions for coding agents

This file is the single source of rules for any AI coding agent (Claude Code,
Codex, Cursor, Copilot, …) and for human contributors. `CLAUDE.md` only
imports it. Read it fully before changing anything.

## Read first

1. [`design/status.md`](design/status.md) — where the work stands, what to
   do next, the maintainer's requirements and working agreements, gotchas,
   and the live deployment. Update it when you finish a phase.
2. [`design/README.md`](design/README.md) — index of the design docs.
3. [`design/architecture.md`](design/architecture.md) — components, data
   flow, session lifecycle.
4. [`design/contracts.md`](design/contracts.md) — the HTTP contracts between
   services. These are the extension points; do not bypass them.
5. [`design/roadmap.md`](design/roadmap.md) — what is done, what is next.
   Pick work from here and tick it off when finished.
6. [`design/decisions.md`](design/decisions.md) — why things are the way
   they are. Do not relitigate an accepted decision silently: add a new entry
   that supersedes it.

Sync jobs that publish builds live in their own repositories and only share
the source layout and launch links with this one (decisions.md #30, #43):
[holtdroid/holtdroid-sync](https://github.com/holtdroid/holtdroid-sync) holds
the Slack, S3 and GitHub release jobs. The WebView test browser is an
independent Android app in
[holtdroid/holtdroid-webview](https://github.com/holtdroid/holtdroid-webview)
(decision #62); its user docs live here in `docs/src/content/docs/tools/`.

If an `AGENTS.local.md` exists next to this file, read it too: it holds
machine-specific notes (local paths, how to deploy to the maintainer's
cluster) and is deliberately not committed.

If the code and the design docs disagree, the docs are wrong or the code is
— fix one of them in the same change. Never leave them diverged.

## What the project is

A self-hosted, Kubernetes-native web portal that launches Android devices on
demand for testing APKs pulled from artifact sources (Slack first), and gives
the user — in one browser tab — the screen, Chrome DevTools for the app's
WebViews (enabled at runtime, APK untouched), clipboard sync and a per-session
VPN location switcher. Sessions are bounded in number and reaped when idle.

It is open source (Apache-2.0) and must stay **infrastructure-agnostic**: no
hard dependency on a specific auth proxy, secret store, VPN vendor, registry
or cluster layout. The maintainer's homelab is just the first deployment.

## Repository layout

```
cmd/holtdroid/            main + cobra subcommands (api, provider-fake, provider-emulator, provider-docker, provider-physical, node-info, agent, ssh-gateway, dev)
cmd/holtdroid-connect/    `holtdroid`, the client users run on their computers (served by the api via /tunnel.sh)
contract/                 public: shared request/response types + huma operations + Go clients for the Provider/Agent/Node APIs, ShellPolicy, Version, the optional Devices extension
session/                  public: runtime-neutral redroid session spec (screens, boot args, env, capabilities, seccomp) shared by provider-emulator and provider-docker
provider/docker/          public: Provider on the Docker Engine API, with persistent devices (named data volumes) and their snapshots
provider/fake/            public: simulated devices for dev and tests
vpn/                      public: sing-box sidecar config: locations as sing-box outbounds, no vendor code
hostinfo/                 public: a machine's CPU, memory, swap, load and temperature sensors from /proc and /sys (node-info, phones' host)
secrets/                  public: secret resolvers: env:, file:, openbao:
storage/                  public: object store for sources and the APK cache: filesystem, s3 (static keys, IAM, or a credentials endpoint)
telemetry/                public: Prometheus metrics, OpenTelemetry tracing, huma request metrics
audit/                    public: audit events (schema v1): stdout JSON lines, OTLP logs, webhook
mcpfmt/                   public: UI/DOM tree formatter, diff and Appium/Selenide selector ranking for MCP
apk/                      public: APK metadata (package, version, label, icon)
agentproxy/               public: reverse proxy to a session's agent (prefix, header hygiene, allowlist hook, SSE, WebSockets); the api's /s/{provider}/{id}/* proxy
internal/
  contract/control/       dependency-free types shared with the client (enrollment, control channel)
  contract/sshgw/         the ssh-gateway's internal APIs (gateway, api side) and the agent tunnel protocol
  publicapi/              test: exported identifiers of the public packages expose no internal type
  connect/                the client: enrollment, certificate refresh, published ports, per-device ADB
  connect/tui/            the client's full-screen UI (bubbletea); golden frames double as the docs demo
  api/                    BFF: UI REST API, registries, APK cache, session proxy, activity, reaper
  source/                 artifact sources: *.apk + .meta.json sidecars in a storage.Store (folder or S3), listed by the api
  provider/               internal provider implementations: provider/emulator (k8s), provider/physical (USB phones)
  agent/                  device agent: adb, frida or a launcher, devtools proxy, clipboard, scrcpy screen bridge, ssh tunnels; agent/redroid, agent/phone, agent/mitm (traffic proxy)
  sshgateway/             SSH gateway for connect clients: certificates from the api's CA, ADB and published ports, no shells
  rules/                  gitignore-style include rules for sources
  db/                     api SQL database: goose migrations, sqlc queries (generated code committed)
  auth/                   sign-in modes: anonymous, password, oidc (signed JWT cookie), header, users, none
  users/                  the users mode's directory: users, passkeys (go-webauthn), invite and recovery links, roles, limits
web/                      React + Vite + TanStack Router/Query + shadcn/ui (embedded into the api binary)
web/packages/device-screen/ `@holtdroid/device-screen`: headless scrcpy screen (hook, canvas, controls, audio) the portal and Molo share
skills/                   Embedded Agent Skill bundle (`SKILL.md` and workflow references for AI agents)
frida/                    Frida scripts (TypeScript, own bun.lock), bundled into agent.js/system.js by the session image build
docs/                     public documentation site (Astro Starlight); interactive guides: scenes and scenarios in docs/src/guides
design/                   internal design docs for contributors and agents (this is not the public site)
deploy/helm/holtdroid/    Helm chart
deploy/docker/            Docker Compose deployment (local storage, auth none, Chromium + Holtdroid WebView sync)
images/                   Dockerfile (distroless holtdroid), session.Dockerfile (agent + adb, frida-server, scrcpy-server; Android runs from holtdroid-redroid), physical.Dockerfile (provider-physical + adb, sing-box, tunnel)
.github/workflows/        CI, release, docs
```

Directories that do not exist yet are planned — create them exactly there.

Packages marked public are imported by other modules (Molo, decision #228)
and versioned with the module's tags: a breaking change to one needs a minor
version bump and an entry in [`CHANGELOG.md`](CHANGELOG.md). Their exported
identifiers never expose a type from `internal/` (checked by
`internal/publicapi`). Everything else stays under `internal/`.

## Tech stack (decided, see decisions.md)

- **Backend:** Go, one module, one binary with subcommands. Prefer
  well-maintained libraries over hand-written code:
  - `danielgtaylor/huma/v2` — HTTP APIs with generated OpenAPI 3.1 (Go 1.27:
    promoted fields may be set directly in struct literals; `modernize`
    enforces it);
  - `spf13/cobra` — CLI;
  - `knadh/koanf/v2` — configuration;
  - `k8s.io/client-go`;
  - `golang-jwt/jwt/v5`, `coreos/go-oidc/v3`, `golang.org/x/oauth2`,
    `go-webauthn/webauthn` (tests: `descope/virtualwebauthn`) — sign-in;
  - `minio/minio-go/v7` — S3 (tests use `johannesboyne/gofakes3`);
  - `shogo82148/androidbinary` — APK parsing; `srwiley/oksvg` + `rasterx`
    — rendering vector-drawable launcher icons;
  - the `adb` CLI from platform-tools (decisions.md #24);
  - `frida/frida-go` (cgo, agent only, behind the `frida` build tag;
    Frida pinned to the version frida-go is tested against — decisions.md #23);
  - `coder/websocket`;
  - `net/http/httputil.ReverseProxy`;
  - `golang.org/x/sync` (`errgroup`, `singleflight`);
  - `golang.org/x/crypto/ssh` and `hashicorp/yamux` — SSH gateway and tunnels;
  - `containerd/nri` and `moby/profiles/seccomp` — the session-devices NRI
    plugin (devices and the seccomp profile of unprivileged Android);
  - `database/sql` with `modernc.org/sqlite` (in-memory or a file) +
    `benbjohnson/litestream` embedded for replication (decision #102),
    `jackc/pgx/v5` (later),
    `pressly/goose` for migrations, `sqlc` for queries (decisions.md #22;
    only in-memory SQLite exists so far);
  - `log/slog` for logging;
  - `prometheus/client_golang` — metrics;
  - `go.opentelemetry.io/otel` (+ `otelhttp`, OTLP/HTTP exporters) — tracing
    and audit events as OTLP logs.

  OpenBao is reached with plain `net/http` (two endpoints), not its client
  library — see decisions.md #12.

  Before writing a utility, check whether one of these (or the standard
  library) already does it.
- **Frontend:** React 19, Vite, TanStack Router + Query, Tailwind v4,
  `@simplewebauthn/browser` for passkey ceremonies,
  shadcn/ui (`web/src/components/ui` is generated by the shadcn CLI — add
  components with `bunx --bun shadcn@latest add <name>`, don't hand-edit them
  beyond fixes). The device screen uses Tango's `@yume-chan/scrcpy` and
  `@yume-chan/scrcpy-decoder-webcodecs`, pinned to the scrcpy-server version
  in the session image (decision #34); it lives in the workspace package
  `@holtdroid/device-screen` (`web/packages/device-screen`, decision #230),
  which imports nothing from the portal. Bun is the package manager and
  runtime for all frontend tooling (workspaces `docs`, `web`,
  `web/packages/*`, hoisted linker).
- **Frontend types:** TypeScript 7 (the native compiler, `tsc`) in strict
  mode. API types for both the portal API and the device agent API are
  generated from OpenAPI (`make openapi` → `web/src/api/schema.d.ts`,
  `web/src/api/agent.d.ts`) and called through `openapi-fetch` — never
  hand-write API types. openapi-typescript needs TypeScript's JS API, which
  TS 7 doesn't ship, so it runs through `bunx` with its own TS 5.
- **Frontend lint/format:** oxlint (type-aware via `oxlint-tsgolint`) and
  oxfmt; configs in `.oxlintrc.json` and `.oxfmtrc.json`. Follow the React
  Compiler-era rules oxlint enforces: no setState in effects, no ref access or
  impure calls during render — derive state during render or use
  `useEffectEvent`.
- **Docs site:** Astro Starlight in `docs/`, split into Documentation and Guides with `starlight-sidebar-topics` (sections in `docs/src/topics.mjs`, the portal's tokens in `docs/src/styles/tokens.css`, Starlight theme in `docs/src/styles/theme.css`, the bottom dock in `docs/src/components/dock`); the home page is a standalone landing page in `docs/src/pages/index.astro`.
- **Deployment:** Helm chart; images on `ghcr.io/holtdroid/holtdroid`,
  `ghcr.io/holtdroid/holtdroid-session` and `ghcr.io/holtdroid/holtdroid-physical`.

## Hard rules

- Keep the codebase small. Use a library or the standard library instead of
  writing a framework. No speculative abstractions beyond the extension points
  listed in `design/contracts.md`.
- Every cross-service call goes through a contract in `contract` (the
  ssh-gateway's internal APIs: `internal/contract/sshgw`).
  The api never talks to Kubernetes, Slack or ADB directly — that is the
  job of the provider, the agent and independent sync jobs that write into
  sources (folders or S3, decisions.md #27).
- **Backward compatibility is best effort, not a contract** (decision #211).
  Holtdroid is in active development: config keys, HTTP APIs, contracts, the
  database schema and stored data may still change between releases. Try not
  to break existing deployments anyway: upgrade stored data with migrations
  instead of dropping it, and keep the docs in sync with the code. Don't
  add long-lived deprecation shims; once the replacement and the way to
  upgrade exist, drop the old field. Public Go packages are a bit stricter
  (decision #228): patch releases never break them, and a breaking change
  takes a minor release plus an entry in `CHANGELOG.md` with the way to
  migrate.
- **Goose migrations are append-only** (decision #102): never edit one that
  has been pushed, since deployments with `database.type: sqlite` already
  applied it. Change the schema with a new migration that carries existing
  data over.
- The api's database is in-memory SQLite by default and a replicated SQLite
  file when configured (decisions #22, #102). Every feature must still work
  with `memory`, where the data is gone after a restart; data whose loss
  would stop sessions or sign people out never goes there. The opt-in
  `users` auth mode is the one exception: its accounts live there, and it
  is documented to need `sqlite` (decision #103).
- The api is stateless and must stay that way: nothing only in
  memory or on local disk that a restart or a second replica would miss.
  Session state lives in the provider (emulator: Pod labels/annotations),
  identities in signed cookies (`auth.sessionKey`), activity is flushed to
  providers, APKs are a re-fillable cache in `storage`, uploads are files
  plus a `.meta.json` sidecar in a source (folder/S3). Restarting or
  rescheduling any service must not lose sessions or sign people out.
- Secrets are always referenced, never inlined: config values like
  `env:SLACK_BOT_TOKEN`, `file:/run/secrets/slack`,
  `openbao:secret/holtdroid#slack_bot_token` go through `secrets`.
  Never log a resolved secret; never add one to an error message.
- No vendor lock-in in defaults: auth defaults to `anonymous`, storage to
  `filesystem`, VPN to `none`, secrets to `env`.
- The APK is never modified. Anything that requires repackaging is out of
  scope.
- Code comments: almost none. Write self-explanatory code; reserve comments
  for genuinely non-obvious behaviour (a workaround for a specific upstream
  bug, a protocol quirk). The *why* of a design belongs in
  `design/decisions.md`, not in comments.
- Never put the maintainer's real domain, hostnames, IP addresses or
  public ports in tracked files or commit messages: this repository is
  public. Use placeholders (`holtdroid.homelab.example`, `android.example.com`)
  and keep the real values in `AGENTS.local.md`.
- Images: run as non-root wherever possible (the emulator container is the
  documented exception), pin base images by digest, build `linux/amd64` and
  `linux/arm64` (including the session image).

## Commands

The toolchain is pinned in `mise.toml` (Go, Bun, golangci-lint, Helm). Run
`mise install` once; inside tool calls prefix commands with `mise exec --`
if the shell doesn't activate mise.

```sh
make check        # everything CI runs: openapi, golangci-lint, tsc, oxlint, oxfmt --check, go test -race, build, docs
make test         # go test -race ./...
make lint         # golangci-lint + tsc + oxlint + oxfmt --check
make fmt          # golangci-lint fmt (gofumpt, goimports) + oxfmt
make openapi      # regenerate web/src/api/*.d.ts from the Go contracts — commit the result
make sqlc         # regenerate internal/db queries from migrations/ + queries.sql — commit the result
make build        # web + bin/holtdroid with the UI embedded + bin/connect client builds
make connect      # the holtdroid client for darwin/linux × amd64/arm64 into bin/connect
make docs         # docs site into docs/dist
make dev          # holtdroid dev: api + APKs from apk/testdata + fake devices, anonymous sign-in, on :8080
make image       # local linux/amd64 image (images/Dockerfile)
make physical-image # local provider-physical image (images/physical.Dockerfile)
make web-dev      # Vite dev server proxying /api and /s to :8080
```

`holtdroid dev` needs no cluster: the read-only `local` source lists APKs
from a directory (`--apks`), uploads go to a temporary `uploads` source and
the `fake` provider simulates devices whose agents
stream a recorded screen over the scrcpy protocol and serve a placeholder
DevTools page. Use it for all UI work.

Before calling a task done: `make check` passes and the relevant roadmap item
is ticked.

## Testing expectations

- Unit tests next to the code (`_test.go`), table-driven.
- Contract tests: every Provider/Agent implementation gets a round-trip
  test through a real `httptest.Server` and the contract's Go client (see
  `contract/contract_test.go`). Once `contract/conformance`
  exists (roadmap), new implementations run it instead.
- api behaviour is tested end to end in `internal/api/api_test.go` with a
  filesystem source, the `fake` provider and a controllable clock — extend that
  harness rather than mocking the api's internals.
- External APIs (Slack, NordVPN, OpenBao, Kubernetes) are faked:
  `httptest` servers and `client-go`'s fake clientset. No test hits the
  network.
- Rendered artifacts (Pod specs, sing-box configs) are covered by golden
  files in `testdata/`, updated with `go test ./... -update`.
- UI verification is done through types, lint and unit tests — do not spin up
  headless browsers or Storybook to "check" UI.

## Releases and the live deployment

Every push to `main` builds `ghcr.io/holtdroid/holtdroid:<full commit sha>`
(`.github/workflows/release.yml`) plus the session image, and then moves
the `deploy` branch to that commit. The maintainer's cluster runs an Argo CD Application that tracks
`deploy` and uses the synced commit as the image tag, so **every commit to
`main` is deployed** to https://holtdroid.homelab.example once its image is built (users mode with passkeys, folder sources on one node's local disk, emulator provider). Keep `main`
green: run `make check` before pushing. Tags `vX.Y.Z` also publish the chart
to `oci://ghcr.io/holtdroid/charts/holtdroid`.

## Git

- Conventional Commits, **one line only** (`feat(agent): forward all webview devtools sockets`).
  No body, no trailers, no `Co-Authored-By`, no "Generated with" lines.
- PR description is empty; the title says it all.
- Agents never commit or push unless the human explicitly asks in the
  current conversation. Pushing to `main` deploys (see above).

## Updating these docs

Every change to behaviour, configuration, the UI, a contract or the chart
starts by reading the docs that describe it and ends by updating them in the
same commit: the public site (`docs/`), `design/` (architecture, contracts,
decisions, status, roadmap), `README.md` and this file. Before calling a task
done, grep `docs/` and `design/` for the config keys, defaults, endpoints and
UI elements you touched and fix every stale mention. Docs that disagree with
the code are a bug.

A UI change that a guide shows updates its scene in `docs/src/guides/portal`,
and when the flow changes, the scenario and its page in
`docs/src/content/docs/guides`. The docs are English only. `make test` checks
that every step still finds its element.

When you finish a roadmap item, tick it in `design/roadmap.md`. When you make
a decision a future contributor would ask "why?" about, add it to
`design/decisions.md`. When a contract changes, update
`design/contracts.md` in the same change. Keep this file about *rules*; put
explanations in `design/`.
