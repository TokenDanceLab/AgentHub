# Git 工作树与交付

> 何时读：在 Git 仓库中使用 `Local` / `Worktree` 模式、审阅实时 Diff、配置 `agenthub.json` 检查或交付分支时读。

打开的目录包含 `.git` 时，AgentHub 提供隔离、检查与交付流程。底层指纹算法与中断恢复细节见[工作区、检查与 Git 交付架构](../architecture/delivery.md)。

## `Local` 原地运行与 `Worktree` 独立隔离

在输入框底部切换运行模式：

- **`Local`（原地运行）**：直接在项目原目录读写，适合单线程快修或尚未提交首笔 commit 的仓库。同一物理目录的写任务由引擎串行执行。
- **`Worktree`（独立工作树）**：基于选定基线分支为当前会话创建独立 Git checkout 与工作分支。同一仓库可以同时开启多个线程，各自改功能、跑测试。

Worktree 默认托管在 `<data_dir>/worktrees/` 下，不改动原仓库目录或 `.gitignore`。可以在 **Settings → General** 或 **Settings → Project** 中自定义外置 Worktree 根目录、默认基线分支与分支前缀（默认 `agenthub/`）。

## 实时 Diff 与行内词级对比

Git 会话右侧提供 **Changes** 面板，展示当前工作区相对基线的实时改动（包含暂存、未暂存与新建未跟踪文件），无需手动捕获：

- 支持 **Unified** 与 **Split** 双视图及词级行内高亮；
- 多仓父目录可在面板顶部下拉框按子仓切换；
- 点击文件标题栏图标复制相对路径。

## 按需运行自定义检查（`agenthub.json`）

在项目根目录放置可选的 `agenthub.json`，为任意技术栈声明检查命令或新建 Worktree 时的初始化脚本：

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

`command` 使用字符串数组：第一项是可执行文件，其余是参数，逐项传给执行器，不经过 shell 拼接。`worktree_setup` 在新建 `Worktree` 会话的第一个 Agent 轮次前执行一次，用于安装依赖或生成代码；它同样按参数数组直接启动，不经过 shell。命令长度、参数数量与不允许的字符见[本机 HTTP 与 SSE API](../reference/local-api.md#worktree-setup)。

首次运行仓库脚本前，请检查完整命令并批准。命令变化后需要重新批准。

- 检查命令在 **Checks & Ship** 面板展示完整命令文本，点击 **Approve & run** 批准后执行。
- `worktree_setup` 可在 **Settings → Project** 一键批准，或调用 `POST /api/v1/projects/{id}/approve-command` 批准（见[本机 API](../reference/local-api.md)）。
- 交互权限卡片中的 **Always allow in project**（仅 T1 命令请求）只为完全相同的命令建立项目级批准。

未批准的 `worktree_setup` 不会执行。命令非法或执行失败时，Agent 不会启动，该轮以 `WORKTREE_SETUP_FAILED` 结束并显示退出原因与输出摘要，修复后可重试。

## 一键交付分支与清理

在 **Checks & Ship** 面板确认改动后，可选择两种本地交付方式：

- **Create branch（默认）**：冻结当前不可变快照，将改动提交到新的本地分支（默认 `<branch_prefix><thread_id>`，支持自定义分支名）；原仓库当前分支与工作区保持不变，可直接推送提 PR。
- **Apply to target branch**：校验目标分支未被外部改动且工作区干净后，应用到目标分支。

交付过程中出现中断或进程异常时，引擎先只读探测 Git 现场状态，再报告真实结果；需要重试时请先核验结果，再用新的幂等键发起。归档或删除带有未提交改动的 Worktree 会话时，默认拦截并要求确认。
