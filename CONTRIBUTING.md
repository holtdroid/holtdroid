# Contributing to Holtdroid

Thanks for helping. Holtdroid is small on purpose: one Go binary, a React UI
embedded in it, a Helm chart, a Docker Compose file and a docs site. This page
is the short version; [`AGENTS.md`](AGENTS.md) holds the full rules, and they
apply to humans and coding agents alike.

## Ways to help

- **Try it and tell us what broke.** A failed first start is the most
  valuable report we can get: [open an issue](https://github.com/holtdroid/holtdroid/issues/new)
  with your host (distribution, kernel, `x86_64`/`arm64`, Docker or
  Kubernetes version), the output of `grep -w binder /proc/devices`, the
  Android version you launched and the logs of the `holtdroid` containers or
  Pods.
- **Bugs and ideas.** One issue per problem. For a bug, say what you did,
  what you expected and what happened; a screenshot or a session recording
  helps a lot.
- **Code and docs.** Issues labelled
  [`good first issue`](https://github.com/holtdroid/holtdroid/labels/good%20first%20issue)
  and [`help wanted`](https://github.com/holtdroid/holtdroid/labels/help%20wanted)
  are ready to pick up. The docs at [holtdroid.dev](https://holtdroid.dev/)
  live in `docs/` in English, Russian and Ukrainian; fixes to any of them
  are welcome.
- **Security issues** never go into a public issue: see
  [`SECURITY.md`](SECURITY.md).

## Before you start

- Read [`design/status.md`](design/status.md) and
  [`design/roadmap.md`](design/roadmap.md) to see what's being worked on.
  Open an issue first for anything larger than a fix, so we agree on the
  approach before you write it.
- A design question with a "why?" behind it belongs in
  [`design/decisions.md`](design/decisions.md). Changing an accepted decision
  means adding a new entry that supersedes it.

## Setup

The toolchain (Go, Bun, golangci-lint, Helm, sqlc) is pinned in
[`mise.toml`](mise.toml).

```sh
mise install
bun install && bun install --cwd frida
make dev        # api + sample APKs + simulated devices on http://localhost:8080
make web-dev    # Vite with hot reload on :5173, proxying to make dev
```

`make dev` needs no containers, KVM or Slack: it runs the api against fake
devices that stream a recorded screen. Use it for everything above the
provider contract: the UI, the api, sources, sign-in.

Real devices run Android in containers on the host's kernel, so they need a
Linux host (`x86_64` or `arm64`) with binder (`grep -w binder /proc/devices`),
or an Apple Silicon Mac with the Lima VM from `deploy/docker/lima-holtdroid.yaml`.
Docker Compose (`deploy/docker/compose.yaml`) is the quickest way; see
[Docker Compose](https://holtdroid.dev/start/docker/) and, for a cluster,
[Kubernetes](https://holtdroid.dev/start/installation/).

## Making a change

- **Keep it small.** Prefer the standard library or a well-maintained
  library over new code, and no abstractions beyond the extension points in
  [`design/contracts.md`](design/contracts.md).
- **Comments:** almost none. Name things so the code explains itself; keep
  comments for genuinely surprising behaviour.
- **Tests** sit next to the code, table-driven. Provider and agent
  implementations get a round trip through `httptest` and the contract's Go
  client; api behaviour goes into the end-to-end harness in
  `internal/api/api_test.go`; rendered artifacts are golden files under
  `testdata/` (`go test ./... -update`). No test touches the network.
- **UI:** verify with types, lint and tests, not by clicking through a
  headless browser. A UI change shown in an interactive guide updates its
  scene in `docs/src/guides/portal`.
- **Generated code** is committed: `make openapi` after changing an API,
  `make sqlc` after changing `internal/db` queries or migrations.
- **Compatibility is best effort.** Holtdroid is in active development and
  doesn't promise a stable contract yet, but we try not to break existing
  deployments: migrations are append-only (never edit one that has been
  pushed) and carry existing data over, and the docs change with the code.
  No long-lived deprecation shims: drop the old field once there is a way
  to upgrade.
- **Docs:** code and docs change together. User-facing behaviour goes into
  `docs/`, internal design into `design/`; tick the roadmap item you
  finished.
- **Secrets** are always references (`env:`, `file:`, `openbao:`) and never
  appear in logs or errors.

## Checks

```sh
make fmt     # gofumpt, goimports, oxfmt
make check   # everything CI runs: generated code, lint, tests, build, docs, helm lint
```

`make check` must pass before a pull request is reviewed.

## Commits and pull requests

- [Conventional Commits](https://www.conventionalcommits.org/), one line,
  no body: `feat(agent): forward all webview devtools sockets`.
- The pull request title says it all; the description can stay empty.
- One topic per pull request.

## Licence

Holtdroid is [Apache-2.0](LICENSE). By contributing you agree that your
contribution is licensed under it.
