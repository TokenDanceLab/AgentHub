# 核心术语表

> 何时读：撰写代码、接口、界面文案或 RFC 时确认 `Thread`、`Turn`、`Run`、`Session Ref`、`Harness`、`Agent` 等术语的含义与边界时读；安全边界见[安全模型](../architecture/security.md)，总体结构见[运行架构](../architecture.md)。

本表统一界面、API、事件载荷、RFC 与测试中的用词。除末尾单列的「RFC-008 提案术语」外，条目以当前代码为准。

| 术语 | 定义 |
|---|---|
| **Environment** | 一个运行 AgentHub Engine 的本机实例，持有持久 `environment_id`、数据目录 `epoch` 与单调 `events.seq`。 |
| **Project** | 锚定在一个已授权本地目录（`workspace_root`）的工作空间记录，不要求是 Git 仓库；Git 能力按目录状态动态探测。归档或删除项目只改记录状态，不删除磁盘原目录。 |
| **Workspace** | 实际承载文件与进程写入的物理目录：`local` 线程指项目 `workspace_root`，`worktree` 线程指独立 Git checkout，Scratch 线程指 `<data_dir>/scratch/<thread_id>`。 |
| **Thread** | 用户长期保留的一条对话，隶属于 Project 或受管 Scratch，生命周期为 `active → settled → archived`；历史、队列、审批与交付都归属 Thread。 |
| **Turn** | 用户发起的一轮对话；发送时进入线程，运行期间提交的追问先进入持久化队列 `thread_queue`。 |
| **Run** | 引擎记录的一次执行（`runs` 表一行），可为 Agent 执行（`agent`）或检查（`check`）。排队的 Turn 在派发前还没有 Run，检查 Run 也不对应一次用户对话，因此 Turn 与 Run 不是同一概念。 |
| **Attempt** | 同一 Thread 内执行的顺序编号，`(thread_id, attempt)` 唯一；它表示线程内第几轮，不是失败重试次数。 |
| **Session Ref** | 某个运行器原生的可续接会话引用（`runs.harness_session_ref`），可随运行器配置或上下文失效。`ThreadDetail.active_session_ref` 取该线程最近一个非空引用；换 Harness 不影响 Thread 与历史。 |
| **Harness** | 启动和驱动一个运行器的工程配置（`HarnessProfile`）及其驱动（ACP 或 CLI），由引擎以子进程和进程树监督执行。 |
| **ProviderAdapter** | `engine/internal/harness` 中负责发现运行器模型、思考强度、版本与本地配置并归一化的适配器接口；探测不修改运行器状态。 |
| **Agent** | 用户在界面中选择的智能体，对应一个 Harness 及所选模型与思考强度。 |
| **Run Item** | Run 内的结构化工作流项：`reasoning`、`tool`、`message`、`plan`、`usage`、`notice`；当前保存在 `run_outputs.items_json` 尾窗中，带脱敏后的正文与稳定 `item_id`。 |
| **Interaction** | 运行器向用户发起的待决请求（权限确认、澄清提问、计划确认等），`(run_id, request_id)` 唯一；只有用户可决定，重启后统一为 `rejected_on_recovery`。 |
| **Revision** | Thread 内的不可变内容快照，按 `seq` 串成修订链，以 `AHG1` 内容指纹标识。 |
| **Delivery** | 把修订写入 Git 的动作（`branch` 或 `local_apply`），绑定幂等键、`AHG1` 与 `AHT1`，状态为 `planned → committing → committed / failed / uncertain`；中断后用只读 `probe` 核验。 |
| **Skill** | 按开放 `SKILL.md` 格式组织的指令包，向模型提供上下文与流程。数据目录与用户目录的 Skill 默认可用；仓库内的 Skill 默认禁用，需要按内容哈希在项目内批准；禁用只能增加不能放宽。 |
| **MCP Server** | 通过 `mcp_servers` 配置并由引擎注入运行器会话的外部 MCP 服务（`stdio` 或 `http`）。配置只使用 `${ENV}` 变量引用；是否注入取决于运行器能力位。 |
| **Bot** | 尚未作为独立产品概念引入；等出现独立身份、权限或消息语义时再定义。多 Bot 身份设计见 RFC-008。 |

## 用词规则

- 叙述用户发起的一轮对话时用 **Turn**；`run` / `run_id` 只用于引擎记录的执行（含检查）。需要表达队列中尚未执行的对话时，不要称其为 Run。
- **Session** 不是 Thread 的同义词：Session 只指运行器原生会话引用（Session Ref）或浏览器会话 Cookie（`ah_session`）；持久对话一律称 Thread。
- 用户侧称呼用 **Agent**，工程配置用 **Harness**，模型发现实现用 **ProviderAdapter**。

## RFC-008 提案术语

以下概念尚未在 Phase A 实现，保留为后续阶段的设计口径，细节见 [RFC-008](../rfcs/008-session-primitives-open-skills-dual-mcp.md)。

| 术语 | 定义 |
|---|---|
| **Fork** | 从源 Thread 的非在途前缀创建新 Thread，复制到指定 Run 边界为止的 `run_items`，记录 `parent_thread_id` 与 `fork_after_run_id`；不继承在途 Run、待决交互、队列、审批、交付或 Session Ref。 |
| **Handoff** | 在预算内把上下文摘要迁移到另一 Harness / 模型续接的动作；原始 `run_items` 保留完整，摘要不覆盖历史。 |
| **Delegation** | 父 Thread / 父 Run 经协作 MCP 创建子 Thread 的异步委托，记录父子 ID、状态与 `result_summary`；深度上限 2，单父活跃子任务 ≤ 8，父取消时级联取消后代，权限只缩不扩。 |
| **协作 MCP** | 引擎为单个 Run 自托管的回环 MCP 端点，使用随 Run 生灭的独立令牌，按深度、来源与权限上限裁剪工具；不含审批、交付或设置写入。 |
