<div align="center">
  <img src="docs/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **A local-first, harness-agnostic open-source Agentic Development Environment (ADE).**

  Plug in any coding agent harness and swap freely. Let parallel autonomous agents build, self-verify, and ship clean branches in isolated Git worktrees while you steer direction.

  [Live Workbench](https://hub.tokendancelab.com/#preview) · [Download Desktop](https://github.com/TokenDanceLab/agenthub/releases) · [Quickstart](docs/developer-quickstart.en.md) · [Docs](docs/README.md) · [Contribute](CONTRIBUTING.md) · [中文](README.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

![AgentHub workbench](docs/releases/workbench.png)

## Bring any harness, run in parallel worktrees

Open a local repository in the desktop app or browser and hand multiple goals to autonomous agents at once. Every task runs in its own isolated Git worktree and branch so work never collides. Swap freely across Claude Code, Codex, DeepSeek, Antigravity, Pi, TokenDance Agent, or any custom [ACP or CLI harness](docs/reference/harnesses.md) inside the same workbench.

Each agent gets full workspace context and freedom to explore, edit, and iterate. Jump into any worktree with your own editor whenever you want, then capture the edits as a new revision and re-run checks before delivery.

## Autonomous iteration, verified branch delivery

Agents iterate and test autonomously inside the worktree; before landing, run workbench checks bound to the exact content digest so stale runs never sneak into delivery.

Steer without micromanaging: read-only calls run automatically, in-worktree writes and tests can be allowed for the whole run, and guardrails still gate high-risk or out-of-scope actions per call. Open unified or split diffs whenever you want, then confirm and deliver to a fresh local branch for a pull request or apply to a clean target branch in one click. If a write is interrupted, the Engine inspects Git before proceeding.

[Try the live workbench](https://hub.tokendancelab.com/#preview) · [Run an offline local demo](docs/developer-quickstart.en.md#workbench-rc) · [Build from source](docs/developer-quickstart.en.md#workbench-demo)

## From local ADE to cross-device & team workflows

Our goal is to let agents keep moving on your machines while you track progress from your phone, step in when needed, and share finished results with your team. Each machine’s Engine owns its local worktrees, private sessions, and delivery receipts, with zero cloud dependency for local work.

The [roadmap](ROADMAP.md) and [RFC-005](docs/rfcs/005-remote-access-and-evolution.md) extend this model across multiple devices, remote devboxes, and teams: Connect handles device pairing, a stateless Relay forwards end-to-end encrypted channels (hosted or self-hosted), and team channels can invoke `@Agent` while the target Engine stays in charge of execution boundaries and shared output.

## Contribute

Use the [architecture map](docs/architecture.md) to find the code and contracts for your change. Read the [contribution guide](CONTRIBUTING.md) and [repository rules](AGENTS.md) before opening a PR. See the [code of conduct](CODE_OF_CONDUCT.md) and [security policy](SECURITY.md).

Thanks to everyone who has worked on AgentHub, including two early contributors:

- [@Johnny-Cheung](https://github.com/Johnny-Cheung) built the early Hub server, developed messaging and device APIs, wrote API documentation, and helped integrate desktop chat and the web workbench.
- [@Xavier-Trump](https://github.com/Xavier-Trump) helped build the web and desktop workbenches and improved Git worktree isolation, Windows process cleanup, and ACP connection diagnostics.

<a href="https://github.com/TokenDanceLab/agenthub/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=TokenDanceLab/agenthub" alt="AgentHub Contributors" />
</a>

## License

[Apache-2.0](LICENSE)
