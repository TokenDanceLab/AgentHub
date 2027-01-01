<div align="center">
  <img src="docs/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **Run multiple coding agents from one desktop app or browser tab.**

  Open a folder, start a task, and review files and code changes. Works with Claude Code, Codex, Antigravity, Pi, TokenDance Agent, and custom [ACP / CLI agents](docs/user/agents-and-bots.md).

  [Live Workbench](https://hub.tokendancelab.com/#preview) · [Download](https://github.com/TokenDanceLab/agenthub/releases) · [User Guide](docs/user/getting-started.md) · [Developer Quickstart](docs/developer-quickstart.en.md) · [Docs](docs/README.md) · [中文](README.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

![AgentHub workbench](docs/releases/workbench.png)

## Run your agents from one workbench

Drive coding agents installed on your machine from a single desktop app or browser tab instead of juggling terminals and web UIs. Each thread picks its own agent, model, reasoning effort, and autonomy level.

- **Queue follow-ups while an agent runs**: Keep typing during a run. Follow-up messages go into a persistent queue and dispatch in order after the current turn finishes cleanly.
- **Structured work log**: Tool calls, file edits, and reasoning fold into scrollable activity cards, leaving conclusions and key artifacts in the conversation.
- **Per-thread autonomy**: Choose `Supervised`, `Auto-edit`, or `Full access`. `Supervised` asks before in-workspace writes, and `Auto-edit` allows in-workspace reads and writes. `Full access` auto-approves high-risk requests; only out-of-scope paths are still rejected.

## Any folder, not just code

Open any authorized directory: a Git repository, a multi-repo workspace, a research or writing folder, a dataset directory, or the built-in Scratch space. No Git setup is required up front.

- **File browsing and artifact preview**: The right-hand inspector renders Markdown, code, PDF, Word (`.docx`), Excel (`.xlsx`), PowerPoint (`.pptx`), CSV/TSV tables, and images. See [Workspaces and Files](docs/user/workspaces-and-files.md).
- **Git workflows when a repository is detected**: Switch between `Local` and `Worktree`, review live working-tree diffs, run `agenthub.json` checks, and deliver branches. See [Git Worktrees and Delivery](docs/user/git-and-delivery.md).

[Try the live workbench](https://hub.tokendancelab.com/#preview) · [3-minute User Guide](docs/user/getting-started.md) · [Build from source](docs/developer-quickstart.en.md#workbench-demo)

## Roadmap

The current focus is the single-machine multi-agent workbench. Later stages for multi-device access, team collaboration, and `@Agent` IM are tracked in the [Roadmap](ROADMAP.md) and [RFC-005](docs/rfcs/005-remote-access-and-evolution.md).

## Documentation & Contributing

- **Users**: Start with the [User Guide](docs/user/getting-started.md) or browse the [Documentation Index](docs/README.md).
- **Contributors & coding agents**: Read the [architecture map](docs/architecture.md), [developer quickstart](docs/developer-quickstart.en.md), [contribution guide](CONTRIBUTING.md), and [repository rules](AGENTS.md) (machine index: [llms.txt](llms.txt)). See [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) and [SECURITY.md](SECURITY.md) for community and security policies.

Thanks to everyone who has worked on AgentHub, including two early contributors:

- [@Johnny-Cheung](https://github.com/Johnny-Cheung) built the early Hub server, developed messaging and device APIs, wrote API documentation, and helped integrate desktop chat and the web workbench.
- [@Xavier-Trump](https://github.com/Xavier-Trump) helped build the web and desktop workbenches and improved Git worktree isolation, Windows process cleanup, and ACP connection diagnostics.

<a href="https://github.com/TokenDanceLab/agenthub/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=TokenDanceLab/agenthub" alt="AgentHub Contributors" />
</a>

## License

[Apache-2.0](LICENSE)
