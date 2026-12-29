<div align="center">
  <img src="app/desktop/src/assets/agenthub-product-icon-rounded.svg" width="96" alt="AgentHub" />

  # AgentHub

  把 AI Agent 当队友一样拉进群聊。真人好友与多个 AI Agent 在同一个 IM 工作台里围绕代码、Diff、Preview、审批与产物协作——消息就是任务流，聊天就是工作台。

  [English](README_EN.md) · [官网](https://hub.tokendancelab.com/) · [快速上手](docs/developer-quickstart.md) · [产品宣传片](#产品宣传片) · [架构](docs/architecture.md) · [路线图](ROADMAP.md) · [API](api/) · [参与贡献](CONTRIBUTING.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/AgentHub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/AgentHub/actions/workflows/checks.yml)
  [![release](https://img.shields.io/github/v/release/TokenDanceLab/AgentHub?style=flat-square)](https://github.com/TokenDanceLab/AgentHub/releases)
  [![stars](https://img.shields.io/github/stars/TokenDanceLab/AgentHub?style=flat-square)](https://github.com/TokenDanceLab/AgentHub/stargazers)
  ![go](https://img.shields.io/badge/go-1.27.3-00ADD8?style=flat-square&logo=go)
  ![react](https://img.shields.io/badge/react-19-61DAFB?style=flat-square&logo=react)
  ![mygo](https://img.shields.io/badge/mygo-pure%20go%20desktop-00ADD8?style=flat-square&logo=go)
  [![license](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](https://github.com/TokenDanceLab/AgentHub/blob/master/LICENSE)
</div>

## 产品定位

AgentHub 是 **IM 优先的多 Agent 协作工作台 + ADE（Agent Development Environment）数据面**：上层让真人与 Builder、Reviewer、Researcher、Deployer 等 AI 队友在共享群聊中协作，底层由本地优先的 Edge 引擎承载并发 Git Worktree 隔离、统一 Runtime 调度、确定性审批与持久化事件流。

## 产品宣传片

[![AgentHub 产品宣传片](https://github.com/TokenDanceLab/AgentHub/releases/download/promo-v1/agenthub-promo-cover.png)](https://github.com/TokenDanceLab/AgentHub/releases/tag/promo-v1)

42 秒产品宣传片：从群聊 `@Agent`、多 Agent 协作，到统一 Runtime、批量审批与产物 Preview。

- [观看 / 下载带 BGM 版（1080p）](https://github.com/TokenDanceLab/AgentHub/releases/download/promo-v1/agenthub-promo.mp4)
- [观看 / 下载无 BGM 版（保留 SFX，1080p）](https://github.com/TokenDanceLab/AgentHub/releases/download/promo-v1/agenthub-promo-nobgm.mp4)

> 宣传片录制于早期预览版本（v1 演示数据）；当前 v2 主线已移除生产 Demo 模式，所有路径直连真实数据面。

## 核心特性

- **IM 形态多 Agent 协作** — 单聊、群聊、`@Agent`，围绕 Diff、Preview、审批与产物在同一条任务流里推进工作
- **ADE 数据面与 Git Worktree 隔离** — 一等公民 Git Worktree 管理器与 Run 级工作树隔离，并发多 Agent 互不踩踏；支持 `Thread → Turn → Item` 事件归一化投影
- **双接缝 Runtime 引擎** — **ACP** 统一驱动 Claude Code、Codex、OpenCode + **Direct SDK**（OpenAI / Anthropic），无脆弱 CLI stdout 解析器
- **零 Sidecar 纯 Go 桌面端 + Web** — MyGo（`CGO_ENABLED=0`）同进程内嵌 `edge-server/embedded`，单二进制交付，零外部 sidecar 监管；Web 提供同源 HttpOnly 会话工作台
- **可自托管的 Hub 控制面** — `hub-server` 负责 Account OIDC 身份、多人 IM、多端同步、设备路由、确定性审批状态机与审计，永不执行模型 Turn；本地执行不依赖 Hub
- **清晰的身份与权限边界** — Account 身份与产品会话严格隔离，ACP 无审批方默认 fail-closed 拒绝。详见 [身份契约](docs/architecture/auth-identity.md)

## 架构总览

```text
┌──────────────────────────────────────────────────────────────────────┐
│  Thin UI Surface（React 19 + assistant-ui + TanStack Query）          │
│  • Desktop：MyGo 纯 Go 宿主（CGO_ENABLED=0，同进程内嵌 Edge）          │
│  • Web：浏览器工作台（同源 HttpOnly Hub 会话 + 共享 Hub 事件响应器）    │
└──────────────────────────┬──────────────────────────┬────────────────┘
                           │                          │
                           ▼                          ▼
┌────────────────────────────────────┐  ┌────────────────────────────────────┐
│  Edge Server（ADE 数据面，Go）       │◄─┤  Hub Server（协作控制面，Go）       │
│  • 同进程嵌入 desktop-shell 或独立跑 │  │  • Account OIDC / 多人 IM / 群聊   │
│  • Git Worktree 并发隔离            │  │  • 设备配对中继与路由 Outbox       │
│  • 双接缝 Runtime：ACP + Direct SDK │  │  • 确定性审批状态机（意图/回执分离） │
│  • SQLite 事件日志与 Item 归一化     │  │  • 审计与配额（永不执行模型 Turn）   │
└────────────────────────────────────┘  └────────────────────────────────────┘
```

## 技术栈

| 层 | 技术 |
|---|---|
| Desktop | MyGo（Pure Go, `CGO_ENABLED=0`）· 内嵌 `edge-server/embedded` · React 19 · TypeScript · Vite |
| Web | React 19 · TypeScript · Vite · `assistant-ui` · TanStack Query |
| 后端 | Go 1.27.3 · PostgreSQL 18.6 · Redis 7 · SQLite |

## 仓库结构

| 目录 | 说明 |
|---|---|
| `desktop-shell` | MyGo 纯 Go 桌面宿主：WebView + typed IPC、同进程内嵌 Edge、OIDC loopback、OS keyring |
| `edge-server` | ADE 本地执行引擎：`embedded` 公开入口、Git Worktree 隔离、ACP/SDK 双接缝、SQLite 事件日志与 `Item` 归一化 |
| `hub-server` | Hub 控制面 API：OIDC、会话、IM、项目、任务、路由 Outbox、确定性审批状态机与审计 |
| `app/desktop` | MyGo Desktop 前端渲染器（经单一桥接 `desktopHost.ts` 对接宿主） |
| `app/web` | Hub-only 浏览器工作台 |
| `app/workbench` | 领域化工作台壳（`@agenthub/workbench`，单向依赖 `shared`） |
| `app/shared` | 共享 UI、类型、Hub REST 客户端与共享 Hub 事件响应器 |
| `pkg` | Hub/Edge 共享 Go 包（`errcode`、`jwtutil`、`testkit` 等，由根 `go.work` 联编） |
| `api` | OpenAPI、WebSocket 事件与 dispatch 契约（SSOT） |
| `docs` | 架构、身份契约、部署/CI 规范与 ADR 决策记录 |

## 快速开始

最小本地启动路径（5 步）。需要 OpenSSL、Docker、Go 1.27.3、Node 24+/corepack、pnpm 10+。

终端 A（基础设施与 Hub）：

```bash
cp .env.example .env
secret="$(openssl rand -hex 32)"
sed -i.bak "s/^AGENTHUB_JWT_SECRET=.*/AGENTHUB_JWT_SECRET=$secret/" .env && rm -f .env.bak
set -a; . ./.env; set +a                   # 1. 复制配置、生成开发 secret 并导出给 Hub 进程
docker compose up -d postgres redis         # 2. 起基础设施（PostgreSQL 18.6 + Redis 7，仅绑 127.0.0.1）
cd hub-server && go run ./cmd/server-hub    # 3. 起 Hub Server（自动跑迁移，API 在 :8080）
```

终端 B（前端与桌面构建）：

```bash
cd app && corepack pnpm install             # 4. 安装前端依赖
corepack pnpm dev                           # 5. 启动 Desktop Vite（:5173）；Web 用 corepack pnpm dev:web
```

需要打包单文件纯 Go 桌面端时，运行 `make fe-build && make build-desktop`（同步前端静态产物并执行 `release_bundle` 校验后编译 `bin/agenthub-desktop`）。

`.env.example` 不提供可复用 JWT secret；Windows PowerShell 命令、OIDC 接入与 Edge 独立调试见 [docs/developer-quickstart.md](docs/developer-quickstart.md)。生产部署与必填变量见 [docs/architecture/deployment-and-ci.md](docs/architecture/deployment-and-ci.md)。

## 开发与文档

| 入口 | 说明 |
|---|---|
| [docs/developer-quickstart.md](docs/developer-quickstart.md) | 本地最短启动路径与验证命令 |
| [docs/architecture.md](docs/architecture.md) | 系统架构与 ADE 数据面设计 |
| [ROADMAP.md](ROADMAP.md) | 长期演进路线图 |
| [docs/decisions.md](docs/decisions.md) | 关键架构决策记录（ADR） |
| [docs/README.md](docs/README.md) | 文档总导航 |
| [AGENTS.md](AGENTS.md) | 项目工程边界、门禁与协作规范（SSOT） |

## 贡献与贡献者

欢迎提交 Issue、讨论与 Pull Request。贡献流程、Commit 规范与验证要求见 [CONTRIBUTING.md](CONTRIBUTING.md)；安全问题请按 [SECURITY.md](SECURITY.md) 私下报告。

<a href="https://github.com/TokenDanceLab/AgentHub/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=TokenDanceLab/AgentHub" alt="AgentHub Contributors" />
</a>

## License

Apache-2.0. See [LICENSE](LICENSE).
