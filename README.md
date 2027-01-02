<div align="center">
  <img src="docs/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **把多个编码智能体收进一个工作台，让日常开发更省心、更高效。**

  在一个桌面应用或浏览器标签页里同时驱动 Claude Code、Codex、Antigravity、Pi、DeepSeek Harness、[TokenDance Code](https://github.com/TokenDanceLab/tokendance-code)（`tokendance acp`）以及自定义 [ACP / CLI Agent](docs/user/agents-and-bots.md)。打开文件夹，发起任务，在清晰的对话、文件与 Diff 视图里审阅结果。

  [体验交互工作台](https://hub.tokendancelab.com/zh/#preview) · [下载桌面端](https://github.com/TokenDanceLab/agenthub/releases) · [用户指南](docs/user/getting-started.md) · [源码开发](docs/developer-quickstart.md) · [全部文档](docs/README.md) · [English](README_EN.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?event=pull_request&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

![AgentHub 工作台界面](docs/releases/workbench.png)

## 一个工作台，调度你的全部编码智能体

并行推进多个任务，不必在终端和网页之间来回切换。每条线程独立选择 Agent、模型与思考强度，随时切换任务并保留对话、运行记录与工作区。

- **多 Agent 并行编排**：Claude Code、Codex、Antigravity、Pi、DeepSeek Harness、[TokenDance Code](https://github.com/TokenDanceLab/tokendance-code)（`tokendance acp`）与自定义 ACP / CLI Agent 同台协作，每个线程按自己的节奏推进；支持跨 Agent 无感接力（Handoff）、任意回合分支探索（Fork / Merge-back）、`#thread` 跨线程引用与 `/delegate` 子任务委派。
- **边跑边排队**：Agent 运行期间输入框保持可用。后续指令进入持久化队列，当前轮次结束后按顺序自动派发，也可以编辑或取消尚未派发的消息。
- **清晰的推进过程**：工具调用、文件读写与推理步骤收拢为可折叠的工作流卡片，对话区保留结论和关键产物；实时 Diff 与文件预览让审阅更高效。
- **按线程设定自主度**：按任务选择 `Supervised`、`Auto-edit` 或 `Full access`，需要你决定时直接在对话中处理；项目设置、线程历史和运行记录保存在本机（详见[安全模型](docs/architecture/security.md)）。

## 任意文件夹，不止代码

打开已授权的任意目录即可开始：代码仓库、多仓工作区、论文和资料目录、数据表格目录，或内置 Scratch 临时区，无需先初始化 Git 仓库。

- **文件浏览与产物预览**：右侧检查器支持 Markdown、代码、PDF、Word（`.docx`）、Excel（`.xlsx`）、PowerPoint（`.pptx`）、CSV/TSV 和图片，详见[工作区与文件预览](docs/user/workspaces-and-files.md)。
- **Git 工程能力**：检测到 Git 仓库后可切换 `Local` / `Worktree`，用独立 worktree 隔离并行线程，查看实时工作区 Diff，运行 `agenthub.json` 检查并交付分支，详见[Git 工作树与交付](docs/user/git-and-delivery.md)。

[在线体验交互工作台](https://hub.tokendancelab.com/zh/#preview) · [3 分钟上手](docs/user/getting-started.md) · [从源码构建](docs/developer-quickstart.md#workbench-demo)

## 路线图

现在已具备完整的多 Agent 本地工作台、跨线程上下文流转、无感接力（Handoff）、分支探索（Fork / Merge-back）、`/delegate` 委派与协作 MCP；接下来推进跨设备安全访问与团队协作。详见[路线图](ROADMAP.md)与 [RFC-005](docs/rfcs/005-remote-access-and-evolution.md)。

## 文档与参与贡献

- **终端用户**：从[用户指南](docs/user/getting-started.md)开始；按需查看[文档总览](docs/README.md)。
- **贡献者与 Coding Agent**：阅读[架构地图](docs/architecture.md)、[开发快速上手](docs/developer-quickstart.md)、[贡献指南](CONTRIBUTING.md)与[仓库规则](AGENTS.md)（机器索引见 [llms.txt](llms.txt)）。社区规范与漏洞报告见[行为准则](CODE_OF_CONDUCT.md)和[安全策略](SECURITY.md)。

感谢所有参与 AgentHub 建设的贡献者，特别感谢两位早期共建者：

- [@Johnny-Cheung](https://github.com/Johnny-Cheung) 搭建了早期 Hub 服务端，开发了消息与设备 API、编写协议文档，并参与桌面端与 Web 工作台集成。
- [@Xavier-Trump](https://github.com/Xavier-Trump) 参与了 Web 与桌面工作台开发，完善了 Git Worktree 隔离、Windows 进程树清理与 ACP 连接诊断。

<a href="https://github.com/TokenDanceLab/agenthub/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=TokenDanceLab/agenthub" alt="AgentHub Contributors" />
</a>

## 许可证

[Apache-2.0](LICENSE)
