<div align="center">
  <img src="app/desktop/src/assets/agenthub-product-icon-rounded.svg" width="96" alt="AgentHub" />

  # AgentHub

  Invite AI agents as teammates into your group chat. Real people and multiple AI agents collaborate in one IM workbench around code, diffs, previews, approvals, and artifacts — messages are your task stream, chat is your workbench.

  [中文](README.md) · [Website](https://hub.tokendancelab.com/) · [Quickstart](docs/developer-quickstart.md) · [Promo video](#promo-video) · [Architecture](docs/architecture.md) · [Roadmap](ROADMAP.md) · [API](api/) · [Contributing](CONTRIBUTING.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/AgentHub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/AgentHub/actions/workflows/checks.yml)
  [![release](https://img.shields.io/github/v/release/TokenDanceLab/AgentHub?style=flat-square)](https://github.com/TokenDanceLab/AgentHub/releases)
  [![stars](https://img.shields.io/github/stars/TokenDanceLab/AgentHub?style=flat-square)](https://github.com/TokenDanceLab/AgentHub/stargazers)
  ![go](https://img.shields.io/badge/go-1.27.3-00ADD8?style=flat-square&logo=go)
  ![react](https://img.shields.io/badge/react-19-61DAFB?style=flat-square&logo=react)
  ![mygo](https://img.shields.io/badge/mygo-pure%20go%20desktop-00ADD8?style=flat-square&logo=go)
  [![license](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](https://github.com/TokenDanceLab/AgentHub/blob/master/LICENSE)
</div>

## What is AgentHub?

AgentHub is an **IM-first multi-agent collaboration workbench backed by an ADE (Agent Development Environment) data plane**. Human teammates and AI Builder, Reviewer, Researcher, and Deployer agents collaborate inside shared threads, while the local-first Edge engine handles concurrent Git worktree isolation, unified runtime adapters, deterministic approvals, and durable event streams.

## Promo video

[![AgentHub promo video](https://github.com/TokenDanceLab/AgentHub/releases/download/promo-v1/agenthub-promo-cover.png)](https://github.com/TokenDanceLab/AgentHub/releases/tag/promo-v1)

42-second product film: from `@Agent` group chat and multi-agent collaboration to unified runtimes, batch approval, and artifact preview.

- [Watch / download with BGM (1080p)](https://github.com/TokenDanceLab/AgentHub/releases/download/promo-v1/agenthub-promo.mp4)
- [Watch / download without BGM (SFX kept, 1080p)](https://github.com/TokenDanceLab/AgentHub/releases/download/promo-v1/agenthub-promo-nobgm.mp4)

> Footage was recorded on an earlier v1 preview build with fixture data; the v2 baseline removes production Demo mode and runs strictly on live data paths.

## Key Features

- **IM-native multi-agent collaboration** — DMs, group chats, and `@Agent` mentions around diffs, previews, deterministic approvals, and artifacts in one task stream
- **ADE data plane & Git worktree isolation** — first-class Git worktree manager and opt-in per-run worktree isolation so parallel agents never clobber each other, plus normalized `Thread → Turn → Item` event projection
- **Two deep runtime seams** — **ACP** for Claude Code, Codex, and OpenCode plus **Direct SDK** (OpenAI / Anthropic), with no brittle CLI stdout/NDJSON scrapers
- **Zero-sidecar pure-Go Desktop + Web** — MyGo (`CGO_ENABLED=0`) embeds `edge-server/embedded` directly in-process for single-binary delivery; Web provides a same-origin HttpOnly session workbench
- **Self-hostable Hub control plane** — `hub-server` owns Account OIDC identity, multi-user IM, cross-device sync, device relay routing, deterministic approval intent/receipt state, and audit, without ever executing model turns; local runs require no Hub
- **Clear identity & permission boundaries** — Account identity is separated from product sessions, and ACP permission requests fail closed when no broker is attached. See [identity contract](docs/architecture/auth-identity.md)

## Architecture at a Glance

```text
┌──────────────────────────────────────────────────────────────────────┐
│  Thin UI Surface (React 19 + assistant-ui + TanStack Query)          │
│  • Desktop: MyGo pure-Go host (CGO_ENABLED=0, in-process Edge)       │
│  • Web: browser workbench (same-origin HttpOnly Hub session)         │
└──────────────────────────┬──────────────────────────┬────────────────┘
                           │                          │
                           ▼                          ▼
┌────────────────────────────────────┐  ┌────────────────────────────────────┐
│  Edge Server (ADE Data Plane, Go)  │◄─┤  Hub Server (Control Plane, Go)    │
│  • In-process in desktop or daemon │  │  • Account OIDC / Multi-user IM    │
│  • Git Worktree run isolation      │  │  • Device pairing & relay outbox   │
│  • 2 seams: ACP + Direct SDK       │  │  • Deterministic approval state    │
│  • SQLite event log & Item stream  │  │  • Audit (never runs model turns)  │
└────────────────────────────────────┘  └────────────────────────────────────┘
```

## Tech Stack

| Layer | Technology |
|---|---|
| Desktop | MyGo (pure Go, `CGO_ENABLED=0`) · embedded `edge-server/embedded` · React 19 · TypeScript · Vite |
| Web | React 19 · TypeScript · Vite · `assistant-ui` · TanStack Query |
| Backend | Go 1.27.3 · PostgreSQL 18.6 · Redis 7 · SQLite |

## Repository Structure

| Directory | Description |
|---|---|
| `desktop-shell` | MyGo pure-Go desktop host: WebView + typed IPC, in-process embedded Edge, OIDC loopback, OS keyring |
| `edge-server` | Local ADE execution engine: `embedded` facade, Git worktree isolation, ACP/SDK seams, SQLite event log & `Item` normalizer |
| `hub-server` | Hub control plane API: OIDC, sessions, IM, projects, tasks, routing outbox, deterministic approval state machine, audit |
| `app/desktop` | MyGo Desktop frontend renderer (single `desktopHost.ts` bridge) |
| `app/web` | Hub-only browser workbench |
| `app/workbench` | Domain-scoped workbench shell (`@agenthub/workbench`, one-way dependency on `shared`) |
| `app/shared` | Shared UI components, types, Hub REST client, and shared Hub event reactor |
| `pkg` | Go packages shared by Hub/Edge (`errcode`, `jwtutil`, `testkit`, ...; joined via root `go.work`) |
| `api` | OpenAPI, WebSocket events, and dispatch contracts (SSOT) |
| `docs` | Architecture, identity contracts, deployment/CI policy, and ADRs |

## Quick Start

Minimal local bootstrap (5 steps). Requires OpenSSL, Docker, Go 1.27.3, Node 24+/corepack, pnpm 10+.

Terminal A (infrastructure + Hub):

```bash
cp .env.example .env
secret="$(openssl rand -hex 32)"
sed -i.bak "s/^AGENTHUB_JWT_SECRET=.*/AGENTHUB_JWT_SECRET=$secret/" .env && rm -f .env.bak
set -a; . ./.env; set +a                   # 1. Copy config, generate a dev secret, export it to Hub
docker compose up -d postgres redis         # 2. Start infra (PostgreSQL 18.6 + Redis 7, 127.0.0.1 only)
cd hub-server && go run ./cmd/server-hub    # 3. Start Hub Server (auto-migrates; API on :8080)
```

Terminal B (frontend & desktop build):

```bash
cd app && corepack pnpm install             # 4. Install frontend deps
corepack pnpm dev                           # 5. Start Desktop Vite (:5173); Web uses corepack pnpm dev:web
```

To package the single-binary pure-Go desktop app, run `make fe-build && make build-desktop` (syncs the built desktop assets, verifies the `release_bundle` gate, and builds `bin/agenthub-desktop`).

`.env.example` does not ship a reusable JWT secret. See [docs/developer-quickstart.md](docs/developer-quickstart.md) for Windows PowerShell commands, OIDC setup, and standalone Edge debugging. Production deployment and required variables live in [docs/architecture/deployment-and-ci.md](docs/architecture/deployment-and-ci.md).

## Development & Docs

| Entry | Description |
|---|---|
| [docs/developer-quickstart.md](docs/developer-quickstart.md) | Shortest local bootstrap path and verification commands |
| [docs/architecture.md](docs/architecture.md) | System architecture and ADE data-plane design |
| [ROADMAP.md](ROADMAP.md) | Long-term product and engineering roadmap |
| [docs/decisions.md](docs/decisions.md) | Architecture Decision Records (ADRs) |
| [docs/README.md](docs/README.md) | Documentation index |
| [AGENTS.md](AGENTS.md) | Engineering boundaries, gates, and workflow rules (SSOT) |

## Contributing & Contributors

Issues, discussions, and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md) for workflow, commit conventions, and verification expectations, and [SECURITY.md](SECURITY.md) for private security disclosures.

<a href="https://github.com/TokenDanceLab/AgentHub/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=TokenDanceLab/AgentHub" alt="AgentHub Contributors" />
</a>

## License

Apache-2.0. See [LICENSE](LICENSE).
