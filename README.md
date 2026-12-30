<div align="center">
  <img src="app/desktop-ui/src/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **Invite AI coding agents into your group chat.** Collaborate with teammates and multiple agents in one workspace around code, diffs, previews, approvals, and artifacts.

  [English](README_EN.md) · [官网](https://hub.tokendancelab.com/) · [快速上手](docs/developer-quickstart.md) · [文档](docs/README.md) · [路线图](ROADMAP.md) · [参与贡献](CONTRIBUTING.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Release](https://img.shields.io/github/v/release/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/releases)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

<br />

[![AgentHub](https://github.com/TokenDanceLab/agenthub/releases/download/promo-v1/agenthub-promo-cover.png)](https://github.com/TokenDanceLab/agenthub/releases/download/promo-v1/agenthub-promo.mp4)

## 为什么做 AgentHub

- **群聊即工作台** — 在单聊或群聊中直接 `@Agent` 派发任务，围绕代码 Diff、运行预览、敏感操作审批与产物在同一条消息流里协作。
- **并发 Git Worktree 隔离** — 本地执行守护进程（`daemon`）支持按需为并行任务分配独立 Git worktree（`worktreeIsolation: true`），多 Agent 同时改代码互不踩踏，全程事件持久化可回放。
- **统一接入主流 Coding Agent** — 原生通过 ACP 协议驱动 **Claude Code**、**Codex**、**OpenCode**，同时支持直连 **OpenAI** / **Anthropic** API。
- **原生纯 Go 桌面端 + 可自托管服务端** — 桌面端基于纯 Go WebView，单二进制内嵌本地执行引擎，开箱即用；需要团队多人协作时，可用 Docker 一键自托管协作服务端（支持标准 OIDC 登录）。

## 快速开始

### 1. 首次使用（打包桌面端）

想在自己电脑上直接体验，不需要安装 Go、Node.js 或 Docker：从 [GitHub Releases](https://github.com/TokenDanceLab/agenthub/releases) 下载最新正式版（当前为 [`v0.7.1`](https://github.com/TokenDanceLab/agenthub/releases/tag/v0.7.1)，Windows 提供 `x64-setup.exe` / `x64-portable.zip`，Linux 提供 `amd64.deb` / `x86_64.AppImage`，附 `SHA256SUMS` 校验文件），安装或解压运行即可使用内嵌本地 `daemon` 的单人工作台（接入自托管协作服务端见 [开发快速上手](docs/developer-quickstart.md)）。

想体验新工作台，可以从 `master` 源码运行[本地演示](docs/developer-quickstart.md#workbench-demo)。在浏览器或 MyGo 桌面窗口里审阅改动、运行 Go 测试，再交付到临时 Git 仓库。演示使用预设脚本，无需 API Key。正式版 `v0.7.1` 尚未包含这个入口。

### 2. 从本地源码启动（开发 / 自托管协作）

环境要求：Go 1.27.3+、Node.js 24+、`pnpm` 10.32.1（见 `app/package.json` `packageManager`）、Docker（启动本地 PostgreSQL 与 Redis）。

先确认 `pnpm` 可用（Node.js 25+ 不再随安装包捆绑 `corepack`，直接通过 `npm` 安装即可）：

```bash
# 若 pnpm --version 已输出 10.x，可跳过安装步骤
npm install -g pnpm@10.32.1    # 或在 Node.js 24 上使用：corepack enable && corepack prepare pnpm@10.32.1 --activate
pnpm --version
```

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
# 3. 启动前端开发服务（Desktop :5173，Web 用 pnpm dev:web :5174）
cd app && pnpm install
pnpm dev
```

可选：在**仓库根目录**从源码构建单二进制桌面应用（输出 `bin/agenthub-desktop`，纯本地内嵌 `daemon` 运行；连接自托管 Server 需按快速上手配置地址与 OIDC）：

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
| `engine/` | 新一代本地执行与验证引擎（`master` 主干开发中）：SQLite WAL、进程树监督、ACP / CLI 驱动与受控 Git 交付 |
| `ui/` | 独立审阅工作台前端（`master` 主干开发中，配合 `engine/` 使用） |
| `shell/` | 内嵌本地引擎与审阅工作台的 MyGo 桌面宿主 |

## 文档导航

| 文档 | 内容 |
|---|---|
| [docs/developer-quickstart.md](docs/developer-quickstart.md) | 本地开发、桌面打包与常见排障（[English](docs/developer-quickstart.en.md)） |
| [docs/architecture.md](docs/architecture.md) | 系统架构与分层设计 |
| [docs/runtime-adapters.md](docs/runtime-adapters.md) | ACP / SDK 适配、Worktree 隔离与任务生命周期 |
| [docs/architecture/deployment-and-ci.md](docs/architecture/deployment-and-ci.md) | 环境变量、Docker 自托管部署与 CI 检查 |
| [AGENTS.md](AGENTS.md) | 工程边界、开发与验证规范 |

## 参与贡献

欢迎提交 Issue、建议与 Pull Request，贡献流程见 [CONTRIBUTING.md](CONTRIBUTING.md)，行为准则见 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)；安全漏洞请按 [SECURITY.md](SECURITY.md) 私下报告。

感谢两位早期贡献者和所有参与 AgentHub 开发的伙伴。

- [@Johnny-Cheung](https://github.com/Johnny-Cheung) 开发了早期 Hub 服务端、消息与设备 API，编写了接口文档，并参与桌面聊天和 Web 工作台的集成。
- [@Xavier-Trump](https://github.com/Xavier-Trump) 参与了 Web 和桌面工作台开发，改进了 Git 工作树隔离、Windows 子进程回收和 ACP 连接诊断。

<a href="https://github.com/TokenDanceLab/agenthub/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=TokenDanceLab/agenthub" alt="AgentHub Contributors" />
</a>

## License

[Apache-2.0](LICENSE)
