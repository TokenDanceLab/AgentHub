<div align="center">
  <img src="docs/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **开源多 Agent 协作中心——从个人智能体工作台，走向人与 Bot 共处的 Agent IM**

  把 Claude Code、Codex、Antigravity、Pi、TokenDance Agent 与任意自研 Agent / Bot 接入同一个工作台。今天用它并行驱动多个智能体完成代码、文档、科研、数据与创作任务；明天沿同一架构自然延伸到跨设备接续、团队共享会话与 `@Agent` / `@Bot` 协作 IM。

  [体验交互工作台](https://hub.tokendancelab.com/zh/#preview) · [下载桌面端](https://github.com/TokenDanceLab/agenthub/releases) · [用户指南](docs/user/getting-started.md) · [源码开发](docs/developer-quickstart.md) · [全部文档](docs/README.md) · [English](README_EN.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

![AgentHub 工作台界面](docs/releases/workbench.png)

## 一个 Hub，接入你的全部 Agent 与 Bot

在桌面端或浏览器里统一调度多个 Agent 与 Bot，不再为每个模型切换独立终端或网页窗口。你可以按任务特点在 Claude Code、Codex、Antigravity、Pi、TokenDance Agent 或任意自定义 [ACP / CLI Agent](docs/user/agents-and-bots.md) 之间随时切换。

- **边跑边排队**：Agent 运行期间输入框保持可用，可随时补充后续指令进入持久化队列，当前轮次结束后自动接续执行。
- **结构化工作日志**：工具调用、文件读写与推理步骤默认折叠为可滚动的工作流卡片，主对话只留结论与关键产物。
- **按线程设定自主度**：在 `Supervised`、`Auto-edit` 与 `Full access` 之间切换。常规读写直接推进，越界或高风险操作由权限卡按次确认。

## 不止写代码，面向任意工作目录与真实产物

打开任意文件夹就能直接开始——代码仓库、多仓库工作区、论文与资料目录、数据表格目录，或直接使用内置 Scratch 临时区。无需先初始化 Git，也不必填写前置表单。

- **通用文件与产物预览**：右侧工作区检查器支持浏览目录树，直接预览 Markdown、代码、PDF、Word（`.docx`）、Excel（`.xlsx`）、PowerPoint（`.pptx`）、CSV/TSV 表格与图片，详见[工作区与文件预览](docs/user/workspaces-and-files.md)。
- **代码仓库按需解锁工程能力**：识别到 Git 仓库后，自动提供原地 `Local` / 独立 `Worktree` 切换、实时工作区 Diff、自定义 `agenthub.json` 检查与一键分支交付，详见[Git 工作树与交付](docs/user/git-and-delivery.md)。

[在线体验交互工作台](https://hub.tokendancelab.com/zh/#preview) · [3 分钟上手](docs/user/getting-started.md) · [从源码构建](docs/developer-quickstart.md#workbench-demo)

## 从个人工作台，演进到人与 Bot 共处的 Agent IM

AgentHub 以个人多 Agent 桌面工作台起步，沿六阶段演进路线逐步生长为跨设备、多人与多智能体共处的协作 IM：

1. **个人多 Agent 工作台（当前主线）**：单人多会话并行驱动各类 Agent 与 Bot，零云端依赖即可独立运行。
2. **跨设备与多环境**：离开电脑后用手机、平板或浏览器继续追踪进度、审批高风险操作，并在多台个人电脑与远程主机间无缝切换。
3. **团队共享会话与 `@Agent` IM**：通过 Connect 配对与无状态端到端加密 Relay 连接不同成员的智能体，在好友和群组对话中直接 `@Agent` / `@Bot` 发起协作，由目标引擎核验权限并只分享授权结果。

详细里程碑见[路线图](ROADMAP.md)，协议与权限边界见 [RFC-005](docs/rfcs/005-remote-access-and-evolution.md)。

## 文档与参与贡献

- **终端用户**：从[用户指南](docs/user/getting-started.md)开始；查看[文档总览](docs/README.md)按需检索。
- **贡献者与 Coding Agent**：阅读[架构地图](docs/architecture.md)、[开发快速上手](docs/developer-quickstart.md)、[贡献指南](CONTRIBUTING.md)与[仓库规则](AGENTS.md)（机器索引见 [llms.txt](llms.txt)）。社区规范与漏洞报告见[行为准则](CODE_OF_CONDUCT.md)和[安全策略](SECURITY.md)。

感谢所有参与 AgentHub 建设的贡献者，特别感谢两位早期共建者：

- [@Johnny-Cheung](https://github.com/Johnny-Cheung) 搭建了早期 Hub 服务端，开发了消息与设备 API、编写协议文档，并参与桌面端与 Web 工作台集成。
- [@Xavier-Trump](https://github.com/Xavier-Trump) 参与了 Web 与桌面工作台开发，完善了 Git Worktree 隔离、Windows 进程树清理与 ACP 连接诊断。

<a href="https://github.com/TokenDanceLab/agenthub/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=TokenDanceLab/agenthub" alt="AgentHub Contributors" />
</a>

## 许可证

[Apache-2.0](LICENSE)
