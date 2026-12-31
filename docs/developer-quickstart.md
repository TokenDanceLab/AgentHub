# 开发快速上手

> [English](developer-quickstart.en.md) · [仓库规则](../AGENTS.md) · [运行架构](architecture.md) · [运行器配置](reference/harnesses.md)

<a id="workbench-rc"></a>
## 下载与试用发行包

前往 [v0.1.0-rc.1](https://github.com/TokenDanceLab/agenthub/releases/tag/v0.1.0-rc.1) 下载对应平台的压缩包与 `SHA256SUMS`。两包均未签名，已内嵌界面并附带许可文件。运行需要 `PATH` 中有 Git，演示检查需要 Go 1.22+。使用发行包无需安装 Node.js、pnpm 或外部数据库。

在下载目录运行对应平台的命令，确认 SHA-256 与 `SHA256SUMS` 中同名条目一致后再解压。

```powershell
(Get-FileHash ./agenthub-0.1.0-rc.1-windows-amd64.zip -Algorithm SHA256).Hash
```

```sh
sha256sum agenthub-0.1.0-rc.1-linux-amd64.tar.gz
```

| 平台 | RC.1 离线演示 | 使用自己的仓库 |
|---|---|---|
| Windows x64 | 双击 `Desktop Demo.cmd`（需要 WebView2）或 `Browser Demo.cmd` | 打开 `agenthub-desktop.exe`，或按下文运行 `agenthub.exe serve` |
| Linux x64 | 在解压目录运行 `./agenthub demo` | 按下文运行 `./agenthub serve` |

**Try offline demo** 和 **Exit demo** 仅见于[从主干构建的桌面端](#workbench-demo)。RC.1 使用上表的两个 Windows 脚本。其他版本请参照[对应的发行说明](https://github.com/TokenDanceLab/agenthub/releases)。

### 离线演示与第一次交付

1. 在临时仓库 `welcome` 中核对创建与删除文件的权限请求，分别点 **Approve once**。
2. 在 **Diff** 审阅改动，进入 **Checks & Delivery** 点击 **Run go-test** 等待通过。
3. 选择 **Branch**，依次点击 **Approve** 和 **Deliver**。看到 **Delivered · Branch** 后，改动已提交至新分支，原 `main` 分支保持不变。

浏览器演示按 `Ctrl+C` 退出，正常退出会自动清理临时仓库。如需退出后保留结果，启动时传入 `--keep-temp`。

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

### 使用自己的 Git 仓库

建议先在可信项目的干净副本中试用。工作树能隔开改动，运行器和检查仍会以本机权限执行代码。首次交付推荐选择 **Branch**，**Local Apply** 会在确认后直接更新目标分支。

| 入口 | Windows 桌面端 | 浏览器 |
|---|---|---|
| 发行包 | 直接打开 `agenthub-desktop.exe` | Windows `.\agenthub.exe serve --allow "<仓库根目录>"`，Linux `./agenthub serve --allow "<仓库根目录>"` |
| 源码运行 | `go run ./shell` | `go run ./engine/cmd/agenthub serve --allow "<仓库根目录>"` |

桌面端通过系统目录选择器添加仓库；浏览器端打开终端打印的一次性链接后，点击 **Add repository** 填入已授权路径（勿分享登录链接）。

- 仓库需至少有一次提交。登记时留空默认分支会采用当前检出的本地分支。新任务未指定目标时沿用已登记的默认分支。
- 桌面端与 `serve` 均支持 `--harnesses <配置文件>`（自定义运行器）和 `--data-dir <目录>`（指定数据目录，同一目录仅允许单宿主独占）。
- 手动编辑时取消勾选 **Start run immediately**，在独立工作树中编辑文件后点击 **Capture**。使用 `serve` 时也可在另一终端运行 `agenthub submit --work <work-id>`。若指定了 `--data-dir`，两边需使用同一目录。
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
