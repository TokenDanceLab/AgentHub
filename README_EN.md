<div align="center">
  <img src="docs/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **The open-source Hub for Agents, Bots, and Agent IM.**

  Bring Claude Code, Codex, Antigravity, Pi, TokenDance Agent, and any custom ACP or CLI agent or bot into one workspace. Run multiple agents in parallel across code, documents, research, data, and creative work today — and grow along the same architecture into cross-device threads and multiplayer `@Agent` IM.

  [Live Workbench](https://hub.tokendancelab.com/#preview) · [Download](https://github.com/TokenDanceLab/agenthub/releases) · [User Guide](docs/user/getting-started.md) · [Developer Quickstart](docs/developer-quickstart.en.md) · [Docs](docs/README.md) · [中文](README.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

![AgentHub workbench](docs/releases/workbench.png)

## One hub for all your agents and bots

Drive every agent and bot from a single desktop app or browser tab instead of juggling separate terminals and web UIs. Switch freely across Claude Code, Codex, Antigravity, Pi, TokenDance Agent, or any custom [ACP / CLI agent](docs/user/agents-and-bots.md) on a per-thread or per-turn basis.

- **Queue follow-ups while running**: Keep typing while an agent works. Queued turns persist in the engine and dispatch automatically after a clean finish.
- **Structured work log**: Tool calls, file edits, and reasoning collapse into a compact, scrollable activity card so the conversation stays focused on outcomes.
- **Per-thread autonomy**: Pick `Supervised`, `Auto-edit`, or `Full access`. Routine reads and workspace edits move fast while guardrails pause out-of-scope or high-risk actions for explicit confirmation.

## Built for real workspaces and artifacts, not only code

Open any folder and start immediately — a Git repository, a multi-repo directory, a research or writing folder, a dataset directory, or the built-in Scratch space. No Git setup or upfront configuration form is required.

- **Built-in file and artifact preview**: Browse the workspace tree and inspect Markdown, code, PDF, Word (`.docx`), Excel (`.xlsx`), PowerPoint (`.pptx`), CSV/TSV tables, and images directly in the right-hand inspector. See [Workspaces and Files](docs/user/workspaces-and-files.md).
- **On-demand Git engineering workflow**: When a folder is a Git repository, AgentHub unlocks in-place `Local` vs. isolated `Worktree` execution, live working-tree diffs, optional `agenthub.json` checks, and one-click branch delivery. See [Git Worktrees and Delivery](docs/user/git-and-delivery.md).

[Try the live workbench](https://hub.tokendancelab.com/#preview) · [3-minute User Guide](docs/user/getting-started.md) · [Build from source](docs/developer-quickstart.en.md#workbench-demo)

## From personal workbench to multiplayer Agent IM

AgentHub starts as a personal multi-agent desktop environment and evolves in six stages toward a collaborative hub where people and bots work together:

1. **Personal multi-agent workbench (current)**: Run multiple agents and bots in parallel on your machine with zero cloud dependency.
2. **Multi-device & multi-environment**: Track threads and respond to approvals from a phone, tablet, or browser, and switch across personal machines and remote servers.
3. **Team conversations & `@Agent` IM**: Connect teammates and agents through Connect pairing and a stateless end-to-end encrypted Relay. Invoke `@Agent` or `@Bot` directly in shared conversations while the target engine enforces permissions and shares only authorized outputs.

Read the [Roadmap](ROADMAP.md) for current milestones and [RFC-005](docs/rfcs/005-remote-access-and-evolution.md) for protocol and security boundaries.

## Documentation & Contributing

- **Users**: Start with the [User Guide](docs/user/getting-started.md) or browse the [Documentation Index](docs/README.md).
- **Contributors & coding agents**: Use the [architecture map](docs/architecture.md), [developer quickstart](docs/developer-quickstart.en.md), [contribution guide](CONTRIBUTING.md), and [repository rules](AGENTS.md) (machine index: [llms.txt](llms.txt)). See [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) and [SECURITY.md](SECURITY.md) for community and security policies.

Thanks to everyone who has worked on AgentHub, including two early contributors:

- [@Johnny-Cheung](https://github.com/Johnny-Cheung) built the early Hub server, developed messaging and device APIs, wrote API documentation, and helped integrate desktop chat and the web workbench.
- [@Xavier-Trump](https://github.com/Xavier-Trump) helped build the web and desktop workbenches and improved Git worktree isolation, Windows process cleanup, and ACP connection diagnostics.

<a href="https://github.com/TokenDanceLab/agenthub/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=TokenDanceLab/agenthub" alt="AgentHub Contributors" />
</a>

## License

[Apache-2.0](LICENSE)
