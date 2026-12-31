<div align="center">
  <img src="docs/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **面向多 Agent 时代的本地优先编码工作台与跨环境协同平台。**

  在隔离的 Git 工作树中并行驱动多个 Coding Agent，在同一工作区完成对话、代码审阅、自动化检查与安全交付；并沿统一架构向跨设备操控、多环境中心中继（Relay）与 `@Agent` 群组协作自然演进。

  [English](README_EN.md) · [官网](https://hub.tokendancelab.com/) · [快速上手](docs/developer-quickstart.md) · [架构与 RFC](docs/rfcs/README.md) · [路线图](ROADMAP.md) · [参与贡献](CONTRIBUTING.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

![AgentHub 工作台界面](docs/releases/workbench.png)

## 产品理念与架构愿景

现代软件开发正在从「一个人配一个助手」演进为「一个人同时编排多台设备上的多个专业 Agent，并把授权结果分享给团队」。AgentHub 坚持一套清晰的端云边界：**执行、私有会话与审批留在每台机器各自的 Engine；远程连接、中继路由与共享消息由可自托管的统一接入层承载。**

- **本地优先的多 Agent 工作台（Local-First ADE）** — 单一 Go 引擎同进程驱动桌面端与浏览器工作台，零外部数据库依赖即可开箱运行。每个任务独占隔离 Git 工作树与受监管进程树，断网或无中继时本机工作台始终独立可用。
- **审阅优先，确定性交付** — 每一次 Diff、自动化检查与人工批准都绑定到精确的内容指纹。文件发生任何变动都会触发重新核验，支持一键交付到干净的 PR 分支或安全应用到本地分支，异常中断后也能只读探测并准确恢复。
- **开放的 Harness 生态** — 通过通用 ACP 与 CLI 协议原生驱动 **Claude Code**、**Codex**、**OpenCode**、**Antigravity**、**Pi**、**TokenDance Agent** 以及任意自定义 Agent 工具，也可将终端或 IDE 中的外部改动直接纳入同一检查与交付流程。
- **跨设备、多环境与中心中继（Connect + Relay）** — 桌面、手机、平板与 Web 客户端可通过官方托管或自托管的 `Connect` 与 `Relay` 按目标 Engine 接通个人电脑和远程开发机。中继只做鉴权与双向事件转发，不存私有会话正文，不代执行任务。
- **面向协作的共享会话（IM + `@Agent`）** — 在好友会话与群组协作中 `@Agent` 发起任务，由目标 Engine 独立核验权限并在本机执行，仅将获准共享的结果回传群聊，兼顾团队透明与个人数据主权。

```text
桌面工作台（本机直连 · 远程切换）   手机与平板（看进度 · 响审批）   Web 客户端（好友 · 群组协作）
   │                                       │                               │
   │ 本机直连（不依赖云服务）                └─────────── HTTPS / WSS ───────┘
   │                                                       ▼
   │                         ┌────────────────────────────────────────────────────────┐
   │                         │  AgentHub Cloud（官方托管或自托管 · 统一鉴权与路由）      │
   │                         │  Connect（配对/发现） · Relay（无状态转发） · IM（共享）  │
   │                         └────────────────────────────┬───────────────────────────┘
   │                                         主机主动发起 WSS · 双向 RPC 与事件流
   ▼                                                      ▼
个人电脑 Engine（SQLite + 工作树）         远程开发机 / 云端主机 Engine（私有会话 · 执行 · 审批）
```

## 快速开始

### 下载安装

前往 [GitHub Releases](https://github.com/TokenDanceLab/agenthub/releases) 获取最新安装包，解压后直接运行：

- **桌面端**：打开 `agenthub-desktop`，选择本地 Git 仓库即可开始。
- **CLI / 浏览器**：运行 `agenthub serve --allow <仓库路径>` 或 `agenthub demo` 在浏览器中打开工作台。

详细安装、校验与运行器配置见 [开发快速上手](docs/developer-quickstart.md)。

### 从源码构建

需要 Git、Go 1.27.3+、Node.js 24+ 与 `pnpm` 10.32.1：

```sh
git clone https://github.com/TokenDanceLab/agenthub.git
cd agenthub
pnpm --dir ui install --frozen-lockfile && pnpm --dir ui build && pnpm --dir ui run bundle

# 启动浏览器工作台
go run ./engine/cmd/agenthub demo
# 或启动原生桌面端
go run ./shell
```

## 演进路线与代码结构

AgentHub 按复杂度梯度分六步推进：**单机 ADE → 单用户多设备 → 单用户多环境 → 中心化 Relay → 多用户 IM → 多用户 Agent IM**。每一阶段都可独立使用，详细设计见 [RFC-005](docs/rfcs/005-remote-access-and-evolution.md) 与 [ROADMAP.md](ROADMAP.md)。

| 目录 | 职责 |
|---|---|
| `engine/` | 本地引擎与 CLI：SQLite WAL 存储、进程树监督、ACP / CLI Harness 驱动、内容指纹与受控 Git 交付 |
| `ui/` | 桌面端与浏览器共用的 React 19 + TypeScript 工作台界面 |
| `shell/` | 纯 Go MyGo 原生桌面宿主，同进程内嵌 `engine/embedded` 与构建产物 |
| `pkg/` | 跨模块共享的 Go 基础包（路径边界、工作树管理、跨平台进程树） |

## 文档与设计上下文

| 文档 | 内容 |
|---|---|
| [docs/developer-quickstart.md](docs/developer-quickstart.md) | 本地运行、热更新、Harness 配置与打包指南（[English](docs/developer-quickstart.en.md)） |
| [docs/rfcs/README.md](docs/rfcs/README.md) | AgentHub v2 核心设计 RFC（存储、Harness 协议、指纹交付、UI 宿主与六阶段演进） |
| [docs/architecture.md](docs/architecture.md) | 运行架构、模块契约与恢复语义 |
| [docs/decisions.md](docs/decisions.md) | 架构决策记录（ADR） |
| [AGENTS.md](AGENTS.md) | 开发边界、验证命令与贡献纪律 |
| [docs/README.md](docs/README.md) | 完整文档导航 |

## 参与贡献

欢迎提交 Issue、讨论与 Pull Request。开发前请先阅读 [CONTRIBUTING.md](CONTRIBUTING.md) 与 [docs/rfcs/README.md](docs/rfcs/README.md)，社区准则与安全报告见 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) 和 [SECURITY.md](SECURITY.md)。

感谢所有参与 AgentHub 建设的贡献者，特别感谢两位早期共建者：

- [@Johnny-Cheung](https://github.com/Johnny-Cheung) 搭建了早期 Hub 服务端，开发了消息与设备 API、编写协议文档，并参与桌面端与 Web 工作台集成。
- [@Xavier-Trump](https://github.com/Xavier-Trump) 参与了 Web 与桌面工作台开发，完善了 Git Worktree 隔离、Windows 进程树清理与 ACP 连接诊断。

<a href="https://github.com/TokenDanceLab/agenthub/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=TokenDanceLab/agenthub" alt="AgentHub Contributors" />
</a>

## 许可证

[Apache-2.0](LICENSE)
