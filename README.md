<div align="center">
  <img src="docs/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **在一个桌面应用或浏览器标签页里运行 Claude Code、Codex 和其他编码智能体。**

  打开文件夹，发起任务，查看文件和代码变更。支持 Claude Code、Codex、Antigravity、Pi、TokenDance Agent 以及自定义 [ACP / CLI Agent](docs/user/agents-and-bots.md)。

  [体验交互工作台](https://hub.tokendancelab.com/zh/#preview) · [下载桌面端](https://github.com/TokenDanceLab/agenthub/releases) · [用户指南](docs/user/getting-started.md) · [源码开发](docs/developer-quickstart.md) · [全部文档](docs/README.md) · [English](README_EN.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

![AgentHub 工作台界面](docs/releases/workbench.png)

## 在一个工作台里运行多个 Agent

在桌面端或浏览器里调度本机已安装的编码智能体，不必为每个模型切换终端或网页窗口。每个线程可以选择自己的 Agent、模型、思考强度和自主权限。

- **边跑边排队**：Agent 运行期间输入框保持可用。提交的后续指令进入持久化队列，当前轮次正常结束后按顺序执行。
- **结构化工作日志**：工具调用、文件读写和推理步骤收拢为可折叠、可滚动的工作流卡片，对话区保留结论和关键产物。
- **按线程设定自主度**：可在 `Supervised`、`Auto-edit` 与 `Full access` 之间切换。`Supervised` 对工作区内写入逐次询问，`Auto-edit` 自动放行工作区内读写；`Full access` 会自动批准高风险请求，仅越界路径仍被拒绝。

## 任意文件夹，不止代码

打开已授权的任意目录即可开始：代码仓库、多仓工作区、论文和资料目录、数据表格目录，或内置 Scratch 临时区。不需要先初始化 Git 仓库。

- **文件浏览与产物预览**：右侧检查器支持 Markdown、代码、PDF、Word（`.docx`）、Excel（`.xlsx`）、PowerPoint（`.pptx`）、CSV/TSV 和图片，详见[工作区与文件预览](docs/user/workspaces-and-files.md)。
- **在 Git 仓库中使用工程能力**：检测到 Git 仓库后，可切换 `Local` / `Worktree`、查看实时工作区 Diff、运行 `agenthub.json` 检查并交付分支，详见[Git 工作树与交付](docs/user/git-and-delivery.md)。

[在线体验交互工作台](https://hub.tokendancelab.com/zh/#preview) · [3 分钟上手](docs/user/getting-started.md) · [从源码构建](docs/developer-quickstart.md#workbench-demo)

## 路线图

当前重点是单机多 Agent 工作台。跨设备、团队协作与 `@Agent` IM 的后续阶段见[路线图](ROADMAP.md)和 [RFC-005](docs/rfcs/005-remote-access-and-evolution.md)。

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
