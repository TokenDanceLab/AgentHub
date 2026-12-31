# 开发快速上手

> English version: [developer-quickstart.en.md](developer-quickstart.en.md) · 规则与边界见 [../AGENTS.md](../AGENTS.md) · 架构见 [architecture.md](architecture.md) · 设计规范见 [rfcs/README.md](rfcs/README.md)。

<a id="workbench-rc"></a>
## 下载与试用发行包

前往 [GitHub Releases](https://github.com/TokenDanceLab/agenthub/releases) 下载对应平台的压缩包与 `SHA256SUMS`。压缩包内嵌 WebUI 与许可文件，无需安装 Node.js、pnpm 或外部数据库。

| 平台 | 压缩包 | 解压后的程序 |
|---|---|---|
| Windows x64 | `agenthub-<version>-windows-amd64.zip` | `agenthub-desktop.exe`（桌面端）、`agenthub.exe`（CLI） |
| Linux x64 | `agenthub-<version>-linux-amd64.tar.gz` | `agenthub`（CLI） |

在下载目录运行下方命令，确认输出与 `SHA256SUMS` 中同名条目逐位一致后再解压：

```powershell
(Get-FileHash .\agenthub-<version>-windows-amd64.zip -Algorithm SHA256).Hash
```

```sh
sha256sum agenthub-<version>-linux-amd64.tar.gz
```

运行需要 `PATH` 中包含 Git（建议 2.40+）；示例检查中的 `go-test` 与 `go-vet` 依赖本机 Go（1.22+）。

- **Windows 桌面端**：直接打开 `agenthub-desktop.exe`（需要 WebView2 运行时）；运行离线演示可使用 `.\agenthub-desktop.exe --demo` 或 `.\agenthub.exe demo`。
- **Linux 浏览器端**：在解压目录运行 `./agenthub demo` 或 `./agenthub serve --allow "<仓库根目录>"`，打开终端打印的一次性登录链接。

### 离线演示与第一次交付

1. 在临时仓库 `welcome` 中核对创建与删除文件的权限请求，分别点 **Approve once**。
2. 在 **Diff** 审阅改动，进入 **Checks & Delivery** 点击 **Run go-test** 等待通过。
3. 选择 **Branch**，依次点击 **Approve** 和 **Deliver**。看到 **Delivered · Branch** 后，改动已提交至新分支，原 `main` 分支保持不变。

浏览器演示按 `Ctrl+C` 退出，正常退出会自动清理临时仓库；如需退出后保留结果，启动时传入 `--keep-temp`。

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
git checkout master && git pull --ff-only
```

开启特性或修复分支时，推荐在仓内 `.worktrees/` 下使用独立工作树：

```bash
git worktree add .worktrees/my-topic -b feat/my-topic origin/master
cd .worktrees/my-topic
```

<a id="workbench-demo"></a>
## 从源码运行工作台

在仓库根目录构建并嵌入前端产物，再任选一种宿主启动：

```sh
pnpm --dir ui install --frozen-lockfile
pnpm --dir ui build
pnpm --dir ui run bundle

# 浏览器模式（离线演示）
go run ./engine/cmd/agenthub demo

# Windows MyGo 桌面端（离线演示）
go run ./shell --demo
```

需要手动复制一次性链接时使用 `demo --print-only`。修改 `ui/` 后重新执行构建和 `pnpm --dir ui run bundle` 即可更新嵌入资源。

### 使用自己的 Git 仓库

建议先在可信项目的干净副本中试用。工作树能隔开改动，运行器和检查仍会以本机权限执行代码。首次交付推荐选择 **Branch**，**Local Apply** 会在确认后直接更新目标分支。

| 入口 | Windows 桌面端 | 浏览器 |
|---|---|---|
| 发行包 | 直接打开 `agenthub-desktop.exe` | Windows `.\agenthub.exe serve --allow "<仓库根目录>"`，Linux `./agenthub serve --allow "<仓库根目录>"` |
| 源码运行 | `go run ./shell` | `go run ./engine/cmd/agenthub serve --allow "<仓库根目录>"` |

桌面端通过系统目录选择器添加仓库；浏览器端打开终端打印的一次性链接后，点击 **Add repository** 填入已授权路径（勿分享登录链接）。

- 仓库需至少有一次提交；留空分支时沿用当前检出的本地分支。
- 桌面端与 `serve` 均支持 `--harnesses <配置文件>`（自定义运行器）和 `--data-dir <目录>`（指定数据目录，同一目录仅允许单宿主独占）。
- 手动编辑代码时，取消勾选 **Start run immediately**，在独立工作树中编辑文件后点击 **Capture**（或在外部终端运行 `agenthub submit`）。
- 切换任务时，桌面端在内存中按工作项保留草稿与运行器偏好；视图异常退出时自动恢复窗口并保留未发送草稿，正常退出后清空。

### 试用 TokenDance Agent

[TokenDance Agent](https://github.com/TokenDanceLab/agent-sdk-go/tree/v0.5.0/cmd/tdagent)（`tdagent`）是可选的外部 ACP 运行器，可单独安装并加入 `PATH`：

```sh
go install github.com/TokenDanceLab/agent-sdk-go/cmd/tdagent@v0.5.0
```

离线验证可准备仓外 `harnesses.json`：

```json
[{"id":"tdagent-acp","args":["acp","--offline"],"auth_env_keys":[]}]
```

启动桌面端或浏览器时传入 `--harnesses <配置文件路径>`，在 **New Work** 中选择 **TokenDance Agent (ACP)**。需要跨重启续接会话时，为 `args` 追加 `"--session-dir", "/absolute/path/to/sessions"`；连接在线模型时移除离线参数，并在启动前设置 `AGENT_BASE_URL`（含 `/v1`）、`AGENT_MODEL` 与可选的 `AGENT_API_KEY`。

### 前端热更新

在一个终端启动本地引擎，在另一个终端启动 Vite：

```sh
go run ./engine/cmd/agenthub serve --addr 127.0.0.1:5176 --allow "<仓库根目录>"
pnpm --dir ui dev
```

将引擎打印的一次性登录链接端口改为 `5175`（保持主机名 `127.0.0.1`）并用浏览器打开，Vite 会将配对、REST 与 SSE 自动代理到本地引擎。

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
