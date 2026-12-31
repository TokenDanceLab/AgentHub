<div align="center">
  <img src="docs/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **本地优先的多 Agent 编码工作台**

  让一个 Agent 修复缺陷，同时让另一个重构模块。你可以在同一个工作台里查看进度、审阅改动，决定哪些代码进入分支。

  [下载](https://github.com/TokenDanceLab/agenthub/releases) · [快速上手](docs/developer-quickstart.md) · [官网](https://hub.tokendancelab.com/) · [文档](docs/README.md) · [参与贡献](CONTRIBUTING.md) · [English](README_EN.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

![AgentHub 工作台界面](docs/releases/workbench.png)

## 每个任务都有独立的 Git 工作树

在桌面或浏览器里打开仓库，把几个任务分给不同的 Agent。它们各自在自己的分支上工作，你可以随时切换任务，查看每段对话对应的代码差异。想亲手改几行，就在编辑器里打开对应的工作树，改完后回到同一个审阅流程。

按任务选择熟悉的工具。通过 [ACP 或 CLI 配置](docs/reference/harnesses.md)，可以接入 Codex、Claude Code、OpenCode、TokenDance Agent 等运行器。

## 审阅过的代码，才进入分支

检查和批准都对应你看到的那份修订。文件有变化，就重新审阅。你可以把结果交付到新的本地分支，准备提交 Pull Request，也可以直接应用到干净的目标分支。写入中断时，引擎能先核对 Git 里的实际结果，帮你判断下一步。

[在临时仓库里试一次离线任务](docs/developer-quickstart.md#workbench-rc) · [从源码运行](docs/developer-quickstart.md#workbench-demo)

## 从个人工作台到团队协作

我们希望你离开电脑后，仍能用手机查看进度，审阅开发机上的改动，再把选定的成果分享给同伴。每台机器上的 Engine 管理自己的工作树、私有会话与批准记录。本机工作台可以独立运行。

[演进路线](ROADMAP.md)从多设备访问延伸到多台开发机。我们计划用 Connect 配对设备，用 Relay 将请求转发到选定的引擎，提供托管和自托管两种选择。团队成员可以在共享会话中通过 `@Agent` 发起任务，由目标引擎核验权限，只把获准分享的结果带回会话。

## 参与贡献

从[架构地图](docs/architecture.md)找到对应的代码与契约，提交 PR 前请阅读[贡献指南](CONTRIBUTING.md)和[仓库规则](AGENTS.md)。社区交流与漏洞报告分别见[行为准则](CODE_OF_CONDUCT.md)和[安全策略](SECURITY.md)。

感谢所有参与 AgentHub 建设的贡献者，特别感谢两位早期共建者：

- [@Johnny-Cheung](https://github.com/Johnny-Cheung) 搭建了早期 Hub 服务端，开发了消息与设备 API、编写协议文档，并参与桌面端与 Web 工作台集成。
- [@Xavier-Trump](https://github.com/Xavier-Trump) 参与了 Web 与桌面工作台开发，完善了 Git Worktree 隔离、Windows 进程树清理与 ACP 连接诊断。

<a href="https://github.com/TokenDanceLab/agenthub/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=TokenDanceLab/agenthub" alt="AgentHub Contributors" />
</a>

## 许可证

[Apache-2.0](LICENSE)
