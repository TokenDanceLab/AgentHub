# Git 工作树与交付

> 何时读：在 Git 仓库中使用 `Local` / `Worktree` 模式、审阅实时 Diff、配置 `agenthub.json` 检查或一键交付分支时读。

当打开的目录包含 `.git` 时，AgentHub 自动解锁面向工程交付的隔离与校验流程。底层指纹算法与中断恢复细节见[工作区、检查与 Git 交付架构](../architecture/delivery.md)。

## `Local` 原地运行与 `Worktree` 独立隔离

新建会话时，可在输入框底部直接切换运行模式：

- **`Local`（原地运行）**：直接在项目原目录读写，适合单线程快修、调研或尚未提交首笔 commit 的仓库。同目录下并发的写任务由引擎事务自动串行，防止两个 Agent 同时改坏同一份文件。
- **`Worktree`（独立工作树）**：基于选定的基线分支为当前会话创建独立的 Git checkout 与工作分支。你可以在同一仓库同时开启多个线程，让不同 Agent 各自改功能、跑测试，互不干扰。

Worktree 默认托管在应用数据目录 `<data_dir>/worktrees/` 下，不会污染原仓库目录或修改 `.gitignore`。你也可以在 **Settings → General** 或 **Settings → Project** 中自定义外置 Worktree 根目录、默认基线分支与分支前缀（默认 `agenthub/`）。

## 实时 Diff 与行内词级对比

Git 会话右侧提供 **Changes** 面板，直接展示当前工作区相对基线的实时改动（包含暂存、未暂存与新建未跟踪文件），无需手动捕获：

- 支持 **Unified** 与 **Split** 双视图及词级行内高亮对比；
- 多仓父目录可在面板顶部下拉框按子仓切换；
- 点击文件标题栏图标可一键复制相对路径。

## 按需运行自定义检查（`agenthub.json`）

AgentHub 不强制要求任何语言或固定测试命令。你可以在项目根目录放置可选的 `agenthub.json`，为任意技术栈声明检查命令（例如 `pnpm test`、`pytest`、`cargo test`、`go test ./...`）或新建 Worktree 时的初始化脚本：

```json
{
  "defaultEnvMode": "worktree",
  "worktree_setup": "pnpm install",
  "checks": [
    { "name": "test", "command": ["pnpm", "test"] },
    { "name": "lint", "command": ["pnpm", "lint"] }
  ]
}
```

`command` 使用字符串数组声明，第一项为可执行文件、其余为参数，逐项传给执行器而不经过 shell 拼接。

`worktree_setup` 为可选字符串，仅在新建 `Worktree` 会话的第一个 Agent 轮次前执行一次，用于安装依赖或生成代码。它按引号规则拆分为参数数组直接启动，不经过 shell，因此 `|`、`&`、`;`、`<`、`>`、`$`、反引号、括号、换行与空字符都会被拒绝，超过 4,096 字节或 64 个参数也不接受；命令最长运行 5 分钟，过程与结果以提示项显示在会话中。若命令非法或执行失败，Agent 不会启动，该轮以 `WORKTREE_SETUP_FAILED` 失败并展示退出原因与输出摘要，修复后可重试。

安全边界：来自仓库文件的命令以你的本机用户权限运行。首次执行某条命令前，须由你明确批准：检查命令在 **Checks & Ship** 面板展示完整命令文本并点击 **Approve & run** 批准；`worktree_setup` 可在 **Settings → Project** 一键批准，或通过 `POST /api/v1/projects/{id}/approve-command` 发送与配置一致的 `command` 文本批准（参见[本机 API](../reference/local-api.md)），未批准时不会执行。命令文本发生任何变化都会自动失效并要求重新确认；交互权限卡片中的 **Always allow in project**（仅 T1 命令请求）也只为完全相同的命令建立项目级批准。

## 一键交付分支与安全清理

在 **Checks & Ship** 面板确认改动无误后，可选择两种本地交付方式：

- **Create branch（推荐默认）**：自动冻结当前不可变快照，将改动提交到全新本地分支（默认 `<branch_prefix><thread_id>`，支持自定义分支名），原仓库当前分支与工作区保持不变，方便直接推送提 PR。
- **Apply to target branch**：校验目标分支未被外部改动且工作区干净后，确认应用到目标分支。

如果交付过程中出现中断或网络/进程异常，引擎不会盲目重试，而是先只读探测 Git 现场状态再报告真实结果。归档或删除带有未提交改动的 Worktree 会话时，默认拦截并提示确认，避免误丢改动。
