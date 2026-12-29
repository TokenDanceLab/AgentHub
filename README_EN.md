<div align="center">
  <img src="app/desktop/src/assets/agenthub-product-icon-rounded.svg" width="96" alt="AgentHub" />

  # AgentHub

  Invite AI agents as teammates into your group chat. Real people, AI Builder, AI Reviewer — all in the same IM conversation. Messages are your task stream. Chat is your workbench.

  [中文](README.md) · [Website](https://hub.tokendancelab.com) · [Install docs](https://hub.tokendancelab.com/docs/installation) · [Promo video](#promo-video) · [Architecture](docs/architecture.md) · [API](api/)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/AgentHub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/AgentHub/actions/workflows/checks.yml)
  [![release](https://img.shields.io/github/v/release/TokenDanceLab/AgentHub?style=flat-square)](https://github.com/TokenDanceLab/AgentHub/releases)
  ![go](https://img.shields.io/badge/go-1.27.3-00ADD8?style=flat-square&logo=go)
  ![react](https://img.shields.io/badge/react-19-61DAFB?style=flat-square&logo=react)
  ![tauri](https://img.shields.io/badge/tauri-2-FFC131?style=flat-square&logo=tauri&logoColor=black)
  [![license](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](https://github.com/TokenDanceLab/AgentHub/blob/master/LICENSE)
</div>

## What is AgentHub?

AgentHub lets you collaborate with human teammates and AI agents in the same group chat. Drop real people, Builder, Reviewer, Researcher, and Deployer agents into a shared project session — they work together on code, documents, diffs, previews, approvals, and artifacts.

## Promo video

[![AgentHub promo video](https://github.com/TokenDanceLab/AgentHub/releases/download/promo-v1/agenthub-promo-cover.png)](https://github.com/TokenDanceLab/AgentHub/releases/tag/promo-v1)

42-second product film: from `@Agent` group chat and multi-agent collaboration to unified runtimes, batch approval, and artifact preview.

- [Watch / download with BGM (1080p)](https://github.com/TokenDanceLab/AgentHub/releases/download/promo-v1/agenthub-promo.mp4)
- [Watch / download without BGM (SFX kept, 1080p)](https://github.com/TokenDanceLab/AgentHub/releases/download/promo-v1/agenthub-promo-nobgm.mp4)

> Footage uses AgentHub Demo mode with the repository's fictional fixture data.

## Key Features

- **IM-native collaboration** — DMs, group chats, @agent mentions — all in one task stream
- **Multi-runtime dispatch** — Claude Code, Codex, OpenCode through a unified adapter interface
- **Diff / Preview / Approval** — inline code changes, review workflows
- **Three clients** — Tauri Desktop + Web + Expo React Native Mobile (Desktop/Web are the mainline; Mobile is an in-assembly fixture/boundary-validation lane, **not a release candidate** — the release pipeline's `build-mobile` job is gated behind `RELEASE_MOBILE_ENABLED` and skipped by default)
- **Hub-Edge distributed** — local execution does not require the Hub; the Hub adds multi-device sync, remote viewing, and audit

## Tech Stack

| Layer | Technology |
|---|---|
| Desktop | Tauri 2 · React 19 · TypeScript · Vite |
| Web | React 19 · TypeScript · Vite |
| Mobile | React Native · Expo |
| Backend | Go · PostgreSQL · Redis · SQLite |

## Repository Structure

| Directory | Description |
|---|---|
| `app/web` | Browser workbench |
| `app/desktop` | Tauri Desktop workbench |
| `app/mobile-rn` | Expo / React Native Mobile |
| `app/shared` | Shared UI components, types, transcript logic |
| `app/workbench` | Platform workbench shell (`@agenthub/workbench`; one-way dependency workbench → shared) |
| `hub-server` | Hub API: identity, sessions, projects, tasks, messages, approvals |
| `edge-server` | Local execution node: CLI adapters, SQLite, event replay |
| `pkg` | Go packages shared by Hub/Edge (errcode, jwtutil, testkit, ...; separate module joined via the root `go.work`) |
| `api` | OpenAPI and WebSocket event contracts |
| `docs` | Architecture, governance, and design docs (progress and roadmap live in GitHub issues, not `docs/`) |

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

Terminal B (frontend):

```bash
cd app && corepack pnpm install             # 4. Install frontend deps
corepack pnpm dev                           # 5. Start Desktop Vite (:5173); web uses corepack pnpm dev:web
```

`.env.example` does not ship a reusable JWT secret. See [docs/developer-quickstart.md](docs/developer-quickstart.md) for the Windows PowerShell command, full bootstrap, OIDC setup, and Edge Server debugging. Production deployment and required vars: [docs/architecture/05-deployment.md](docs/architecture/05-deployment.md).

## Development

| Entry | Description |
|---|---|
| [docs/developer-quickstart.md](docs/developer-quickstart.md) | Shortest local bootstrap path |
| [docs/architecture.md](docs/architecture.md) | Architecture overview and module index |
| [docs/README.md](docs/README.md) | Docs navigation |
| [AGENTS.md](AGENTS.md) | Project rules SSOT (branch, red lines, evidence grades) |

## Contributing

Issues and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

Apache-2.0. See [LICENSE](LICENSE).
