<div align="center">
  <img src="app/desktop-ui/src/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **Invite AI coding agents into your group chat.** Collaborate with teammates and multiple agents in one workspace around code, diffs, previews, approvals, and artifacts.

  [English](README_EN.md) · [官网](https://hub.tokendancelab.com/) · [快速上手](docs/developer-quickstart.md) · [文档](docs/README.md) · [路线图](ROADMAP.md) · [参与贡献](CONTRIBUTING.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/AgentHub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/AgentHub/actions/workflows/checks.yml)
  [![Release](https://img.shields.io/github/v/release/TokenDanceLab/AgentHub?style=flat-square)](https://github.com/TokenDanceLab/AgentHub/releases)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/AgentHub?style=flat-square)](https://github.com/TokenDanceLab/AgentHub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

[![AgentHub](https://github.com/TokenDanceLab/AgentHub/releases/download/promo-v1/agenthub-promo-cover.png)](https://github.com/TokenDanceLab/AgentHub/releases/download/promo-v1/agenthub-promo.mp4)

## 为什么做 AgentHub

- **群聊即工作台** — 在单聊或群聊中直接 `@Agent` 派发任务，围绕代码 Diff、运行预览、敏感操作审批与产物在同一条消息流里协作。
- **并发 Git Worktree 隔离** — 本地执行守护进程（`daemon`）支持按需为并行任务分配独立 Git worktree（`worktreeIsolation: true`），多 Agent 同时改代码互不踩踏，全程事件持久化可回放。
- **统一接入主流 Coding Agent** — 原生通过 ACP 协议驱动 **Claude Code**、**Codex**、**OpenCode**，同时支持直连 **OpenAI** / **Anthropic** API。
- **原生纯 Go 桌面端 + 可自托管服务端** — 桌面端基于纯 Go WebView，单二进制内嵌本地执行引擎，开箱即用；需要团队多人协作时，可用 Docker 一键自托管协作服务端（支持标准 OIDC 登录）。

## 快速开始

环境要求：Go 1.27.3+、Node.js 24+（`corepack` / `pnpm`）、Docker（启动本地 PostgreSQL 与 Redis）。

```bash
# 1. 配置本地环境并启动数据库与缓存
cp .env.example .env            # 在 .env 中填入随机 AGENTHUB_JWT_SECRET（≥32 字符，可用 openssl rand -hex 32）
set -a; . ./.env; set +a        # PowerShell 命令见 docs/developer-quickstart.md
docker compose up -d postgres redis

# 2. 启动协作服务端（默认 :8080，未配 OIDC 时以无登录 API 模式启动）
cd server && go run ./cmd/agenthub-server
```

另开终端启动前端开发服务：

```bash
# 3. 启动前端开发服务（Desktop :5173，Web 用 corepack pnpm dev:web :5174）
cd app && corepack enable && corepack pnpm install
corepack pnpm dev
```

可选：在**仓库根目录**构建单二进制桌面应用（输出 `bin/agenthub-desktop`，纯本地内嵌 `daemon` 运行；连接自托管 Server 需按快速上手配置地址与 OIDC）：

```bash
make fe-build && make build-desktop
```

Windows PowerShell 配置、独立调试本地 `daemon`、OIDC 登录及生产自托管请见 [开发快速上手](docs/developer-quickstart.md)。

## 仓库结构

| 目录 | 说明 |
|---|---|
| `desktop/` | 纯 Go 桌面应用宿主（内嵌本地 `daemon`，零外部 sidecar） |
| `daemon/` | 本地执行引擎：Git Worktree 隔离、ACP / 直连 SDK 适配、SQLite 事件存储 |
| `server/` | 可自托管的协作服务端：多人 IM、设备路由、审批状态机与审计 |
| `app/` | React 19 + TypeScript 前端工作区（`web`、`desktop-ui`、`workbench`、`shared`） |
| `pkg/` | Go 公共基础包 |
| `api/` | OpenAPI 与 WebSocket 协议契约 |

## 文档导航

| 文档 | 内容 |
|---|---|
| [docs/developer-quickstart.md](docs/developer-quickstart.md) | 本地开发、桌面打包与常见排障（[English](docs/developer-quickstart.en.md)） |
| [docs/architecture.md](docs/architecture.md) | 系统架构与分层设计 |
| [docs/runtime-adapters.md](docs/runtime-adapters.md) | ACP / SDK 适配、Worktree 隔离与任务生命周期 |
| [docs/architecture/deployment-and-ci.md](docs/architecture/deployment-and-ci.md) | 环境变量、Docker 自托管部署与 CI 检查 |
| [AGENTS.md](AGENTS.md) | 工程边界、开发与验证规范 |

## 参与贡献

欢迎提交 Issue、建议与 Pull Request，贡献流程见 [CONTRIBUTING.md](CONTRIBUTING.md)；安全漏洞请按 [SECURITY.md](SECURITY.md) 私下报告。

<a href="https://github.com/TokenDanceLab/AgentHub/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=TokenDanceLab/AgentHub" alt="AgentHub Contributors" />
</a>

## License

[Apache-2.0](LICENSE)
