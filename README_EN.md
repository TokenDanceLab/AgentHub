<div align="center">
  <img src="docs/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **A local-first workbench for coding agents.**

  Give each task its own Git worktree. Run agents in parallel, review the exact changes they made, and choose what lands on your branch.

  [Download](https://github.com/TokenDanceLab/agenthub/releases) · [Quickstart](docs/developer-quickstart.en.md) · [Website](https://hub.tokendancelab.com/) · [Docs](docs/README.md) · [Contribute](CONTRIBUTING.md) · [中文](README.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

![AgentHub workbench](docs/releases/workbench.png)

## One worktree per task

Open a repository in the desktop app or browser. Give one agent a failing test and another a refactor. Each works on its own branch. You can open either worktree in your editor, make a change yourself, and bring it back into the same review.

Choose the runner that fits the task. Connect tools such as Codex, Claude Code, OpenCode or TokenDance Agent through [ACP or CLI profiles](docs/reference/harnesses.md). The workbench keeps the task, its conversation and its diff together as you switch between them.

## Review what lands

Run checks against the revision you reviewed. If the files change, AgentHub asks you to review the new revision. Keep the result on a fresh local branch for a pull request, or apply it directly to a clean target branch. If a write is interrupted, the Engine can check Git for the outcome before you proceed.

[Try an offline task](docs/developer-quickstart.en.md#workbench-rc) in a temporary repository or [build from source](docs/developer-quickstart.en.md#workbench-demo).

## From a local workspace to a team

Our goal is to let you leave a task running on your computer, review it from your phone, and share an approved result with your team. Each machine’s Engine owns its worktrees, private sessions and approvals. Local work needs no central service.

The [roadmap](ROADMAP.md) extends that model to multiple devices and development environments. Connect would pair devices and Relay would route traffic to the selected Engine, with hosted and self-hosted options. Team conversations would let people mention `@Agent` and share selected results. The target Engine would still decide which actions are allowed.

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
