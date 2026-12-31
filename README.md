<div align="center">
  <img src="docs/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **本地优先、多 Harness 支持的开源智能体开发工作台**

  接入任意编程 Harness，随时切换。打开任意本地目录或 Git 仓库，按需在原地或独立 Worktree 中让多个自主智能体并行开发、实时核对差异并一键交付干净分支。

  [体验交互工作台](https://hub.tokendancelab.com/zh/#preview) · [下载桌面端](https://github.com/TokenDanceLab/agenthub/releases) · [快速上手](docs/developer-quickstart.md) · [文档](docs/README.md) · [参与贡献](CONTRIBUTING.md) · [English](README_EN.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

![AgentHub 工作台界面](docs/releases/workbench.png)

## 接入任意 Harness，原地与独立工作树随需切换

在桌面端或浏览器打开任意本地目录——单 Git 仓库、包含多个独立子仓的工作区父目录，或普通非 Git 文件夹（亦可使用内置 Scratch 临时区）。你可以按任务擅长方向与成本，在 Claude Code、Codex、DeepSeek、Antigravity、Pi、TokenDance Agent 或任意自定义 [ACP / CLI Harness](docs/reference/harnesses.md) 间随时切换。

单线程快速修改或调研直接在原地（`Local`）运行，同目录写操作自动串行防踩踏；并行推进多项改动时，一键切至独立 `Worktree`（支持自定义外部工作树目录、基线分支与分支前缀），互不干扰。

## 自主自检收敛，实时差异与一键交付

按线程自选自主度（`Supervised` / `Auto-edit` / `Full access`）：默认 `Auto-edit` 自动放行只读与工作区内常规写入，高风险或越界操作由护栏按次把关。

右侧实时展示工作区 Unified / Split 差异（无需手动捕获，多仓可按子仓切换），并按需运行项目 `agenthub.json` 自定义检查或内置模板。确认无误后，Worktree 线程可一键创建本地分支准备 Pull Request，或确认后应用到干净的目标分支；写入中断时，引擎先只读核对 Git 现场再决定下一步。

[在线体验交互工作台](https://hub.tokendancelab.com/zh/#preview) · [本地离线试用](docs/developer-quickstart.md#workbench-rc) · [从源码运行](docs/developer-quickstart.md#workbench-demo)

## 从本机工作台到跨设备与团队协同

我们的长期目标是让智能体在你的开发机上持续推进，你离开电脑后也能用手机或平板随时追踪进展、按需介入，并把选定成果分享给同伴。每台机器上的 Engine 独立管理本地工作树、私有会话与执行回执，本机工作台零云端依赖即可独立运行。

[演进路线](ROADMAP.md)与 [RFC-005](docs/rfcs/005-remote-access-and-evolution.md) 从多设备接续延伸到多台远程开发机与团队协同：通过 Connect 配对设备、无状态 Relay 转发端到端加密通道（提供托管与自托管选项），团队成员可在共享会话中通过 `@Agent` 发起任务，由目标引擎核验权限并只分享授权结果。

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
