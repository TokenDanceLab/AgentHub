# 本地数据与崩溃恢复

> 何时读：改动 SQLite v4 表结构、打开与升级路径、物理目录写锁、`runs`/`resource_state` 状态机或启动崩溃对账时读。

一个数据目录对应一个本地 `Environment`（引擎实例）。工作台从 SQLite v4 读取环境配置、项目、线程、完整运行项历史和执行记录，从快照目录读取已冻结修订，从 Git 实时计算工作区 Diff 并核实交付结果。

## 打开数据目录

[宿主](../../engine/embedded/embedded.go)加载运行器配置后，由 [Store](../../engine/internal/store/store.go) 独占 `engine.lock`。锁以系统句柄为准，竞争失败返回 `ENGINE_LOCKED`。关闭时先关数据库，最后释放锁。同时运行两个实例需要不同的 `--data-dir`。

`engine.db` 使用单连接、WAL、`synchronous=FULL`、外键约束和 5 秒忙等待。写事务以 `BEGIN IMMEDIATE` 取得写锁，实体与对应事件一起提交。`snapshots/` 保存冻结修订清单及内容，`worktrees/` 为默认外置 Worktree 托管根目录，`scratch/` 为可选 Scratch 项目目录。

## 版本 4 与从 v3 自动升级

`PRAGMA user_version` 标识存储版本，当前版本为 4。

- **空库**：先执行 [v0003.sql](../../engine/internal/store/v0003.sql)，再顺序运行 v3 与 v4（[v0004.sql](../../engine/internal/store/v0004.sql)）迁移并写入 `user_version = 4`（共 14 张 STRICT 表）。
- **历史 v3 库（12 张或 13 张表）**：打开流程先核对 v3 必备核心表并补齐 v3 增量结构，随后在同一事务内执行 v4 迁移（创建 `run_items`、为 `threads` 补齐谱系列、为 `thread_queue` 补齐 `context_refs_json`，并把既有 `run_outputs.items_json` 幂等回填至 `run_items`），写入 `user_version = 4`，最后校验 14 张目标表并运行 `quick_check` 与 `foreign_key_check`。
- **当前 v4 库（14 张业务表）**：校验 14 张表并运行 `quick_check` 与 `foreign_key_check`。
- **更旧的 v1 / v2 库**：空库自动重置升级到 v4；包含既有 `repos` 或 `works` 数据的旧版数据库返回 `SCHEMA_UNSUPPORTED`，不会覆盖已有数据。

[迁移器](../../engine/internal/store/migrate.go)按版本升序维护幂等迁移步骤（v3、v4）。每个步骤在单个 `BEGIN IMMEDIATE` 事务中执行（连接 DSN 使用 `_txlock=immediate` 预先取得写锁），并在同一事务内写入 `PRAGMA user_version`；任一步失败整体回滚，数据库保留原版本号，修复后可重跑。校验阶段缺少目标版本必需的表时返回 `STORE_CORRUPT`，不会删除或重建已有表。

### 失败与恢复

1. 停止所有使用该数据目录的实例，确认没有进程持有 `engine.lock`。
2. 备份 `engine.db`、`engine.db-wal` 与 `engine.db-shm`。
3. 迁移或补列在中途失败时，事务已回滚，数据库保持原版本；修复磁盘空间、权限等外部原因后重新启动引擎即可重跑。
4. 返回 `STORE_CORRUPT` 时，从备份恢复后重试；没有备份时先在副本上排查，不要手工删表。返回 `SCHEMA_UNSUPPORTED` 表示数据库来自更高版本或不受支持的旧结构，需使用对应版本或从备份恢复。
5. `quick_check` 或 `foreign_key_check` 失败时不开放服务。

## v4 的十四张 STRICT 业务表

| 表 | 记录及约束 |
|---|---|
| `environment_meta` | 单行环境元数据，保存持久 `environment_id`、自增 `epoch` 与默认设置（`default_env_mode`、`worktree_root`、`branch_prefix`、`default_runtime_mode`、`enabled_harnesses`、`custom_harnesses`、`mcp_servers`、`disabled_skills`）。 |
| `projects` | `project_id` 对应唯一的 `workspace_root`，记录 `name`、`is_scratch`、`pinned`、`state` 与项目级设置覆盖（含 `mcp_servers`、`disabled_skills`、`approved_skills`）；不强制要求 Git 仓库。 |
| `project_command_approvals` | 记录用户按 `(project_id, command_hash)` 批准过的 `agenthub.json` 自定义命令，命令变更即失效。 |
| `threads` | 隶属于 `projects`。保存 `env_mode`（`local` / `worktree`）、`runtime_mode`（`supervised` / `auto_edit` / `full_access`）、默认 `model` / `reasoning_effort`、物理 `workspace_path`、可选分支与基线，以及谱系字段（`parent_thread_id`、`origin_kind`、`fork_after_run_id`），状态为 `active` / `settled` / `archived`。 |
| `runs` | 同一 Thread 内 `attempt` 唯一，区分 `agent` 与 `check`，记录使用的 `harness_id`、`model`、`reasoning_effort`，并冗余记录物理 `workspace_path`。通过部分唯一索引强制同一物理目录同时至多一个未静默的 `agent` 写 Run。 |
| `run_outputs` | 每个 Run 至多一行。保存最终 UTF-8 尾部、兼容快照 `items_json`、`truncated` 和可空的 `next_cursor`。缺行与空字符串语义不同。 |
| `run_items` | 按 `(run_id, item_id)` 持久化每个 Run 的完整结构化工作流项（`reasoning`/`tool`/`message`/`plan`/`usage`/`notice`），以稳定 `position` 排序，终态与输出原子落盘，支撑分页历史、导出与跨线程引用。 |
| `thread_queue` | 每个 Thread 按 `position` 持久化的待发追问队列，记录 `harness_id`、`model`、`reasoning_effort`、`runtime_mode`、`resume_session`、`context_refs_json` 与指令，不占用 `runs_writer_lock`。当前 Run 正常静默完成后由引擎出队派发下一条；崩溃、取消或失败时保留队列由用户决定。 |
| `interactions` | 同一 Run 内 `request_id` 唯一。待决请求没有决定和决定时间。仅有范围的 T1 请求可获本轮授权。 |
| `revisions` | 每个 Thread 按 `seq` 串成修订链。除 `stale`、`delivered` 外至多一条候选。身份、来源、父修订、基线和指纹不可改，禁止删除。 |
| `checks` | 绑定修订 ID、内容指纹和命令指纹。每个修订的同名检查至多一条有效记录，保留失效历史。 |
| `decisions` | 每个修订至多一条有效决定。记录 `accept` 或 `reject`、内容指纹、目标指纹及评论。 |
| `deliveries` | 全局唯一幂等键，`decision_id` 可空以支持轻量一键交付。意图字段冻结，同一目标至多一条未决交付，成功时必须有对象回执。 |
| `events` | 全局自增 `seq`，只允许追加。记录事件类型、可选 Thread/Run 归属、JSON 载荷与时间。流式正文保存在输出窗口。 |

一次 [ReadSnapshot](../../engine/internal/store/snapshot.go) 在同一读事务中取事件水位、环境元数据、项目、线程、摘要和所选线程详情。应用层动态补入每个项目的 `vcs`（单仓/多仓/普通文件夹）与 `agenthub.json` 配置状态、运行器列表、内置检查模板和可执行操作。

## 运行与物理目录写锁

`runs.state` 表达执行结果。运行可以从 `queued` 或 `running` 开始，等待授权时可进入 `waiting_interaction`。终态为 `completed`、`failed`、`cancelled` 或 `interrupted`。另一个字段 `resource_state` 决定物理工作区能否再次写入。

- `active` 对应未结束的运行。`runs_writer_lock` 索引按物理 `workspace_path` 强制串行：同项目下多个 `local` 线程共享同一路径，写 Run 自动串行；多个 `worktree` 线程拥有各自独立目录，可以并行。
- `draining` 表示已有逻辑终态，尚未确认进程树退出。在确认静默前，不释放该物理目录的写锁。
- `quiescent` 表示进程范围已静默。最后一个占用者退出后才允许新写 Run、基线同步或交付。同一线程上不同名称的检查可以并行，进行中的检查阻止新写 Run 与交付。

[进程监督器](../../engine/internal/proc/supervisor.go)在 Unix 上管理进程组，在 Windows 上通过 [Job Object](../../pkg/winjob) 跟踪进程树。父进程的退出码与整个进程范围是否已经清空分别判断。

## 重启顺序

正常宿主在接受请求前执行[启动对账](../../engine/internal/reconcile/reconcile.go)。恢复过程不会续跑任务、替用户批准请求或重发交付命令。

1. [同一事务](../../engine/internal/store/reconcile.go)把待决交互标为 `rejected_on_recovery`，未结束的 Run 标为 `interrupted` 和 `draining`，在途检查标为 `interrupted` 且失效。`planned` 交付以 `DELIVERY_NOT_STARTED` 失败。
2. 逐个核实 `draining` 的进程范围。未登记进程范围或确认范围已空时转入 `quiescent`。无法证明为空时记录阻塞原因，继续禁止写入。
3. 对 `committing` 交付只读探测 Git，按证据更新回执。既有 `uncertain` 交付可由用户[再次核验](../reference/local-api.md#delivery)。探测失败或超时保留不确定性。
