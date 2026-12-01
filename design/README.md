# Design docs

Internal, contributor-facing documentation. The public, user-facing docs
site lives in `docs/` (Astro Starlight) and is written from these once the
code exists.

| Doc                                    | What's in it                                                                                                                                              |
| -------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [status.md](status.md)                 | **Start here when picking the work up:** what works, what's next, maintainer requirements, working agreements, known gotchas, the maintainer's deployment |
| [architecture.md](architecture.md)     | Goals, components, request flow, session lifecycle, emulator internals, VPN, SSH access, security model, physical phones, future Docker provider          |
| [contracts.md](contracts.md)           | HTTP contracts between services (Source, Provider, Agent) and the UI API, configuration and secret references                                             |
| [roadmap.md](roadmap.md)               | Phased work plan with checkboxes — the to-do list for agents                                                                                              |
| [webdriver.md](webdriver.md)           | WebDriver gateway for Selenium suites: targets, capabilities, `se:cdp`, network/DNS/connections extensions (decision #196)                                |
| [mcp.md](mcp.md)                       | Progressive-discovery MCP server (`discover`, `inspect`, `act`), agent primitives, local `holtdroid mcp` bridge, and agent skills (decision #204)        |
| [docker-compose.md](docker-compose.md) | Help wanted: brief for a Docker Compose deployment on Linux and macOS (`provider-docker`, arm64 images)                                                   |
| [decisions.md](decisions.md)           | Architecture decision log (why Go, why Frida, why a sing-box sidecar, …)                                                                                  |
