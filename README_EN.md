<div align="center">
  <img src="docs/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **One workbench for all your coding agents, built for effortless daily development.**

  Drive Claude Code, Codex, Antigravity, Pi, DeepSeek Harness, [TokenDance Code](https://github.com/TokenDanceLab/tokendance-code) (`tokendance acp`), and custom [ACP / CLI agents](docs/user/agents-and-bots.md) from one desktop app or browser tab. Open a folder, start a task, and review results in clear conversation, file, and diff views.

  [Live Workbench](https://hub.tokendancelab.com/#preview) · [Download](https://github.com/TokenDanceLab/agenthub/releases) · [User Guide](docs/user/getting-started.md) · [Developer Quickstart](docs/developer-quickstart.en.md) · [Docs](docs/README.md) · [中文](README.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?event=pull_request&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

![AgentHub workbench](docs/releases/workbench.png)

## One workbench for all your coding agents

Run several tasks in parallel without bouncing between terminals and web UIs. Each thread picks its own agent, model, and reasoning effort, so you can switch tasks while keeping every conversation, run trail, and workspace intact.

- **Multi-agent orchestration**: Claude Code, Codex, Antigravity, Pi, DeepSeek Harness, [TokenDance Code](https://github.com/TokenDanceLab/tokendance-code) (`tokendance acp`), and custom ACP / CLI agents work side by side, each thread moving at its own pace—with seamless cross-agent handoff, turn fork/merge-back, `#thread` context references, and `/delegate` sub-task delegation.
- **Queue follow-ups mid-run**: Keep typing while an agent works. Follow-ups go into a persistent queue and dispatch in order after the current turn finishes; edit or cancel queued messages any time.
- **A clear trail of work**: Tool calls, file edits, and reasoning fold into collapsible activity cards, leaving conclusions and key artifacts in the conversation; live diffs and file previews keep review fast.
- **Per-thread autonomy**: Pick `Supervised`, `Auto-edit`, or `Full access` per task and handle decisions inline. Project settings, thread history, and run logs stay on your machine (see [Security Model](docs/architecture/security.md)).

## Any folder, not just code

Open any authorized directory and start working: a Git repository, a multi-repo workspace, a research or writing folder, a dataset directory, or the built-in Scratch space, with no Git setup required up front.

- **File browsing and artifact preview**: The right-hand inspector renders Markdown, code, PDF, Word (`.docx`), Excel (`.xlsx`), PowerPoint (`.pptx`), CSV/TSV tables, and images. See [Workspaces and Files](docs/user/workspaces-and-files.md).
- **Git workflows when a repository is detected**: Switch between `Local` and `Worktree` to isolate parallel threads in dedicated worktrees, review live working-tree diffs, run `agenthub.json` checks, and deliver branches. See [Git Worktrees and Delivery](docs/user/git-and-delivery.md).

[Try the live workbench](https://hub.tokendancelab.com/#preview) · [3-minute User Guide](docs/user/getting-started.md) · [Build from source](docs/developer-quickstart.en.md#workbench-demo)

## Roadmap

The local multi-agent workbench—including cross-thread context references, seamless handoff, fork/merge-back, `/delegate`, and collaboration MCP—is in place; next up are cross-device access and team collaboration. See the [Roadmap](ROADMAP.md) and [RFC-005](docs/rfcs/005-remote-access-and-evolution.md).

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
