# 工作区、文件预览与 Git 交付

> 何时读：改动通用 Project VCS 探测、工作区文件搜索/预览、自定义 Worktree、实时 Diff、`agenthub.json` 检查、AHG1 指纹或本地 Git 交付时读。

AgentHub 把「工作区文件能力」与「Git 工程能力」解耦：所有授权目录默认具备安全的文件树检索与多格式产物预览，Git 仓库则通过适配器边界动态解锁自定义 Worktree、实时工作区 Diff、项目检查和确定性本地交付。

## 通用工作区文件搜索、可扩展预览与隔离附件库

通用文件能力独立位于 [engine/internal/workspace](../../engine/internal/workspace/service.go)，与 Git 适配器完全正交。所有 `Project` 与 `Thread`（包括普通非 Git 文件夹、只读目录与 Scratch 临时区）均默认具备：

- **文件索引（[files.go](../../engine/internal/workspace/files.go)）**：Git 仓库通过 `git ls-files` 自动尊重 `.gitignore`，普通目录直接遍历工作树并跳过 `.git`、`node_modules` 等噪声目录，供输入框 `@file` 模糊补全与右侧 **Files** 浏览器使用。
- **可扩展预览注册表（[preview.go](../../engine/internal/workspace/preview.go)）**：通过 `Previewer` 接口与 `PreviewRegistry` 插拔不同格式（新增格式无需改动核心流程），内置纯标准库解析 `.docx`/`.xlsx`/`.pptx`（[preview_office.go](../../engine/internal/workspace/preview_office.go)）、`.csv`/`.tsv`（[preview_table.go](../../engine/internal/workspace/preview_table.go)）、PDF/图片（[preview_media.go](../../engine/internal/workspace/preview_media.go)）以及 Markdown、交互式 HTML、代码与纯文本（[preview_text.go](../../engine/internal/workspace/preview_text.go)）；前端以无同源权限的 `iframe sandbox="allow-scripts"` 渲染 HTML 预览。
- **工作区外隔离附件库（[attachments.go](../../engine/internal/workspace/attachments.go)）**：通过 `POST /api/v1/{threads,projects}/{id}/attachments` 上传的图片与文件统一存入引擎数据目录 `<data_dir>/attachments/<scope_id>/`（单文件上限 16 MiB，文件名剥离穿越字符），**绝不写入用户项目目录**，避免污染 Git 仓库或触发外部文件监听器；运行轮次时引擎将该目录作为只读根目录传入权限分类器，使所有 ACP/CLI Agent 可在 T0 级别只读访问附件，且支持经 `GET /api/v1/{threads,projects}/{id}/attachments/{name}` 安全回读。
- **路径与内容安全边界**：每次文件与附件读取均经 `pkg/pathguard` 规范化校验；原始字节流强制附带 `X-Content-Type-Options: nosniff` 与 `Content-Security-Policy: sandbox` 响应头。

## 通用 Project 与动态 VCS 探测

[project.go](../../engine/internal/adapter/git/project.go) 在读取快照和项目变更时动态探测目录状态，不把 VCS 静态锁死在数据库：

| 类型 | 探测规则与可用能力 |
|---|---|
| `git` | 目录根包含真实 `.git` 目录且为主 checkout。已有 commit 时解锁 `Local` 与 `Worktree` 双模式、实时 Diff、检查与分支交付；0 commit（unborn）仓库可先以 `Local` 运行并查看实时 Diff。 |
| `multi_repo` | 目录根无 `.git`，但一级子目录中包含至少一个独立 Git 仓库（跳过 `.git` 文件形式的 linked worktree，可在配置中排除子路径）。支持单线程跨子仓编辑，并在 Diff 面板按子仓切换查看。 |
| `none` | 普通非 Git 文件夹或空目录（不越权向上查找父仓）。直接以 `Local` 模式工作，并提供一键 `POST /api/v1/projects/{id}/git-init` 升级为 Git 仓库。 |

## 自定义 Worktree 与配置继承

创建线程时的 `env_mode`、`worktree_root`、`branch_prefix` 与 `runtime_mode` 按以下优先级继承：**线程当次选择 → 项目级覆盖 → 项目根 `agenthub.json` → 环境默认设置 → 内置默认（`local` / `<data_dir>/worktrees/` / `agenthub/` / `auto_edit`）**。

- [worktree.go](../../engine/internal/adapter/git/worktree.go) 支持将 Worktree 托管在默认外部目录 `<data_dir>/worktrees/<project_id>/<thread_id>`、用户指定的任意绝对路径或仓库内 `.worktrees`，默认不修改用户仓库的 `.gitignore`。
- Worktree 工作分支使用 `<prefix>thread-<thread_id>`，与交付分支 `<prefix><thread_id>` 天然错开，避免引用冲突。
- 删除/归档 `worktree` 线程时，若工作树存在未提交改动，默认返回 `409 WORKSPACE_DIRTY`；仅在用户显式确认 `force=true` 后强制移除。

## 实时 Diff 与按需检查

- **实时工作区 Diff**：[livediff.go](../../engine/internal/adapter/git/livediff.go) 通过 `GET /api/v1/threads/{id}/diff` 直接对比基线/HEAD 与当前工作区（包含暂存、未暂存和未跟踪文件；unborn 仓库对比空树），无需强制手动 Capture 即可实时审阅改动。多仓项目可通过 `?repo=<rel_path>` 切换子仓。
- **自定义与内置检查**：项目根可选放置 `agenthub.json` 声明多语言检查命令（如 `pnpm test`、`pytest`、`cargo test`）和 `worktree_setup`。引擎通过 `os.OpenRoot` 安全读取，并在首次执行前要求用户按 `(project_id, sha256(command))` 显式批准（`POST /api/v1/projects/{id}/approve-command`；checks 可用 `command_parts`，`worktree_setup` 用与配置完全一致的 `command` 文本），命令文本修改后哈希变化、需重新批准。内置模板仍保留 `go-test` 与 `go-vet`。交互权限决定的 `remember_for_project` 同样把精确规范化后的 T1 命令哈希写入 `project_command_approvals`，不做前缀匹配。
- **新建 Worktree 初始化（`worktree_setup`）**：[worktree_setup.go](../../engine/internal/app/worktree_setup.go) 在已批准命令存在时，于新 Worktree 线程的首个 Agent 轮次前执行一次初始化。命令字符串由引号感知的拆分器解析为 argv 数组，直接传给进程监督器而不经 shell：拒绝空命令、未闭合引号、超过 4,096 字节或 64 个参数，以及 `\0`、`\r`、`\n`、`|`、`&`、`;`、`<`、`>`、`$`、反引号与括号等 shell 元字符。执行沿用净化后的环境变量（`go` 且工作树无 `go.work` 时追加 `GOWORK=off`），在 Worktree 内以 5 分钟超时与进程树监督运行；同一线程成功后不再重复，失败或命令非法时可修复后重试。过程以结构化 `notice` 运行项输出（开始、完成或失败摘要，输出脱敏并截断），失败时在 Agent 启动前以 `WORKTREE_SETUP_FAILED` 结束该 Run 并在错误消息中附带退出码/信号/超时与尾部输出。未批准或已变更的命令永不执行。

## 冻结指纹与轻量 Git 交付

需要固化交付证据或执行确定性写入时，[Git 适配器](../../engine/internal/adapter/git/digest.go)按字节计算 SHA-256 的 AHG1 `content_digest`（单文件上限 256 MiB，总变更上限 1 GiB）。

| 模式 | 条件与效果 |
|---|---|
| `branch`（默认） | 在本地创建尚不存在的新分支（默认 `<branch_prefix><thread_id>`，可用 `delivery_branch` 覆盖）。目标分支和原仓工作区保持原状。 |
| `local_apply` | 原仓必须检出目标分支，HEAD 等于基线，工作区干净且无冲突的忽略文件或在途 Git 操作。预检通过后更新索引、工作区和目标引用。 |

- **轻量一键交付**：`POST /api/v1/deliveries` 对 `worktree` 线程省略 `revision_id` 时自动捕获当前不可变 AHG1 快照并执行计划与写入；显式传入 `revision_id` 与 `expected_revision_digest`（或 `decision_id`）时仍严格校验内容新鲜度与批准绑定，工作树漂移返回 `409 STALE_REVISION`。
- **中断保护与幂等**：交付按 `planned → committing → committed / failed / uncertain` 推进，写入前持久化 `committing` 意图并留存 5 秒独立回写窗口。响应丢失时复用原 `idempotency_key` 或调用 `{"op":"probe","delivery_id":"…"}` 只读核实 Git 状态。确认 `failed` 后排除原因再换新幂等键重试。
