<div align="center">
  <img src="docs/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **本地优先、Harness 无关的开源智能体开发工作台（ADE）**

  接入任意编程 Harness，随时切换。放手让多个自主智能体在独立 Git 工作树中并行开发、自检收敛，并一键交付干净分支。

  [体验交互工作台](https://hub.tokendancelab.com/zh/#preview) · [下载桌面端](https://github.com/TokenDanceLab/agenthub/releases) · [快速上手](docs/developer-quickstart.md) · [文档](docs/README.md) · [参与贡献](CONTRIBUTING.md) · [English](README_EN.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

![AgentHub 工作台界面](docs/releases/workbench.png)

## 接入任意 Harness，独立工作树并行推进

在桌面端或浏览器打开本地仓库，把多个目标同时交给不同的自主智能体。每个任务独占独立 Git 工作树与分支，互不干扰；你可以按任务擅长方向与成本，在 Claude Code、Codex、DeepSeek、Antigravity、Pi、TokenDance Agent 或任意自定义 [ACP / CLI Harness](docs/reference/harnesses.md) 间随时切换。

智能体拿到完整上下文与执行空间，自行读码、改写并推进实现；想亲手调整几行时，直接打开对应工作树编辑，随后重新捕获为新修订并重新运行检查，无缝汇入交付流程。

## 自主自检收敛，按需介入并一键交付

智能体在工作树内自主编写代码并跑测试收敛；进入交付前，在工作台执行绑定精确内容指纹的检查，确保不拿过期产物进入分支。

常规只读查询自动放行，工作树内的常规写入与测试支持按本轮放权减少打断，高风险或越界操作由护栏按次把关；你只需把握方向，按需展开 Unified 或 Split 差异查看关键改动。检查通过并确认后，一键交付到新的本地分支准备 Pull Request，或直接应用到干净的目标分支；写入中断时，引擎会先只读核对 Git 现场再决定下一步。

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
