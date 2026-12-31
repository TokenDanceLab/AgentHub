# 开发快速上手

> English version: [developer-quickstart.en.md](developer-quickstart.en.md) · 规则、边界与证据纪律见 [../AGENTS.md](../AGENTS.md) · 架构见 [architecture.md](architecture.md) · Runtime 适配与生命周期见 [runtime-adapters.md](runtime-adapters.md)。

<a id="workbench-rc"></a>
## 试用本地工作台预发布包

在 [GitHub Releases](https://github.com/TokenDanceLab/agenthub/releases) 查找 [v0.1.0-rc.1](releases/v0.1.0-rc.1.md)。这是采用 AgentHub v2 架构的首个本地工作台 RC，版本仍为 0.x。若尚未列出，可[从源码运行演示](#workbench-demo)。[多人协作栈](#环境配置)需另从源码启动。

从同一版本下载对应的压缩包和 `SHA256SUMS`。两包都含内嵌的 WebUI 和许可文件。二进制文件未经签名。本次不提供 macOS 包或 Linux 原生桌面端。

| 平台 | 压缩包 | 解压后的入口 |
|---|---|---|
| Windows x64 | `agenthub-0.1.0-rc.1-windows-amd64.zip` | `agenthub.exe`（CLI）和 `agenthub-desktop.exe`（桌面端） |
| Linux x64 | `agenthub-0.1.0-rc.1-linux-amd64.tar.gz` | `agenthub`（CLI） |

在下载目录运行对应命令。将输出与 `SHA256SUMS` 中同名文件的 SHA-256 值逐位比对，忽略大小写。条目缺失或不符时请停止，确认一致后再解压。

```powershell
(Get-FileHash .\agenthub-0.1.0-rc.1-windows-amd64.zip -Algorithm SHA256).Hash
```

```sh
sha256sum agenthub-0.1.0-rc.1-linux-amd64.tar.gz
```

启动演示需要在 `PATH` 中找到 Git（建议 2.40+）。`go-test` 和 `go-vet` 分别调用本机的 `go test ./...` 和 `go vet ./...`，示例模块要求 Go 1.22+。没有 Go 也能看差异，但至少要通过一项检查才能批准交付。演示无需 Node.js、pnpm、Docker、数据库服务或模型凭据。

- **Windows** 解压后双击 `Desktop Demo.cmd`（需要 WebView2 运行时）或 `Browser Demo.cmd`。
- **Linux** 在解压出的 `agenthub` 所在目录运行 `./agenthub demo`。浏览器未自动启动时，在本机打开终端打印的一次性链接。

### 第一次交付

1. 在临时仓库 `welcome` 中，脚本会申请创建 `greet.go` 和 `greet_test.go`，再申请删除 `legacy.go`。核对每个请求，分别点 **Approve once**。
2. 在 **Diff** 中确认空白名字会得到问候语 `Hello, guest!`。打开 **Checks & Delivery**，点 **Run go-test**，等到 `passed`。
3. 选择 **Branch**，点 **Approve**，再点 **Deliver**。看到 **Delivered · Branch** 后，改动就在演示仓库的新分支上，`main` 保持原样。

浏览器演示用 Ctrl+C 停止。正常退出会清理临时仓库。若想保留结果供检查，启动时改用 `.\agenthub.exe demo --keep-temp` 或 `./agenthub demo --keep-temp`。

## 前置条件

以下是源码开发环境。只构建本地工作台时需要 Git、Go、Node.js 和 pnpm。Windows 桌面端还需要 WebView2。

| 工具 | 用途 |
|---|---|
| Go 1.27.3+ | 本地工作台的 `engine/` 和 `shell/`，以及协作栈的 `server/`、`daemon/` 和 `desktop/` |
| Node.js 24+ + `pnpm` 10.32.1 | pnpm workspace 与前端构建（Node 25+ 不再捆绑 `corepack`，建议直接 `npm install -g pnpm@10.32.1`） |
| PostgreSQL 18.6 | Hub 数据库 |
| Redis 7+ | Hub cache/session |
| Python 3.10+ + PyYAML | 文档、OpenAPI 合同校验 |
| Docker | 本地基础设施 |
| Git 2.40+；OpenSSL | worktree 与生成本地 JWT secret |

<a id="workbench-demo"></a>
## 本地工作台演示

先[获取代码](#获取代码)，在仓库根目录构建并打包前端，再任选一个入口。

```sh
pnpm --dir ui install --frozen-lockfile
pnpm --dir ui build
pnpm --dir ui run bundle

# Browser
go run ./engine/cmd/agenthub demo

# MyGo desktop (Windows with WebView2)
go run ./shell --demo
```

按[第一次交付](#第一次交付)在临时仓库中完成演示。需要手动打开一次性链接时用 `demo --print-only`，需要在退出后核对 Git 状态时用 `demo --keep-temp`。修改前端后重新执行构建和打包命令。

### 使用自己的 Git 仓库

先在可信仓库的干净副本中试用。工作树能隔开改动，运行器和检查仍会以你的本机权限执行代码。首次交付建议选 **Branch**。**Local Apply** 会在确认后直接更新目标分支。

| 入口 | Windows 桌面端 | 浏览器 |
|---|---|---|
| 预发布包 | 直接打开 `agenthub-desktop.exe` | Windows 用 `.\agenthub.exe serve --allow "<仓库根目录>"`，Linux 用 `./agenthub serve --allow "<仓库根目录>"` |
| 源码构建 | `go run ./shell` | `go run ./engine/cmd/agenthub serve --allow "<仓库根目录>"` |

将占位符替换为仓库的绝对路径。桌面端通过目录选择器添加仓库。浏览器端先打开终端打印的一次性链接，再点 **Add repository** 填写已授权的路径。请勿分享登录链接。

仓库需要至少一次提交。分支留空会使用当前检出的本地分支。若 HEAD 处于分离状态，请在浏览器中指定一个本地分支，或先切换分支。重复打开仓库会沿用首次登记的默认分支。可以在 **New Work** 中为单项工作指定其他已有本地分支。

勾选 **Start run immediately** 时，工作台会探测选中的运行器。ACP 只执行协议初始化，不发送提示词。CLI 只检查启动入口。两者均不能证明模型账号可用。Windows 下可直接识别标准 npm Node 启动脚本。CLI 运行器自行控制工具访问，使用前请核对它的写入权限。工作台只能处理运行器实际发来的权限请求。

浏览器和桌面端都支持 `--harnesses <文件>` 和 `--data-dir <目录>`。前者指定运行器命令和参数，后者选择本地数据目录。同一目录一次只能由一个宿主打开。指定的配置文件缺失或无法解析时，启动会停止。桌面端的 `--demo` 使用独立的临时环境。

手动工作时取消勾选 **Start run immediately**，在执行栏显示的独立工作树中编辑文件，再点 **Capture**。若工作已保存但启动失败，直接在该工作中重试。API 客户端可从 `POST /v2/works` 的错误响应中读取 `details.created_work_id` 找回这项工作。

切换工作时，每项工作保留自己的草稿和运行器选择。浏览器刷新后草稿会清空。Windows 桌面端在宿主内存中暂存最近选中的工作和最多 16 份草稿，每份最多 64 KiB。正常退出会清空草稿。

桌面视图意外退出时，工作台会在原窗口尝试恢复，重新读取任务和待审批操作。每个窗口最多自动恢复两次，之后可在提示框点 **Retry**，或从托盘选择 **Retry workbench**。恢复不会自动发送草稿或批准操作。最后几次输入可能尚未传到宿主。若发送时断开，请先检查对话记录。

在执行栏发送后续指令。若该运行器对当前工作项的最近会话支持恢复，保留勾选 **Resume session** 即可续接，取消勾选可另开会话。工作台在运行结束时保存最近 256 KiB 输出，重启后可回看。旧版记录或意外中断的运行可能没有保存输出。

### 试用 TokenDance Agent

工作台不内置模型，也不绑定特定 SDK。[TokenDance Agent](https://github.com/TokenDanceLab/agent-sdk-go/tree/v0.5.0/cmd/tdagent)（`tdagent`）是可选的外部 ACP 运行器，需单独安装。用 Go 1.27.5 或更高版本安装，把 Go 的可执行文件目录加入工作台的 `PATH`。

```sh
go install github.com/TokenDanceLab/agent-sdk-go/cmd/tdagent@v0.5.0
```

先离线试用。将以下内容保存为仓库外的 `harnesses.json`。运行器会分段回显指令，不访问模型或调用工具。

```json
[{"id":"tdagent-acp","args":["acp","--offline"],"auth_env_keys":[]}]
```

启动桌面端时用 `go run ./shell --harnesses <配置文件路径>`，浏览器端用 `go run ./engine/cmd/agenthub serve --allow <仓库根目录> --harnesses <配置文件路径>`。在 **New Work** 选择 **TokenDance Agent (ACP)**。默认每轮启动新进程，上面的配置会显示 **New session each turn**。

#### 重启后接着上次的工作

1. 在项目外新建一个仅自己能访问的本地目录。Windows 可使用个人配置目录下的专用子目录，Unix 可用 `mktemp -d` 试用。已完成的对话以明文保存，不同账号请分目录存放。
2. 将配置中的 `args` 改为 `["acp","--offline","--session-dir","/absolute/path/to/sessions"]`。将示例路径替换为该目录的绝对路径。Windows 的 JSON 路径可以用正斜杠。
3. 重启工作台。在 **New Work** 确认显示 `session/resume`，发送一条指令并等它完成。退出后用同一配置和数据目录重新打开该工作，勾选 **Resume session** 发送下一条指令。原来的回答只显示一次。

请保留原工作树和会话目录。若恢复失败，核对配置并重试，或取消勾选 **Resume session** 开新会话。取消、中断或失败后，可在输入框为空时点 **Use in draft** 取回指令，检查工作树后再发送。

#### 连接模型

移除离线配置，启动工作台前设置 `AGENT_BASE_URL`（含 `/v1`）、`AGENT_MODEL` 和可选的 `AGENT_API_KEY`。默认命令 `tdagent acp` 使用 Responses。在线续接需要单独配置 `--session-dir`，保持协议、端点和模型一致。自定义启动程序需显式列出允许传入的 `auth_env_keys`。

该版本的工具只搜索和读取工作树中的 Go 文件。提问、同一会话中此前的成功对话和工具返回的内容会发送到所选模型服务。请只使用适合该服务的仓库。要手动修改代码，在独立工作树中编辑并点 **Capture**。

### 回看与审阅

同一工作项默认显示最近三轮，选择 **Show earlier turns** 可读取更早的输出。选择输入框下方的分支名可查看并复制工作树路径。产生文件变更后，宽屏会自动显示审阅栏。点 **Changes** 可收起或重新打开，窄屏使用 **Conversation** 和 **Review** 切换。

在 **Checks & Delivery** 里运行检查。点 **Stop** 可单独停止一项检查，结束后用 **Retry** 重试。运行中断后，选择 **Rerun** 重新通过对应检查。先选交付模式，再批准修订。**Branch** 创建交付分支，**Local Apply** 在确认后更新本地目标分支。目标已前移时，先在隔离工作树提交要保留的修改，再点 **Sync Base** 并重新审阅。

如果自动捕获失败，先查看对话中的提示，处理文件或存储问题，再点 **Capture**。每项工作都在 `.agenthub-worktrees/` 内。工作台会为新建的管理目录生成局部忽略规则。升级时，只有确认旧目录中全是本仓管理的工作树才会补写缺失规则。已有规则和混合目录保持原样。提交主仓修改前用 `git status` 确认未选中嵌套工作树。

### 前端热更新

在仓库根目录运行 `go run ./engine/cmd/agenthub serve --addr 127.0.0.1:5176 --allow <仓库根目录>`，另开终端运行 `pnpm --dir ui dev`。把引擎打印的一次性登录链接中的端口改成 `5175`，保留主机名 `127.0.0.1`，再用浏览器打开。Vite 会把配对、API 和 SSE 请求转给本地引擎。链接失效时可用 `agenthub open --print-only` 获取新链接。

## 获取代码

```bash
git clone https://github.com/TokenDanceLab/agenthub.git && cd agenthub
git checkout master && git pull --ff-only
```

新工作优先用 `.worktrees/`：

```bash
git worktree add .worktrees/my-topic -b feat/my-topic
cd .worktrees/my-topic
```

## 环境配置

以下环境配置、服务启动、协作桌面打包和 OIDC 登录步骤仅适用于多人协作栈。只使用本地工作台可直接查看[测试速查](#测试速查)。

复制模板后立即生成随机 JWT secret 并导出到当前 shell（`.env` 只留本机）：

POSIX shell（需要 `openssl`）：

```bash
cp .env.example .env
secret="$(openssl rand -hex 32)" && sed -i.bak "s/^AGENTHUB_JWT_SECRET=.*/AGENTHUB_JWT_SECRET=$secret/" .env && rm -f .env.bak
set -a; . ./.env; set +a
```

Windows PowerShell：

```powershell
Copy-Item .env.example .env; $b=New-Object byte[] 32; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); $s=([BitConverter]::ToString($b)).Replace('-','').ToLowerInvariant(); $p=(Resolve-Path .env); $c=[IO.File]::ReadAllText($p); [IO.File]::WriteAllText($p,([regex]::Replace($c,'(?m)^AGENTHUB_JWT_SECRET=.*$',"AGENTHUB_JWT_SECRET=$s")),(New-Object Text.UTF8Encoding($false))); $env:AGENTHUB_JWT_SECRET=$s; Remove-Variable b,s,p,c
Get-Content .env | ForEach-Object { if ($_ -match '^([^#=]+)=(.*)$') { Set-Item "env:$($matches[1])" $matches[2] } }
```

关键变量（完整列表见 [architecture/deployment-and-ci.md](architecture/deployment-and-ci.md)）：

- `AGENTHUB_DB_HOST` / `_PORT` / `_USER` / `_PASSWORD` / `_NAME`
- `AGENTHUB_REDIS_HOST` / `_PORT`
- `AGENTHUB_JWT_SECRET`（≥32 字符，随机）
- 启用 OIDC 登录时配置：`AGENTHUB_ACCOUNT_OIDC_ISSUER_URL`、`_CLIENT_ID`、`_CLIENT_SECRET`、`_REDIRECT_URI`、`_ALLOWED_REDIRECT_URIS`
- 前端入口：`VITE_DAEMON_URL`、`VITE_SERVER_URL`（见 `.env.example`）

本地基础设施：

```bash
docker compose up -d postgres redis
```

## 启动服务

Hub Server：

```bash
cd server && go run ./cmd/agenthub-server
curl http://127.0.0.1:8080/health
```

Edge Server（`daemon/`，独立调试用；打包桌面端已同进程内嵌）：

```bash
cd daemon && go run ./cmd/agenthub-daemon --addr 127.0.0.1:3210 --agent-default claude-acp
curl http://127.0.0.1:3210/v1/health
```

先确认 `pnpm` 可用（如未安装，Node 25+ 直接用 `npm install -g pnpm@10.32.1`，Node 24 也可用 `corepack enable && corepack prepare pnpm@10.32.1 --activate`），然后在 `app/` 装一次前端依赖：

```bash
pnpm --version
cd app && pnpm install
```

Web：

```bash
cd app
pnpm dev:web                             # Web 监听 127.0.0.1:5174
pnpm dev                                 # Desktop renderer 监听 127.0.0.1:5173
```

Desktop 宿主为 MyGo（`desktop/`，纯 Go `CGO_ENABLED=0`，同进程内嵌 `daemon/embedded`）。在仓库根目录打包单文件桌面端：

```bash
make fe-build && make build-desktop
```

默认打包产物内置安全占位地址（`hub.example.invalid`），可直接纯本地运行内嵌 `daemon`；如需连接自托管协作 Server，打包前需同时配置 `VITE_SERVER_URL`、`VITE_SERVER_WS_URL`，把目标 `https://` / `wss://` origin 加入 `app/desktop-ui/index.html` 的 CSP `connect-src`（构建不会自动改写 CSP），运行时设置 `AGENTHUB_DESKTOP_HUB_ORIGIN=<目标 https origin>` 放行宿主代理，并在服务端配置匹配的 OIDC / CORS 回调。

## 登录模式

服务端登录通过标准 OIDC（Authorization Code + PKCE）：`server/` 在服务端交换授权码、验证 RS256 ID token 与 UserInfo 后签发 AgentHub session；**上游 OIDC token 不直接作为服务端 REST/WS bearer**。本地不配置任何 `AGENTHUB_ACCOUNT_OIDC_*` 变量时，服务端可无登录启动；一旦设置其中任意字段，则要求填齐完整 OIDC 客户端配置。

将下列变量写入 `.env`（随后重新 `set -a; . ./.env; set +a`）或以 `export` 导出到当前 shell：

```bash
AGENTHUB_ACCOUNT_OIDC_ISSUER_URL=https://account.example
AGENTHUB_ACCOUNT_OIDC_CLIENT_ID=<client-id>
AGENTHUB_ACCOUNT_OIDC_CLIENT_SECRET=<client-secret>
AGENTHUB_ACCOUNT_OIDC_REDIRECT_URI=http://127.0.0.1:53682/callback
# 启用 Web Cookie 登录时，必须把 Web 回调加入允许列表（与下方 BROWSER_SESSION_REDIRECT_URI 一致）：
AGENTHUB_ACCOUNT_OIDC_ALLOWED_REDIRECT_URIS=http://localhost:5174/workbench/auth/account/callback,http://127.0.0.1:5174/workbench/auth/account/callback
# 启用 Web Cookie 登录路由时需同时配置（Docker Compose 已透传）：
AGENTHUB_BROWSER_SESSION_ORIGIN=http://localhost:5174
AGENTHUB_BROWSER_SESSION_REDIRECT_URI=http://localhost:5174/workbench/auth/account/callback
AGENTHUB_BROWSER_SESSION_POST_LOGOUT_REDIRECT_URI=http://localhost:5174/client/auth/browser/logout/account/callback
AGENTHUB_BROWSER_SESSION_SECURE=false
```

Web 使用同源 HttpOnly browser session + `X-Hub-CSRF`；browser-session 未配置时不注册 Web 登录路由。Desktop 使用 native Hub token 与 OS keyring。详见 [architecture/auth-identity.md](architecture/auth-identity.md)。

## 测试速查

从仓库根执行与本次改动相关的目标。命令定义见 [Makefile](../Makefile)。

| 层 | 命令 | 真实范围 |
|---|---|---|
| 本地工作台 | `make ui-check` / `make test-engine` | 独立 UI 冻结安装、类型检查、测试和构建 / 引擎与共享 Git 工具 |
| 本地制品 | `make build-engine-ui` / `make build-shell` | 嵌入并验证 Vite 产物后编译 CLI / 继续编译 MyGo 桌面宿主 |
| Go 单元 | `make test` / `make test-ci` | 包含 `test-engine`，以及 `test-daemon`、`test-server` 的短测试 |
| 后端 fixture E2E | `make test-daemon-e2e` / `make e2e-local` | 进程内 mock hub / in-memory sqlite |
| 协作前端 | `make fe-test` / `make fe-typecheck` / `make fe-build` / `pnpm --dir app lint:boundaries` | Vitest 单进程；tsc；构建；包边界 |
| 文档/契约 | `python scripts/verify/verify-doc-ssot.py` / `verify-openapi-contract.py` | 文档入口、链接、OpenAPI |
| 收尾 | `git diff --check` / `git status --short` | 空白与工作区 |

协作栈的集成测试使用 `make test-server-integration`，需要 PostgreSQL 和 Redis。PR 中说明实际运行的检查和未覆盖范围。

## 常见问题

| 问题 | 检查 |
|---|---|
| Hub 连接数据库失败 | PostgreSQL 是否启动，`.env` 数据库变量是否匹配 |
| Edge 3210 被占用 | 查占用进程（Windows `netstat -ano \| findstr :3210`、macOS `lsof -i :3210`、Linux `ss -ltnp`）后重启 |
| OIDC 登录报 `redirect_uri not allowed` | `AGENTHUB_ACCOUNT_OIDC_REDIRECT_URI` / `_ALLOWED_REDIRECT_URIS` 与 OIDC Provider 客户端登记值未精确一致 |
| 启动报 JWT secret 被拒 | 改为随机 ≥32 字符值，避免 blocklist 前缀 |
| ACP Runtime 无输出 | 在同一 shell 校验 `claude --version` / `codex --version` / `opencode --version` 并确认工作目录在 allowlist 内 |
| Web 看不到本地文件 | 预期边界：`@agenthub/web` 为 Hub-only，不直连本地 Daemon；本地执行请用 Desktop 或已配对远端目标 |

## PR 合并规则

合入 master 只用 **Squash and merge**（自动删分支）；一个 PR 一个主题；提交与 PR 标题用 Conventional Commits。分支与 worktree 纪律见 [../AGENTS.md](../AGENTS.md)。

## 发布

工作台的 0.x 版本按[发布规则](architecture/deployment-and-ci.md#workbench-release)使用注解标签。候选包通过审批后在 GitHub Releases 标记为预发布。
