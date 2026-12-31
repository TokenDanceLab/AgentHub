<div align="center">
  <img src="app/desktop-ui/src/assets/agenthub-product-icon-rounded.svg" width="88" alt="AgentHub" />

  # AgentHub

  **Invite AI coding agents into your group chat.** Collaborate with teammates and multiple agents in one workspace around code, diffs, previews, approvals, and artifacts.

  [English](README_EN.md) · [官网](https://hub.tokendancelab.com/) · [快速上手](docs/developer-quickstart.md) · [文档](docs/README.md) · [路线图](ROADMAP.md) · [参与贡献](CONTRIBUTING.md)

  [![CI](https://img.shields.io/github/actions/workflow/status/TokenDanceLab/agenthub/checks.yml?branch=master&style=flat-square&label=CI)](https://github.com/TokenDanceLab/agenthub/actions/workflows/checks.yml)
  [![Stars](https://img.shields.io/github/stars/TokenDanceLab/agenthub?style=flat-square)](https://github.com/TokenDanceLab/agenthub/stargazers)
  [![License](https://img.shields.io/badge/license-Apache--2.0-lightgrey?style=flat-square)](LICENSE)
</div>

## 快速开始

### 1. 运行本地演示

在 [GitHub Releases](https://github.com/TokenDanceLab/agenthub/releases) 查找 **v0.1.0-rc.1**。这是 AgentHub v2 架构下的首个本地工作台预发布，版本仍为 0.x。若暂未列出，可[从源码运行工作台](#workbench-source)。[多人协作栈](#collaboration)保留在源码中，不随本次 RC 分发。

启动演示需要 Git，运行示例检查并完成交付还需要 Go 1.22+。按[下载与校验指南](docs/developer-quickstart.md#workbench-rc)核对 `SHA256SUMS` 后解压。

| 平台 | 启动演示 |
|---|---|
| Windows x64 | 双击 `Desktop Demo.cmd`（需要 WebView2）或 `Browser Demo.cmd` |
| Linux x64 | 在解压目录运行 `./agenthub demo`，用浏览器打开工作台 |

脚本会在临时 Git 仓库里修正问候语，无需 API Key、Docker 或数据库服务。逐项批准创建和删除文件，在 **Diff** 审阅改动，再到 **Checks & Delivery** 点 **Run go-test**。通过后选 **Branch**，依次点 **Approve** 和 **Deliver**，把这次修订交付到新分支。

![AgentHub 离线演示中，检查已通过，右侧显示 greet.go 的差异](docs/releases/workbench.png)

<a id="workbench-source"></a>
#### 从源码运行工作台

安装 Git、Go 1.27.3+、Node.js 24+ 和 pnpm 10.32.1。

```sh
git clone https://github.com/TokenDanceLab/agenthub.git
cd agenthub
pnpm --dir ui install --frozen-lockfile
pnpm --dir ui build
pnpm --dir ui run bundle
go run ./engine/cmd/agenthub demo
```

在 Windows 上使用 MyGo 桌面窗口时，将最后一行换成 `go run ./shell --demo`。详见[本地工作台演示](docs/developer-quickstart.md#workbench-demo)。

使用[自己的 Git 仓库](docs/developer-quickstart.md#使用自己的-git-仓库)时，运行 `go run ./shell` 选择仓库，或运行 `go run ./engine/cmd/agenthub serve --allow <仓库根目录>`。工作台不内置模型，也不绑定特定 SDK。在 **New Work** 选择已安装的运行器，或[离线试用可选的外部 ACP 运行器 tdagent](docs/developer-quickstart.md#试用-tokendance-agent)。

<a id="collaboration"></a>
### 2. 从本地源码启动（开发 / 自托管协作）

群聊、团队审批和自托管 Hub 使用独立的协作栈。以下步骤从仓库根目录开始，本地工作台用户可跳过。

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

## 为什么做 AgentHub

- **本地审阅** — 每项工作都有独立的 Git 工作树。浏览器和 Windows 桌面端共用一套界面，检查、批准和交付都对应你审阅的那一版改动。
- **群聊协作** — 在协作栈的单聊或群聊中直接 `@Agent` 派发任务，在同一条消息流里审阅差异、查看预览、审批敏感操作和分享产物。
- **并行执行** — 协作栈的 `daemon` 可为并行任务分配独立工作树（`worktreeIsolation: true`），持久化的事件流可供回放。
- **运行器与自托管** — 协作栈支持通过 ACP 驱动 **Claude Code**、**Codex** 和 **OpenCode**，也支持直连 **OpenAI** / **Anthropic** API。团队可用 Docker 自托管 Hub，并通过 OIDC 登录。

## 仓库结构

| 目录 | 说明 |
|---|---|
| `desktop/` | 纯 Go 桌面应用宿主（内嵌本地 `daemon`，零外部 sidecar） |
| `daemon/` | 本地执行引擎：Git Worktree 隔离、ACP / 直连 SDK 适配、SQLite 事件存储 |
| `server/` | 可自托管的协作服务端：多人 IM、设备路由、审批状态机与审计 |
| `app/` | React 19 + TypeScript 前端工作区（`web`、`desktop-ui`、`workbench`、`shared`） |
| `pkg/` | Go 公共基础包 |
| `api/` | OpenAPI 与 WebSocket 协议契约 |
| `engine/` | 本地工作台的 CLI、执行与验证引擎，负责进程树监督、ACP / CLI 驱动与受控 Git 交付 |
| `ui/` | 浏览器和桌面端共用的本地工作台 WebUI |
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
