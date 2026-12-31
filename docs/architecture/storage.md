# 本地数据与崩溃恢复

> 何时读：改动 SQLite 表结构、迁移、`runs`/`resource_state` 状态机或启动崩溃对账时读。

一个数据目录对应一个引擎。工作台从 SQLite 读取任务和审阅证据，从快照目录读取已捕获的内容，从 Git 核实交付结果。未捕获的编辑仍在工作树中。

## 打开数据目录

[宿主](../../engine/embedded/embedded.go)加载运行器配置后，由 [Store](../../engine/internal/store/store.go) 独占 `engine.lock`。锁以系统句柄为准，竞争失败返回 `ENGINE_LOCKED`。关闭时先关数据库，最后释放锁。同时运行两个独立实例需要不同的 `--data-dir`。

`engine.db` 使用单连接、WAL、`synchronous=FULL`、外键约束和 5 秒忙等待。写事务以 `BEGIN IMMEDIATE` 取得写锁，实体与对应事件一起提交。`snapshots/` 保存修订清单及内容。仅复制数据库无法还原完整差异或工作树。

`PRAGMA user_version` 标识存储版本。空库依次应用 [v0001](../../engine/internal/store/v0001.sql) 和 [v0002](../../engine/internal/store/v0002.sql)。打开已有库时检查版本与表是否匹配，运行 `quick_check` 和 `foreign_key_check`。非空无版本库、未知版本或完整性错误会阻止启动。v1 升级后保留旧会话引用，`session_resumable` 默认为 0，下一轮先建立新会话。升级不会补造旧输出。

## v2 的十张 STRICT 业务表

| 表 | 记录及约束 |
|---|---|
| `repos` | `repo_id` 对应唯一的 `root_path`，保存默认分支。登记过的路径仍受宿主授权范围约束。 |
| `works` | 一个仓库可有多个 Work。每个 Work 独占 `worktree_path`，记录工作分支、目标分支和基线提交。 |
| `runs` | 同一 Work 内 `attempt` 唯一，区分 `agent` 与 `check`。保存进程范围及会话引用，另用 `session_resumable` 记录能否续接。 |
| `run_outputs` | 每个 Run 至多一行。保存最终 UTF-8 尾部、`truncated` 和可空的 `next_cursor`。缺行与空字符串有不同语义。 |
| `interactions` | 同一 Run 内 `request_id` 唯一。待决请求没有决定和决定时间。仅有范围的 T1 请求可获本轮授权。 |
| `revisions` | 每个 Work 按 `seq` 串成修订链。除 `stale`、`delivered` 外至多一条候选。身份、来源、父修订、基线和指纹不可改，禁止删除。 |
| `checks` | 绑定修订 ID、内容指纹和命令指纹。每个修订的同名检查至多一条有效记录，保留失效历史。 |
| `decisions` | 每个修订至多一条有效决定。记录 `accept` 或 `reject`、内容指纹、目标指纹及评论。 |
| `deliveries` | 全局唯一幂等键。意图字段冻结。同一目标至多一条未决交付，同一决定至多一条非失败交付。成功时必须有对象形式的回执。 |
| `events` | 全局自增 `seq`，只允许追加。记录事件类型、可选 Work/Run 归属、JSON 载荷与时间。流式正文保存在输出窗口。 |

一次 [ReadSnapshot](../../engine/internal/store/snapshot.go) 用同一读事务取事件水位、仓库、任务、摘要和所选任务的证据。应用层补入可用配置、检查模板、存储故障提示与可执行操作。界面徽标只概括近况，审阅依据见[修订与交付](delivery.md)。

## 运行与资源释放

`runs.state` 表达执行结果。运行可以从 `queued` 或 `running` 开始，等待授权时可进入 `waiting_interaction`。终态为 `completed`、`failed`、`cancelled` 或 `interrupted`。另一个字段 `resource_state` 决定能否再次写入。

- `active` 对应未结束的运行。每个 Work 至多一个尚未静默的 Agent 写运行。不同 Work 可并行。
- `draining` 表示已有逻辑终态，尚未确认进程树退出。即使界面显示失败或取消，也不能据此释放工作树。
- `quiescent` 表示进程范围已静默。最后一个占用者退出后才能重新捕获、同步或交付。同一修订上不同名称的检查可以并行，进行中的检查阻止新写运行和批准。

[进程监督器](../../engine/internal/proc/supervisor.go)在 Unix 上管理进程组，在 Windows 上通过 [Job Object](../../pkg/winjob) 跟踪进程树。父进程的退出码与整个进程范围是否已经清空分别判断。

正常结束时，Agent 输出、终态和需要生成的修订一起提交。检查运行则提交检查证据、终态和必要的修订。捕获失败时可保留输出及 `REVISION_CAPTURE_FAILED`，排除原因后手动捕获。若结果写入持续失败，引擎尝试只记录 `RUN_OUTPUT_UNAVAILABLE` 或 `CHECK_RESULT_UNAVAILABLE`。连失败记录也无法写入时，Work 仍被占用。恢复存储后对相应运行点 **Stop** 重试结算，然后重新检查工作树。

## 重启顺序

正常宿主在接受请求前执行[启动对账](../../engine/internal/reconcile/reconcile.go)。恢复过程不会续跑任务、替用户批准请求或重发交付命令。

1. [同一事务](../../engine/internal/store/reconcile.go)把待决交互标为 `rejected_on_recovery`，未结束的 Run 标为 `interrupted` 和 `draining`，在途检查标为 `interrupted` 且失效。`planned` 交付以 `DELIVERY_NOT_STARTED` 失败。
2. 逐个核实 `draining` 的进程范围。未登记进程范围或确认范围已空时转入 `quiescent`。无法证明为空时记录阻塞原因，继续禁止写入。
3. 对 `committing` 交付只读探测 Git，按证据更新回执。既有 `uncertain` 交付可由用户[再次核验](../reference/local-api.md#delivery)。探测失败或超时保留不确定性。
