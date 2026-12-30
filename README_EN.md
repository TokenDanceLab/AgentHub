<div align="center">
  <img src="app/desktop-ui/src/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **Invite AI coding agents into your group chat.** Collaborate with teammates and multiple agents in one workspace around code, diffs, previews, approvals, and artifacts.

  [中文](README.md) · [Website](https://hub.tokendancelab.com/) · [Quickstart](docs/developer-quickstart.en.md) · [Docs](docs/README.md) · [Roadmap](ROADMAP.md) · [Contributing](CONTRIBUTING.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Release](https://img.shields.io/github/v/release/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/releases)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

[![AgentHub](https://github.com/TokenDanceLab/agenthub/releases/download/promo-v1/agenthub-promo-cover.png)](https://github.com/TokenDanceLab/agenthub/releases/download/promo-v1/agenthub-promo.mp4)

## Highlights

- **Chat-native multi-agent workbench** — Mention `@Agent` in DMs or group threads to run tasks, review diffs, inspect previews, approve sensitive actions, and share artifacts in one timeline.
- **Git worktree isolation** — The local execution daemon (`daemon`) supports opt-in per-run Git worktrees (`worktreeIsolation: true`) so parallel runs execute without colliding, with durable, replayable event streams.
- **Unified runtime adapters** — Drive **Claude Code**, **Codex**, and **OpenCode** natively over ACP, or connect directly to **OpenAI** and **Anthropic** APIs.
- **Single-binary pure-Go Desktop + self-hostable Server** — The desktop app embeds the local daemon in-process with zero sidecars; self-host the collaboration server with Docker and standard OIDC when working as a team.

## Quick Start

### 1. First-Time Use (Packaged Desktop App)

To run AgentHub on your own machine without installing Go, Node.js, or Docker, download the latest release ([`v0.7.1`](https://github.com/TokenDanceLab/agenthub/releases/tag/v0.7.1)) from [GitHub Releases](https://github.com/TokenDanceLab/agenthub/releases) (Windows `x64-setup.exe` / `x64-portable.zip`, Linux `amd64.deb` / `x86_64.AppImage`, verified with `SHA256SUMS`). Launch it to use the standalone workbench with the embedded local `daemon` out of the box (see [Developer Quickstart](docs/developer-quickstart.en.md) to connect to a self-hosted Server).

Try the [local workbench demo](docs/developer-quickstart.en.md#workbench-demo) from source on `master`. Review a change, run Go tests, and deliver it to a temporary Git repository in a browser or the MyGo desktop app. The demo uses a scripted agent and needs no API key. It is not included in `v0.7.1`.

### 2. Run from Local Source (Development / Self-Hosted Collaboration)

Prerequisites: Go 1.27.3+, Node.js 24+, `pnpm` 10.32.1 (pinned in `app/package.json` `packageManager`), and Docker (for local PostgreSQL & Redis).

First make sure `pnpm` is available (Node.js 25+ no longer bundles `corepack`, so install `pnpm` via `npm` if `corepack` is absent):

```bash
# Skip installation if `pnpm --version` already prints 10.x
npm install -g pnpm@10.32.1    # Or on Node.js 24: corepack enable && corepack prepare pnpm@10.32.1 --activate
pnpm --version
```

```bash
# 1. Configure local env and start PostgreSQL & Redis
cp .env.example .env            # Set a random AGENTHUB_JWT_SECRET (≥32 chars, e.g. openssl rand -hex 32)
set -a; . ./.env; set +a        # PowerShell equivalent in docs/developer-quickstart.en.md
docker compose up -d postgres redis

# 2. Start the collaboration server (:8080; starts without login routes if OIDC is unset)
cd server && go run ./cmd/agenthub-server
```

In another terminal, start the frontend dev server:

```bash
# 3. Start frontend dev server (Desktop UI :5173; Web uses `pnpm dev:web` :5174)
cd app && pnpm install
pnpm dev
```

Optional: from the **repository root**, package the single-binary desktop app from source (`bin/agenthub-desktop`, runs standalone with embedded `daemon`; see Quickstart to point a packaged build at a self-hosted Server):

```bash
make fe-build && make build-desktop
```

See [Developer Quickstart](docs/developer-quickstart.en.md) for Windows PowerShell setup, standalone daemon debugging, OIDC configuration, and self-hosting.

## Project Structure

| Directory | Description |
|---|---|
| `desktop/` | Pure-Go desktop host with in-process embedded `daemon` |
| `daemon/` | Local execution engine: Git worktree isolation, ACP & direct SDK adapters, SQLite event log |
| `server/` | Self-hostable collaboration server: multi-user IM, device relay, approval state machine, audit |
| `app/` | React 19 + TypeScript workspace (`web`, `desktop-ui`, `workbench`, `shared`) |
| `pkg/` | Shared Go foundation packages |
| `api/` | OpenAPI and WebSocket protocol specifications |
| `engine/` | Next-generation local execution and verification engine (in development on `master`): SQLite WAL, process-tree supervision, ACP / CLI drivers, and gated Git delivery |
| `ui/` | Standalone review cockpit frontend (in development on `master`, pairs with `engine/`) |
| `shell/` | MyGo desktop host for the local engine and review UI |

## Documentation

| Document | Topic |
|---|---|
| [docs/developer-quickstart.en.md](docs/developer-quickstart.en.md) | Local setup, desktop packaging, and troubleshooting ([中文](docs/developer-quickstart.md)) |
| [docs/architecture.md](docs/architecture.md) | System architecture and module boundaries |
| [docs/runtime-adapters.md](docs/runtime-adapters.md) | ACP / SDK adapters, Git worktree isolation, and run lifecycle |
| [docs/architecture/deployment-and-ci.md](docs/architecture/deployment-and-ci.md) | Environment variables, Docker self-hosting, and CI gates |
| [AGENTS.md](AGENTS.md) | Engineering boundaries and verification rules |

## Contributing

Issues, discussions, and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md) to get started, [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) for community guidelines, and [SECURITY.md](SECURITY.md) for private security disclosures.

Thanks to everyone who has worked on AgentHub, including two early contributors.

- [@Johnny-Cheung](https://github.com/Johnny-Cheung) built the early Hub server, developed messaging and device APIs, wrote API documentation, and helped integrate desktop chat and the web workbench.
- [@Xavier-Trump](https://github.com/Xavier-Trump) helped build the web and desktop workbenches and improved Git worktree isolation, Windows process cleanup, and ACP connection diagnostics.

<a href="https://github.com/TokenDanceLab/agenthub/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=TokenDanceLab/agenthub" alt="AgentHub Contributors" />
</a>

## License

[Apache-2.0](LICENSE)
