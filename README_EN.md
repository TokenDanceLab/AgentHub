<div align="center">
  <img src="docs/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **The local-first multi-agent coding workbench and cross-environment collaboration platform.**

  Run multiple coding agents in parallel across isolated Git worktrees — uniting conversation, diff review, automated checks, and safe delivery in one native workspace, designed to scale cleanly to multi-device control, centralized relays, and `@Agent` team collaboration.

  [中文](README.md) · [Website](https://hub.tokendancelab.com/) · [Quickstart](docs/developer-quickstart.en.md) · [RFCs](docs/rfcs/README.md) · [Roadmap](ROADMAP.md) · [Contributing](CONTRIBUTING.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

![AgentHub workbench](docs/releases/workbench.png)

## Vision & Architecture

Software engineering is moving from pairing with a single assistant to orchestrating specialized agents across multiple machines and sharing verified outcomes with teammates. AgentHub enforces one clean boundary: **execution, private sessions, and approvals stay on each machine's own Engine; remote connectivity, relay routing, and shared threads live in an optional, self-hostable access layer.**

- **Local-First Multi-Agent Workbench (ADE)** — A single Go engine powers both the native desktop app and browser workbench with zero external databases. Every task runs in its own isolated Git worktree and supervised process tree, staying fully usable locally even when offline.
- **Review-First, Deterministic Delivery** — Every diff, check run, and approval is bound to an exact content digest. Any file modification invalidates stale sign-offs automatically, delivering cleanly to a PR-ready branch or local target with crash-safe recovery.
- **Open Harness Ecosystem** — Drive **Claude Code**, **Codex**, **OpenCode**, **Antigravity**, **Pi**, **TokenDance Agent**, or custom ACP and CLI harnesses through one unified protocol layer — or pull edits made in your own editor or terminal into the same check-and-delivery gate.
- **Multi-Device, Multi-Environment & Relay (Connect + Relay)** — Desktop, mobile, tablet, and web clients connect to your personal computer and remote dev servers through hosted or self-hosted `Connect` and `Relay` services. The relay only authenticates and forwards requests/events — it never stores private session bodies or executes tasks.
- **Collaborative Shared Threads (IM + `@Agent`)** — Trigger `@Agent` tasks inside DMs or group threads. Each target Engine verifies permissions and executes locally, publishing only explicitly authorized results back to the shared conversation.

```text
Desktop Workbench (Local + Remote)     Mobile & Tablet (Track + Approve)     Web Client (DMs + Group Threads)
   │                                            │                                     │
   │ Direct local access (no cloud needed)      └──────────── HTTPS / WSS ────────────┘
   │                                                               ▼
   │                         ┌────────────────────────────────────────────────────────────┐
   │                         │  AgentHub Cloud (Hosted or Self-Hosted · Auth & Routing)   │
   │                         │  Connect (Pairing) · Relay (Stateless) · IM (Shared Chat)  │
   │                         └──────────────────────────────┬─────────────────────────────┘
   │                                       Outbound WSS from Engines · Bidirectional RPC
   ▼                                                        ▼
Personal Machine Engine (SQLite + Worktrees)      Remote Dev / Cloud Engines (Private Sessions · Runs · Approvals)
```

## Get Started

### Download

Grab the latest build from [GitHub Releases](https://github.com/TokenDanceLab/agenthub/releases), extract it, and launch directly:

- **Desktop**: Open `agenthub-desktop` and select a local Git repository.
- **CLI / Browser**: Run `agenthub serve --allow <repo-path>` or `agenthub demo` to launch the workbench in your browser.

See [Developer Quickstart](docs/developer-quickstart.en.md) for checksum verification and harness setup.

### Build from Source

Requires Git, Go 1.27.3+, Node.js 24+, and `pnpm` 10.32.1:

```sh
git clone https://github.com/TokenDanceLab/agenthub.git
cd agenthub
pnpm --dir ui install --frozen-lockfile && pnpm --dir ui build && pnpm --dir ui run bundle

# Launch the browser workbench
go run ./engine/cmd/agenthub demo
# Or launch the native desktop host
go run ./shell
```

## Evolution & Project Structure

AgentHub evolves through six progressive stages: **Single-Machine ADE → Single-User Multi-Device → Single-User Multi-Environment → Centralized Relay → Multi-User IM → Multi-User Agent IM**. Each stage stands on its own; see [RFC-005](docs/rfcs/005-remote-access-and-evolution.md) and [ROADMAP.md](ROADMAP.md) for details.

| Directory | Purpose |
|---|---|
| `engine/` | Core local engine and CLI: SQLite WAL storage, process-tree supervision, ACP / CLI harness drivers, content digests, and gated Git delivery |
| `ui/` | Shared React 19 + TypeScript workbench UI for both desktop and browser hosts |
| `shell/` | Pure-Go MyGo desktop host embedding `engine/embedded` and bundled UI assets |
| `pkg/` | Shared Go foundation packages (path boundaries, Git worktree management, OS process-tree helpers) |

## Documentation

| Document | Topic |
|---|---|
| [docs/developer-quickstart.en.md](docs/developer-quickstart.en.md) | Local setup, hot reload, harness configuration, and packaging ([中文](docs/developer-quickstart.md)) |
| [docs/rfcs/README.md](docs/rfcs/README.md) | AgentHub v2 RFCs (storage, harness protocols, digest & delivery, UI shell, six-stage evolution) |
| [docs/architecture.md](docs/architecture.md) | Runtime architecture, module contracts, and recovery semantics |
| [docs/decisions.md](docs/decisions.md) | Architectural Decision Records (ADRs) |
| [AGENTS.md](AGENTS.md) | Engineering boundaries, verification commands, and workflow rules |
| [docs/README.md](docs/README.md) | Full documentation index |

## Contributing

Issues, discussions, and pull requests are welcome. Start with [CONTRIBUTING.md](CONTRIBUTING.md) and [docs/rfcs/README.md](docs/rfcs/README.md), and see [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) and [SECURITY.md](SECURITY.md) for community and security policies.

Thanks to everyone who has worked on AgentHub, including two early contributors:

- [@Johnny-Cheung](https://github.com/Johnny-Cheung) built the early Hub server, developed messaging and device APIs, wrote API documentation, and helped integrate desktop chat and the web workbench.
- [@Xavier-Trump](https://github.com/Xavier-Trump) helped build the web and desktop workbenches and improved Git worktree isolation, Windows process cleanup, and ACP connection diagnostics.

<a href="https://github.com/TokenDanceLab/agenthub/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=TokenDanceLab/agenthub" alt="AgentHub Contributors" />
</a>

## License

[Apache-2.0](LICENSE)
