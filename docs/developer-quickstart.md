# 开发快速上手

> 何时读：需要校验发行包哈希、运行离线演示、从源码构建工作台或使用前端热更新时读；终端用户日常操作见[3 分钟上手](user/getting-started.md)。
> [English](developer-quickstart.en.md) · [仓库规则](../AGENTS.md) · [运行架构](architecture.md) · [运行器配置](reference/harnesses.md)

<a id="workbench-rc"></a>
## 下载与试用发行包

前往 [v0.1.0-rc.3](https://github.com/TokenDanceLab/agenthub/releases/tag/v0.1.0-rc.3) 下载对应平台的压缩包与 `SHA256SUMS`。两包均未签名，已内嵌界面并附带许可文件。运行需要 `PATH` 中有 Git，演示检查需要 Go 1.22+。使用发行包无需安装 Node.js、pnpm 或外部数据库。

在下载目录运行对应平台的命令，确认 SHA-256 与 `SHA256SUMS` 中同名条目一致后再解压。

```powershell
(Get-FileHash ./agenthub-0.1.0-rc.3-windows-amd64.zip -Algorithm SHA256).Hash
```

```sh
sha256sum agenthub-0.1.0-rc.3-linux-amd64.tar.gz
```

| 平台 | RC.3 离线演示 | 使用自己的仓库 |
|---|---|---|
| Windows x64 | 打开 `agenthub-desktop.exe`，在欢迎页点 **Try offline demo**；浏览器模式在解压目录运行 `agenthub.exe demo` | 打开 `agenthub-desktop.exe`，或按下文运行 `agenthub.exe serve` |
| Linux x64 | 在解压目录运行 `./agenthub demo` | 按下文运行 `./agenthub serve` |

压缩包里没有单独的演示启动脚本。桌面端在欢迎页或 `Ctrl+K` 命令面板提供 **Try offline demo**，浏览器模式由 `agenthub demo` 进入。其他版本请参照[对应的发行说明](https://github.com/TokenDanceLab/agenthub/releases)。

### 离线演示与第一次交付

1. 在临时仓库 `welcome` 中核对创建与删除文件的权限请求，各点一次 **Allow once**。
2. 打开 **Changes** 审阅改动，点 **Checks** 里的 `go-test`，等待 **Passed**。
3. 点 **Git** 里的 **Create branch**，改动即提交至新分支。看到 **Last shipped via branch** 后，原 `main` 分支保持不变。

中文界面对应「允许一次」「变更」「运行检查」「通过」「创建分支」「最近交付方式：独立分支」。浏览器演示按 `Ctrl+C` 退出，桌面端点 **Exit demo** 回到工作台。正常退出会自动清理临时仓库，浏览器模式如需保留结果，启动时传入 `--keep-temp`。

## 源码开发前置条件

| 工具 | 用途 |
|---|---|
| Go 1.27.3+ | 构建与测试 `engine/`、`shell/` 与 `pkg/` |
| Node.js 24+ 与 `pnpm` 10.32.1 | 构建与测试 `ui/`（Node.js 25+ 可通过 `npm install -g pnpm@10.32.1` 安装） |
| Git 2.40+ | 工作树隔离与受控交付 |
| Python 3.10+ 与 PyYAML | 运行文档、CI 与发布门禁脚本 |
| WebView2（仅 Windows） | 运行 MyGo 原生桌面窗口 `shell/` |

## 获取代码与工作树

```bash
git clone https://github.com/TokenDanceLab/agenthub.git && cd agenthub
```

开启特性或修复分支时，在仓内 `.worktrees/` 下使用独立工作树。

```bash
git fetch origin
git worktree add --no-track -b feat/my-topic .worktrees/feat/my-topic origin/master
cd .worktrees/feat/my-topic
```

<a id="workbench-demo"></a>
## 从源码运行工作台

在工作树根目录构建并嵌入前端产物，再任选一种宿主启动。

```sh
pnpm --dir ui install --frozen-lockfile
pnpm --dir ui build
pnpm --dir ui run bundle

# 浏览器模式（离线演示）
go run ./engine/cmd/agenthub demo

# Windows 桌面端，与浏览器命令任选其一
go run ./shell
```

从 `master` 启动桌面端，在欢迎页或 `Ctrl+K` 命令面板选择 **Try offline demo**，用 **Exit demo** 回到原工作台。`go run ./shell --demo` 则直接进入独立演示。

需要手动复制浏览器登录链接时使用 `demo --print-only`。修改前端后重新执行构建和嵌入两步，更新内嵌资源。

### 使用自己的本地文件夹或 Git 仓库

主干工作台支持打开**任意本地文件夹**（单 Git 仓库、包含多个独立子仓的工作区父目录，或普通非 Git 目录），也可使用内置 **Scratch** 临时区直接开聊。运行器和检查仍以本机权限执行代码，请仅在可信项目中操作。

| 入口 | Windows 桌面端 | 浏览器 |
|---|---|---|
| 发行包 | 直接打开 `agenthub-desktop.exe` | Windows `.\agenthub.exe serve --allow "<目录路径>"`，Linux `./agenthub serve --allow "<目录路径>"` |
| 源码运行 | `go run ./shell` | `go run ./engine/cmd/agenthub serve --allow "<目录路径>"` |

桌面端点击 **Open folder** 通过系统目录选择器授权并打开目录；浏览器端打开终端打印的一次性链接后，点击 **Open folder** 填入 `--allow` 授权路径（勿分享登录链接）。

- **无需弹窗即可开线程**：选中项目后直接在画布输入框发消息即可创建线程；对已有提交的 Git 仓库，可在输入框内联切换 **Local**（原地运行）或 **Worktree**（独立工作树 + 自定义基线分支）以及自主度（`Supervised` / `Auto-edit` / `Full access`）。
- **自定义 Worktree 位置与项目检查**：点击侧栏底部设置图标可配置默认工作树目录（默认外置在 `<data_dir>/worktrees/`）与分支前缀；项目根放置可选 `agenthub.json` 可声明自定义多语言检查命令（首次运行前需在面板点击 **Approve & run** 确认）。
- 桌面端与 `serve` 均支持 `--harnesses <配置文件>` 与 `--data-dir <目录>`（同一目录仅允许单宿主独占）。使用 `serve` 时亦可在另一终端运行 `agenthub submit --thread <thread-id>` 手动捕获修订。
- 切换线程时，桌面端在内存中保留当前线程与未发送草稿；视图异常退出时自动恢复窗口并保留草稿，正常退出后清空。

### 试用 TokenDance Code

[TokenDance Code](https://github.com/TokenDanceLab/tokendance-code)（`tokendance`）是内置的官方第一方 ACP 运行器（`tokendance-code`）。未安装时可在 **Settings → Agents** 点击「下载并安装」获取官方安装包（核对 `checksums.txt` 中的 SHA-256 后安装到 `~/.tokendance/bin`；官方安装包已随 TokenDance Code v0.1.0 发布），或直接源码安装：

```sh
go install github.com/TokenDanceLab/tokendance-code/cmd/tokendance@latest
```

运行器按显式路径 → `PATH` → `~/.tokendance/bin` → 与 AgentHub 同目录 sidecar 的顺序查找，`PATH` 中位于进程工作目录或工作区内的条目会被拒绝。运行 `tokendance init` 把协议、base URL、模型与密钥写入 `~/.tokendance/config.toml`（TokenDance Code 是配置的唯一解释者，`TOKENDANCE_HOME` 可指定配置目录）；也可以用环境变量 `TOKENDANCE_BASE_URL`（含 `/v1`）、`TOKENDANCE_MODEL` 与 `TOKENDANCE_API_KEY`，未设置时回退到 `AGENT_*`。在线程输入框的运行器选择器中选择 **TokenDance Code**。

无需模型的离线验证可准备仓外 `harnesses.json`，启动桌面端或浏览器时传入 `--harnesses <配置文件路径>`：

```json
[{"id":"tokendance-code","args":["acp","--offline"],"auth_env_keys":[]}]
```

### 前端热更新

在一个终端启动本地引擎，在另一个终端启动 Vite：

```sh
go run ./engine/cmd/agenthub serve --addr 127.0.0.1:5176 --allow "<仓库根目录>"
pnpm --dir ui dev
```

将引擎打印的一次性登录链接端口改为 `5175`（保持主机名 `127.0.0.1`）并用浏览器打开，Vite 会将配对、REST 与 SSE 自动代理到本地引擎。桌面宿主也支持直接以 `go run ./shell --dev-url http://127.0.0.1:5175` 连接 Vite 热更新。

### 无头截图复核

端到端浏览器回归可直接运行 `python scripts/verify/verify-browser-e2e.py`（自动构建带内嵌 UI 的引擎并用系统 Edge/Chrome 跑完核心旅程）。只改可见界面时也可以在 `127.0.0.1:5176` 起一个临时 HTTP mock，按[本机 HTTP 与 SSE](reference/local-api.md) 的契约返回 `/api/v1/snapshot`、`/api/v1/events` 等接口的最小 fixture，`pnpm --dir ui dev` 的 `127.0.0.1:5175` 会把 `/api/v1/` 代理给它。用任意可用的 Playwright 无头打开 `5175` 截图；页面有常驻 SSE，不要等 `networkidle`，应等待目标会话、确认卡片等状态专属元素出现（仅等 `.ah-shell` 可能会截到未加载完成的欢迎页），同时收集 `console` 与 `pageerror`。语言与主题可用 localStorage 的 `agenthub.locale`、`agenthub.theme` 键预置。

至少覆盖：主会话亮/暗、hover 态、设置页搜索命中与空态、命令面板、等待确认的会话、390px 移动端。

## 验证命令速查

| 目的 | 命令 |
|---|---|
| 引擎与共享包测试 | `make test-engine`（完整无缓存：`make test-ci`） |
| 前端类型检查、单测与构建 | `make ui-check` |
| 嵌入资源验证与构建 CLI | `make build-engine-ui` |
| 构建 Windows MyGo 桌面端 | `make build-shell` |
| 文档、CI 与架构边界门禁 | `make gc-check` |
| 提交范围消息格式检查 | `bash scripts/verify/verify-commit-messages.sh origin/master HEAD` |
| 空白符检查 | `git diff --check` |
