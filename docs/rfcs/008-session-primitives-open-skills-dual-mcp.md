# RFC-008 · 会话原语、开放 Skills 与双向 MCP

> 何时读：设计或实现会话谱系与 Fork / Handoff、开放 `SKILL.md` 技能、出向与协作 MCP、多会话与多 Bot 协作，或评估 SQLite `v0004` 迁移时读；现行契约见[运行架构](../architecture.md)与[安全模型](../architecture/security.md)，长期演进见 [RFC-005](005-remote-access-and-evolution.md)。

- **状态**：Active Direction（Phase A 部分已实现，未完成项见第 7 节）
- **相关文档**：[运行架构](../architecture.md) · [安全模型](../architecture/security.md) · [核心术语表](../concepts/glossary.md) · [决策记录](../decisions.md) · [路线图](../../ROADMAP.md)

AgentHub 目前通过运行器的会话引用续接对话。切换运行器后，用户需要手动整理之前的工作。引擎保留的输出窗口也不足以支持完整搜索和历史分叉。

本提案讨论如何保存可移植的对话记录、复用项目技能，以及让运行器访问用户配置的 MCP 服务。跨会话委派依赖这些能力，安排在后续阶段。

## 1. 背景

单机工作台已经能并行运行多个 Agent，但以下几类需求缺少可靠的基础：

| 问题 | 当前实现与限制 | 直接影响 |
|---|---|---|
| 会话续接绑定在运行器上 | 运行器会话引用只记录在单次 Run（`runs.harness_session_ref`），续接按 `(thread_id, harness_id)` 查最近一轮 Agent 记录；`ThreadDetail.active_session_ref` 只是最近一个非空引用。没有 Thread 谱系、Fork 或 Handoff。 | 换运行器后上下文留在旧会话；无法从历史节点分叉；无法把长会话迁移到另一模型。 |
| 历史只保留尾窗 | `run_outputs` 保存每 Run 最近 256 KiB 与运行中最近 1,024 帧，结构化项在 `items_json`。 | 全局搜索、Fork、Handoff、用量查看与完整导出都缺少可信数据源。 |
| Skill 无法跨运行器复用 | 只有运行器会话内存中的 ACP `available_commands`，没有文件标准、`$skill` 触发或开关。仓库内容也不能直接当作可信指令。 | 每个运行器各自维护私有技能；用户无法把工作流带换到另一个 Harness。 |
| 外部 MCP 与跨会话协作缺失 | ACP 驱动的 `session/new|load|resume` 曾把 `McpServers` 置空，`Probe` 丢弃 `mcpCapabilities`；内置 MCP 只有手工 `agenthub mcp --thread` 的四个工具。 | 运行器无法访问用户配置的 MCP 服务；会话之间无法通过受控接口异步协作。 |

工程约束同样影响实现顺序：`app.Service` 的 `EngineService` 接口有 36 个方法，同时持有运行生命周期、线程锁、探测缓存与工作树初始化状态；前端收到 `change` 后重读完整快照；`ExecutionPane` 拆分后仍留有队列派发竞态（先出队再启动、立即发送先启动再删除队列项）。这些是后续阶段优先收口的地方。

## 2. 目标与非目标

**目标**

- **G1 会话原语归属引擎**：Thread 谱系、可移植 Fork、预算化 Handoff、全量 `run_items`、Transcript Export 与全局搜索以引擎 SQLite 为真源，不依赖运行器私有历史。
- **G2 开放 Skills**：发现并解析标准 `SKILL.md`，通过 `$skill` 触发；运行器声明原生支持时透传，否则有界提示注入；仓库来源需按内容哈希批准，开关只减不加。
- **G3 双向 MCP**：出向 MCP 按能力位过滤并注入 ACP 会话建立路径，配置只允许 `${ENV}` 引用；协作 MCP 为每个 Run 发放独立作用域令牌。
- **G4 多会话与多 Bot 协作**：`parent_thread_id`、持久 `delegations`、异步唤醒、深度与并发上限、级联取消与 `#thread` 上下文引用成为引擎约束。
- **G5 渐进演进**：Phase A 不改 schema；Phase B 的 `v0004` 只做增量加列与加表，既有 v3 数据保留、迁移幂等。

**非目标**

- 不实现多租户、云端服务、Connect、Relay、IM Service 或远程鉴权；这些属于 RFC-005 阶段 4–6。
- 不做技能市场或远程注册中心；Skill 只提供模型可读的指令，不新增执行入口或工具。
- 不做通用工作流引擎：委派是有界异步父子任务加摘要回传，不提供 DAG 编排、定时调度、重试策略语言或阻塞等待工具。
- 不引入新的存储引擎或重型依赖：继续单文件 SQLite WAL；FTS5 仅作可选加速，缺失时降级扫描。
- 不重做 RFC-007 已延后的能力：PTY 终端、Forge PR 托管、每轮隐藏 Git ref 自动回滚。

## 3. 依赖关系与前置工作

四个原语不是彼此独立的。Fork、Handoff、搜索与导出都依赖历史数据的完整与一致；Skills 与 MCP 汇聚到 `domain.SessionSpec` 后由驱动按能力位消费；协作委派同时依赖会话谱系与 `run_items`。因此先做以下收敛，再在其上叠加协作能力。

| # | 工作 | 落点与边界 | 状态 | 为什么需要 |
|---|---|---|---|---|
| 1 | 收敛 `app.Service` 协作者 | 在 `engine/internal/app` 内抽出运行生命周期（创建、取消、结束、队列派发与恢复）与会话准备（设置读取、Skills 选择、MCP 解析与执行上下文构建）；HTTP 可保留组合接口，内部按窄接口调用 | **未完成**（仍为单结构，`runDirector` / `threadWriter` / `approvalGate` 未抽出） | 委派、级联取消与权限只缩不扩需要明确的共享事务边界 |
| 2 | 增量线程刷新与 SSE 补读 | `GET /api/v1/threads/{id}` 与轻量 `GetHealth` 已实现；补 `Last-Event-ID` / `?since=<seq>` 回放与 `{kind:"reset"}` 溢出信号，前端把线程摘要与选中线程详情分开缓存 | **未完成**：`GET /api/v1/threads/{id}` 与轻量 `GetHealth` 已实现，但前端收到 `change` 仍刷新完整快照，SSE 尚无回放与 `reset` | 多会话并发时全量快照刷新成本随线程数放大 |
| 3 | 声明式能力位与 `SessionSpec` | `HarnessCapabilities` 已有 `mcp_stdio`、`mcp_http`、`mcp_sse`、`native_skills`、`session_resume`、`session_fork`、`steer`；`app` 物化 `domain.SessionSpec`（MCP、Skills 前缀、模式上限）到 `TurnRequest`；`acp/approval_mapper.go` 已拆出 | **已实现**（`session_fork` 与 `steer` 仅保留能力位，驱动尚未消费） | 编排层只读能力位，不按运行器名称分支 |
| 4 | 事务迁移器 `store/migrate.go` | 顺序编号迁移表，每个迁移在单个 `BEGIN IMMEDIATE` 事务内执行，配 `pragma_table_info` / `IF NOT EXISTS` 幂等守卫，并写入 `PRAGMA user_version` | **已实现（版本 3）** | `v0004` 需要可审计的迁移路径与失败回滚 |
| 5 | 拆分 `ExecutionPane` 与开放注册表 | 已抽出 `useComposer.ts` 与 `useThreadFind.ts`；`PreviewRegistry` 与 `registerPreviewRenderer` 已开放；检查器标签与命令面板走注册表 | **已实现**；立即发送与自动派发仍需引擎提供原子队列派发 | `$skill`、`#thread` 与引用卡片都落在输入框，先收口状态与注册表 |

后端包的职责边界（均已登记在 `engine/internal/architecture/architecture_test.go` 的边表中）：

- `internal/skills`（已实现）：只读扫描 `SKILL.md`、解析 `$skill`、构建有界提示前缀。
- `internal/mcpconfig`（已实现）：校验、合并与物化出向 MCP 配置，按传输过滤。它不建立 MCP 连接；真正的连接由 ACP 运行器根据注入的 `mcpServers` 建立。
- `internal/mcp`（当前为手工 `--thread` 的 CLI MCP 工具；协作 MCP 尚未实现）：后续协作 MCP 端点与令牌只经窄接口调用 `app`。

## 4. 核心设计

### 4.1 原语一：会话原语（Session Primitives）

**当前状态。** 会话续接引用保存在每次 Run 的 `runs.harness_session_ref`；`ThreadDetail.active_session_ref` 由读取时取该线程最近一个非空引用得到，不单独持久化。续接只查询同一 Thread、同一 Harness 的最近一轮 Agent 记录。`run_outputs` 保存每 Run 尾窗与 `items_json`。

**目标模型（Phase B）。**

- **身份分层**：Thread 是唯一持久主身份；`threads.active_session_ref` 保存显式绑定 JSON `{harness_id, session_id, fingerprint, bound_at}`，单次 Run 的 `harness_session_ref` 只作历史审计。`fingerprint` 是运行器 Profile 非密配置摘要（剔除 `auth_env_keys` 与所有密钥值）加环境标签，只用于判断引用是否陈旧。绑定在任何 `session/prompt` 之前持久化；指纹不匹配视为无会话，需 `resume_session` 显式发起握手，不跨 Harness 猜测续接。
- **谱系字段**：`threads` 以增量列表达来源：`parent_thread_id`、`origin_kind`（`root | fork | delegate | side_chat`）、`fork_after_run_id`、`delegation_depth`、`created_by`（`human | agent`），并以 `mode_ceiling` 收口权限上限、`tool_overrides_json` 承载线程级收窄项。血缘只用于溯源与权限计算，不赋予额外能力。
- **可移植 Fork**：只允许从源 Thread 的非在途终结 Run 边界创建。省略 `fork_after_run_id` 时取最后一个终态 Run；源线程存在运行中 Run 且未指定更早边界时拒绝（`fork_boundary_in_flight`）。新 Thread 复制边界（含）之前的 `run_items` 作为种子历史，记录 `parent_thread_id` 与 `fork_after_run_id`，`origin_kind='fork'`、`created_by='human'`、`delegation_depth=0`。Fork 不继承在途 Run、待决交互、队列项、修订/检查/决定/交付、审批或源 `active_session_ref`；工作区策略沿用来源配置，但 `worktree` 一律新建独立 checkout，`local` 共享目录仍由 `runs_writer_lock` 串行。新线程新建运行器会话，种子历史经预算化回放或 Handoff 进入首轮上下文。
- **预算化 Handoff**：在同一 Thread 内把后续 Turn 迁移到另一 Harness / 模型。引擎按固定预算（默认 16,000 token，可在环境设置收窄，不扩大）从 `run_items` 生成确定性摘要：目标与约束、关键决定、已改文件与当前 Diff 摘要、未完成事项、可回读引用（`run_item_id` 与文件路径）。摘要不包含已脱敏剥离的密钥；新会话绑定成功后更新 `active_session_ref`，旧引用只留在历史 Run 行。摘要超出预算时按优先级截断，并在 `notice` 中记录被省略区间。
- **全量 `run_items`**：每个结构化工作流项（`reasoning`、`tool`、`message`、`plan`、`usage`、`notice`）产生时落 `run_items`，以 `(run_id, item_id)` 为主键、`seq` 为 Run 内顺序；`plan` 与 `usage` 同类原地覆盖并更新 `updated_at`。`run_outputs` 降级为流式与终态尾窗缓存，不再是历史真源；终态读取、搜索、Fork、Handoff、用量检查与导出统一读 `run_items`。
- **Transcript Export**：当前 Phase A 已提供 `GET /api/v1/threads/{id}/export?format=md|json`，导出线程元数据、每个 Run 的 `kind`（`agent` / `check`）、状态、指令原文与已落盘输出；尚未落盘或缺少输出记录的 Run 标记 `output_unavailable: true`，不伪装为空输出；不为 Run 输出 `runtime_mode`，因为历史运行时的模式没有被持久化。Phase B 改为从 `run_items` 生成完整导出，Markdown 按 Run 展开结构化项，工具调用保留名称与摘要、省略大块原始输出。
- **全局搜索**：`GET /api/v1/search?q=&project_id=&limit=` 在 `run_items` 上按 Thread 聚合检索（最小查询长度 2，结果含 `thread_id`、`run_id`、`item_id`、`kind` 与不超过 200 字符的命中片段）。SQLite 构建带 FTS5 时使用 `run_items_fts` 虚拟表与触发器加速；缺失时对 `message` / `reasoning` / `notice` / `tool` 做有上限的扫描，结果按 `updated_at` 倒序稳定排序。归档线程默认排除。

### 4.2 原语二：开放 Skills

**发现根与优先级（与当前实现一致）：**

| 优先级 | 发现根 | `source` | 信任级别与默认状态 |
|---|---|---|---|
| 1 | `<data_dir>/skills/<slug>/SKILL.md` | `data` | 环境安装目录，默认启用 |
| 2 | `~/.agents/skills/<slug>/SKILL.md` | `user` | 当前系统用户目录，默认启用 |
| 3 | `<workspace_root>/.agents/skills/<slug>/SKILL.md` | `project` | 仓库内容，默认禁用 |
| 4 | `<workspace_root>/.claude/skills/<slug>/SKILL.md` | `project` | 仓库内容，默认禁用 |

- 同名 slug 以高优先级根为准并覆盖低优先级条目；仓库内未获批准的 Skill 不遮挡其他来源的同名 Skill。
- **仓库 Skill 批准**：`.agents/skills` 与 `.claude/skills` 中的 Skill 在 `SkillSummary` 中标记 `approval_required: true`、`approved: false`。用户在 **Settings → Skills & MCP** 明确批准后，项目设置 `approved_skills` 记录映射 `{ "<slug>": "<sha256(SKILL.md)>" }`，把批准绑定到精确内容；`SKILL.md` 内容变化导致 `content_hash` 改变，旧批准失效，需要重新批准。`SkillSummary` 暴露 `content_hash`、`approval_required`、`approved`、`disabled_by`（`environment` / `project` / `both`）。
- **文件约束**：一个 Skill 是含 `SKILL.md` 的目录；frontmatter（受限 YAML 子集，不新增外部依赖）必须含 `name`（小写 slug，与目录名一致）与 `description`（≤1,024 字符），可选 `user-invocable: false` 排除出 `$skill` 调用集合。单个 `SKILL.md` 上限 64 KiB，每个发现根最多 200 个目录项；经 `pkg/pathguard` 校验不得经符号链接或 `..` 逃出根目录；非法条目被跳过，不影响其他 Skill。
- **Composer 触发**：统一正则 `(?:^|\s)\$([a-z][a-z0-9-]{0,63})(?=\s|$|[,.;:!?])`，刻意不匹配 `$5`、`$10k`、`$HOME` 等片段。只有在当前有效 Skill 集合内的 token 才解析为引用；未知 `$token` 保留为普通文本，不报错。
- **注入与透传**：
  - 未声明 `native_skills` 的运行器走有界提示注入：引擎把所选 `SKILL.md` 正文拼入 `<agenthub-skills>` … `</agenthub-skills>` 上下文块，单技能 ≤4,000 token、整轮 ≤12,000 token（按 4 字节/token 估算），超出按 Markdown 标题边界截断并标注。注入块只进入本轮 `TurnRequest`，不重复写入 `events` 或 `run_outputs`。
  - 声明 `native_skills` 的运行器由驱动将用户原文与 `$skill` token 原样交给运行器，由运行器原生发现与加载。**当前限制**：发送前不会剥离已禁用或未批准的原生 Skill token，因此原生运行器是否尊重禁用列表取决于运行器自身；后续阶段应在透传前剥离并给出 `notice`，或在界面明确披露此限制。
- **只减不加的开关**：有效集合 = 基础可用 − 环境禁用 − 项目禁用 − 线程禁用 − 本次 Run 收窄。环境目录与用户目录默认进入基础可用；仓库来源只有获得项目内容哈希批准才进入基础可用。环境级禁用不能被项目或线程重新启用。`disabled_by` 标明禁用来源：`environment`、`project` 或 `both`。设置只由鉴权后的页面 / API 写入，Agent 与协作 MCP 没有设置写入路径；Skill 不新增工具、不提升 `runtime_mode`，正文中的命令仍按 T0/T1/T2 审批。

### 4.3 原语三：双向 MCP

两个方向共享三条底线：配置不落明文密钥、不按运行器名分支、不提供审批与交付工具。

**A. 出向 MCP（`internal/mcpconfig`）：把外部能力注入运行器会话。**

- **配置分层**：环境 `settings_json.mcp_servers` 与项目 `settings_json.mcp_servers` 按 server `name` 合并；项目同名项整体覆盖环境定义，可用 `enabled: false` 关闭环境级 server。Phase B 增加线程级 `tool_overrides_json.mcp_servers` 覆盖，复用现有 JSON 列，不新建配置表。保留名 `agenthub`、`agenthub-collab`、`agenthub_collab` 不可被用户配置占用。
- **`${ENV}` 引用边界**：`env`、`headers` 与 URL 中只允许 `${ENV_NAME}` 占位符与不构成凭据的字面片段；鉴权类头与 URL 内嵌凭据按校验拒绝并返回 `mcp_config_secret_literal`。物化只在会话启动瞬间发生；缺失或为空的变量使整台 server 跳过并记 `notice`（`mcp_server_skipped_missing_env`），不发送残缺配置，提示只报变量名与 server 名。物化后的值登记进该 Run 的 `proc.OutputFilter` 脱敏词表。
- **注入点与能力过滤**：ACP 驱动在 `session/new`、`session/load`、`session/resume` 三条路径携带按本次 `SessionSpec` 物化的 `mcpServers`；`session/fork` 尚未接入，随该能力位落地时补齐。stdio 由 Profile 的 `mcp_stdio` 放行；HTTP 需 Profile `mcp_http: true` 且对端 `initialize` 声明 `mcpCapabilities.http` 才注入，否则剔除并记诊断。CLI 或未声明 MCP 能力的运行器不注入。`internal/mcpconfig` 只负责配置校验、合并、物化与过滤；MCP 连接由运行器建立。
- **被动探测**：`Probe` 在 `initialize` 握手后尝试打开临时探测会话以发现模型与思考强度，只记录非密能力位到 `harness-probe-cache.json`，不拉起 MCP 服务器、不触发真实工具调用。

**B. 内向协作 MCP（`internal/mcp`）：让运行中的 Run 受控地读写协作状态（Phase B）。**

每个启用协作的 Run 启动一次性回环 HTTP 端点（随机端口、仅 `127.0.0.1`），以标准 MCP 传输注册进同一份 `mcpServers`，名固定为 `agenthub_collab`。每次 Run 用 CSPRNG 生成独立 256-bit 令牌，经 `Authorization: Bearer` 常量时间比对，令牌绑定 `run_id`、`thread_id` 与作用域，随 Run 终态销毁，不复用引擎 Bearer、`session.key` 或其它 Run 的令牌。

**每 Run 独立端点与共享端点的取舍。** 备选方案是共享一个引擎侧 MCP 端点，用按 Run 发放的作用域令牌区分调用方。每 Run 独立端口让令牌与监听生命周期直接绑定到单个 Run：Run 结束即关闭端口，不需要在共享端点上维护多 Run 的令牌路由、吊销与旧连接隔离；代价是每个启用协作的 Run 多一个短暂监听端口和一次绑定开销，因此只在启用协作的 Run 上启动。

| 工具 | 可用条件 | 行为与约束 |
|---|---|---|
| `delegate_task` | `delegation_depth < MaxDelegationDepth`；调用 Run 为活跃 Run | 在当前项目下创建子 Thread（`origin_kind='delegate'`、`created_by='agent'`）与 `delegations` 行并立即返回 `delegation_id` / `child_thread_id`；不阻塞等待子任务 |
| `task_status` | 归属调用方谱系 | 只返回状态、结果摘要与错误码等有界元数据，不返回子会话完整转录；谱系外 ID 按不存在处理 |
| `task_cancel` | 归属调用方谱系 | 幂等取消子 Run 并级联其未终态后代；已终态返回当前状态 |
| `thread_read` | 调用方自身、祖先链与由本链派生的后代 | 分页读取有界片段（单响应 ≤16 KiB，按 `run_items.seq` 游标），已脱敏，不跨项目、不跨环境 |

工具集按深度、来源与 `mode_ceiling` 裁剪：达到 `MaxDelegationDepth` 的子会话清单中不再出现 `delegate_task`。任何清单不包含审批、交付、修订决定、项目命令批准或设置写入。所有调用经窄接口进入 `app`，并在 `events` 留审计记录。

### 4.4 原语四：多会话与多 Bot 协作（Phase B / C）

**委派模型与上限。** 根 Thread `delegation_depth=0`，每层委派加一；运行时 `MaxDelegationDepth = 2`，schema 的 `CHECK` 同样限制为 `0..2`（放宽须新提案）。单个父 Thread 同时处于 `queued` / `running` 的子委派上限 8。`delegate_task` 指定的子会话 `runtime_mode` 缺省继承父 Run 当前模式，显式指定时有效值取 `min(父 runtime_mode, 父 mode_ceiling, requested)`，越权返回 `runtime_mode_escalation_denied`；`mode_ceiling` 由引擎写入且 Agent 不可修改。子 Thread 继承父的项目、`target_branch`、可用 Skills 与 MCP 集合的交集（只减不加）；`worktree` 子线程获得独立 checkout，`local` 子线程共享物理目录并受 `runs_writer_lock` 串行。超过深度返回 `delegation_depth_exceeded`，超过活跃子任务数返回 `delegation_limit_exceeded`；子线程 ID 由引擎生成，拒绝把既有祖先设为子线程（`delegation_cycle_denied`）。

**异步唤醒邮箱。** 协作 MCP 不提供阻塞等待工具。子 Run 进入终态时，引擎在同一事务内把 `delegations.state` 从 `queued` / `running` 迁移到 `completed` / `failed` / `cancelled` / `interrupted`，写入 `result_summary`（子线程最后助手消息的脱敏摘要，≤4 KiB；失败时为错误码加脱敏错误摘要），同时向父 Thread 的 `thread_queue` 追加一条引擎生成的唤醒项（固定模板 + 摘要；由状态迁移的条件更新保证恰好一次）。父 Thread 已 `archived` 时只记录状态不入队；父 Run 仍在运行时唤醒项按既有队列规则在其静默后派发，不打断当前 Turn。

**取消与收尾的事务边界。** `CancelRun(parent)` 在同一事务中把父 Run 与所有未终态后代 Run 标为取消意图并持久化；子 Run 的终态写入、`delegations` 状态迁移、`result_summary` 与父唤醒项入队在子 Run 收尾的同一事务中完成。进程树静默沿用既有 `draining → quiescent` 流程，确认静默后才释放物理目录写锁；协作 MCP 回环端点在 Run 终止且收尾事务提交后关闭。子失败不会自动令父失败，父通过 `task_status` 或唤醒摘要感知。重启对账对未终态委派沿用既有 `interrupted` 语义，不自动重试或续跑。

**`#thread` 上下文引用（Phase C）。** 输入框 `#<thread_id 前缀>` 经同项目内唯一前缀解析为带类型的引用项，以有界卡片展示标题、状态与最近若干条摘要，发送时物化为 `SessionSpec` 的只读引用；跨项目或存在歧义时要求完整 ID 或拒绝，不自动扩大到未授权目录。Agent 侧对应能力只有 `thread_read`，受谱系作用域约束。

**多 Bot 身份与阶段 5 预留。** 当前 Bot 身份只是 Thread 上的 `harness_id`、`model` 与 `created_by`，不另立实体；凭据继续按 Profile 的 `auth_env_keys` 隔离。`v0004` 只包含本节列出的谱系列，**不包含** `linkOrigin` 或线程级 `harness_id`；RFC-005 阶段 5 的远程委派若需要来源围栏或线程身份字段，将按当时需求追加新的迁移，不承诺在 `v0004` 一次定形。

## 5. SQLite `v0004` 迁移设计

`v0004` 只做增量：给 `threads` 增加 8 列、新增 `run_items` 与 `delegations` 两张 STRICT 表，不删除、不改名、不重写任何既有列或表。`store/migrate.go` 用顺序编号迁移表执行：先 `PRAGMA user_version` 预检，低于 4 时在单个 `BEGIN IMMEDIATE` 事务内应用下述语句并写回 `PRAGMA user_version=4`；每条语句再以 `pragma_table_info` / `IF NOT EXISTS` 守卫，重复执行或中途失败回滚后重跑均为安全空操作。高于当前支持版本的数据库由打开流程按 `SCHEMA_UNSUPPORTED` 拒绝，不提供降级写回。

```sql
-- v0004: session lineage, tools narrowing, durable run items, async delegations
ALTER TABLE threads ADD COLUMN parent_thread_id TEXT REFERENCES threads(thread_id) ON DELETE SET NULL;
ALTER TABLE threads ADD COLUMN origin_kind TEXT NOT NULL DEFAULT 'root'
  CHECK (origin_kind IN ('root','fork','delegate','side_chat'));
ALTER TABLE threads ADD COLUMN fork_after_run_id TEXT;
ALTER TABLE threads ADD COLUMN delegation_depth INTEGER NOT NULL DEFAULT 0
  CHECK (delegation_depth BETWEEN 0 AND 2);
ALTER TABLE threads ADD COLUMN mode_ceiling TEXT
  CHECK (mode_ceiling IS NULL OR mode_ceiling IN ('supervised','auto_edit','full_access'));
ALTER TABLE threads ADD COLUMN created_by TEXT NOT NULL DEFAULT 'human'
  CHECK (created_by IN ('human','agent'));
ALTER TABLE threads ADD COLUMN active_session_ref TEXT;
ALTER TABLE threads ADD COLUMN tool_overrides_json TEXT NOT NULL DEFAULT '{}';

CREATE TABLE IF NOT EXISTS run_items (
  run_id       TEXT    NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
  item_id      TEXT    NOT NULL CHECK (length(item_id) > 0),
  seq          INTEGER NOT NULL CHECK (seq > 0),
  kind         TEXT    NOT NULL CHECK (kind IN ('reasoning','tool','message','plan','usage','notice')),
  payload_json TEXT    NOT NULL CHECK (json_valid(payload_json)),
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL,
  PRIMARY KEY (run_id, item_id),
  UNIQUE (run_id, seq)
) STRICT;

CREATE TABLE IF NOT EXISTS delegations (
  delegation_id    TEXT    PRIMARY KEY,
  parent_thread_id TEXT    NOT NULL REFERENCES threads(thread_id) ON DELETE CASCADE,
  parent_run_id    TEXT    NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
  child_thread_id  TEXT    NOT NULL UNIQUE REFERENCES threads(thread_id) ON DELETE CASCADE,
  state            TEXT    NOT NULL CHECK (state IN ('queued','running','completed','failed','cancelled','interrupted')),
  result_summary   TEXT,
  created_at       INTEGER NOT NULL,
  updated_at       INTEGER NOT NULL
) STRICT;

CREATE INDEX IF NOT EXISTS delegations_parent_thread_state ON delegations(parent_thread_id, state);
CREATE INDEX IF NOT EXISTS delegations_parent_run ON delegations(parent_run_id);
```

**数据保留与幂等。**

- 既有行自动获得列默认值：`origin_kind='root'`、`delegation_depth=0`、`created_by='human'`、`tool_overrides_json='{}'`；`parent_thread_id`、`fork_after_run_id`、`mode_ceiling`、`active_session_ref` 为 `NULL`。
- 既有 `run_outputs` 原样保留。打开 v4 库时对没有 `run_items` 的历史 Run 回退读取 `run_outputs.items_json`；迁移期间不重写旧输出，新 Run 起同时写 `run_items` 与尾窗缓存。
- 迁移前由用户备份 `engine.db`（随 Phase B 提供升级说明）；迁移在单事务内完成，崩溃回滚保持版本 3，重开重跑即可；迁移后校验 15 张业务表与列集合匹配，否则 `SCHEMA_UNSUPPORTED`。
- MCP 与 Skills 配置复用 `environment_meta.settings_json`、`projects.settings_json`（含 `mcp_servers`、`disabled_skills`、`approved_skills`）与 `threads.tool_overrides_json`，不新增配置表；FTS5 索引 `run_items_fts` 在启动时按 SQLite 能力探测 best-effort 创建，不属于 schema 版本契约。

## 6. 安全与一致性不变量

完整威胁模型与现行防护见[安全模型](../architecture/security.md)。以下为待验证的引擎不变量：

1. **只缩不扩**：委派与 Fork 的有效权限恒为 `min(parent.runtime_mode, parent.mode_ceiling, requested)`，越权返回 `runtime_mode_escalation_denied`；Agent 与协作 MCP 无法修改 `runtime_mode`、`mode_ceiling`、项目设置或 Skill 批准项。
2. **审批与交付只走本机鉴权入口**：任何 MCP 工具清单或子会话清单不包含审批、交付、项目命令批准、修订决定或设置写入；审批继续由用户在本机入口决定。
3. **密钥不落盘**：出向 MCP 配置只允许 `${ENV}` 引用；缺失变量整台跳过；物化值进入该 Run 的 `OutputFilter` 脱敏词表；会话陈旧判定只用非密指纹；密钥不进入 SQLite、快照、事件、运行项、探测缓存、导出文本或错误消息。
4. **每 Run 最小作用域令牌**：协作 MCP 使用随 Run 生灭的独立 256-bit 令牌，恒定时间校验并绑定 `run_id` / `thread_id` / 作用域；不复用引擎 Bearer 或 `session.key`；工具集按深度、来源与权限上限裁剪，回环端点随 Run 终止关闭。
5. **深度、并发与无环**：`MaxDelegationDepth = 2`、单父活跃子任务 ≤ 8、委派图由引擎生成 ID 保证无环；`CancelRun(parent)` 级联取消未终态后代；子结果只以 ≤4 KiB 摘要回传父队列；不提供阻塞等待工具，避免父持写锁等待子。

## 7. 三阶段交付计划与验收

### Phase A · 零 Schema 变更（会话与上下文底座）

**已实现**

- 能力位与 `SessionSpec`：`HarnessCapabilities` 的 MCP / `native_skills` 位、`app` 物化 `SessionSpec`、`acp/approval_mapper.go`。
- 出向 MCP：`internal/mcpconfig` 校验、合并、`${ENV}` 物化与传输过滤；ACP 在 `session/new|load|resume` 注入 `mcpServers`；缺失变量与不支持传输产生 `notice`；物化值加入输出脱敏词表。
- 开放 Skills：`internal/skills` 只读发现（`data > user > project`）、frontmatter 解析、`$skill` 触发、有界提示注入；环境与项目 `disabled_skills`；仓库 Skill 内容哈希批准（`approved_skills`）；`SkillSummary` 增加 `content_hash`、`approval_required`、`approved`、`disabled_by`。
- 设置与接口：`PATCH /api/v1/environment/settings` 与项目 `PATCH` 按当前配置做部分更新，省略字段保持原值；`GET /api/v1/threads/{id}`；`GET /api/v1/threads/{id}/export`（Markdown / JSON，含 `kind`、`output_unavailable`）。
- 前端：`useComposer.ts`、`useThreadFind.ts`、开放 `PreviewRegistry`、检查器与命令注册表、`Settings → Skills & MCP` 的环境/项目作用域与 Skill 批准入口。

**尚未完成**

- 增量刷新与 SSE 补读：前端收到 `change` 仍重读完整快照；SSE 无 `Last-Event-ID` / `since` 回放与 `{kind:"reset"}` 溢出信号；`getThread` 尚未被 UI 消费。
- `app.Service` 协作者收敛：运行生命周期、会话准备与队列派发仍在同一结构中，`runDirector` / `threadWriter` / `approvalGate` 未抽出。
- 引擎侧原子队列派发：立即发送先启动再删除队列项，以及自动派发先出队再启动失败的竞态仍待在引擎侧原子化。
- 结构化输出字节上限：256 KiB 目前仅约束纯文本尾窗，结构化 `message`/`reasoning` 项的单项与总字节预算仍待收敛。
- 原生 Skill 禁用语义：声明 `native_skills` 时发送前不剥离已禁用或未批准 token；`session/fork` 注入路径未接入。
- 实机验证：内置 ACP 运行器对 `mcpCapabilities.http` 的实际支持分布，以及导出与脱敏在真实长会话上的行为，尚未形成可复现记录。

**Phase A 验收标准**

- 带 `MCPServers{stdio:true, http:false}` 的桩驱动收到 `session/new|load|resume` 的 `mcpServers` 且 HTTP server 被过滤；未声明能力的运行器不收到注入，正负例均测。
- 含 `${ENV}` 的配置物化成功并把值从输出流、结构化运行项、持久化记录与导出中遮盖；缺失变量时整台 server 被跳过并产生 `notice`；含明文密钥的配置返回 `mcp_config_secret_literal`。
- `SKILL.md` 发现覆盖 `data > user > project` 优先级；越界符号链接与坏 frontmatter 被跳过；仓库 Skill 未获批准时不出现在有效集合，内容变化后批准失效；`$5` / `$10k` 不被解析为技能；禁用列表严格只减。
- 只提交单个字段的 `PATCH` 保留其余已有设置；`GET /api/v1/threads/{id}` 不回传全量快照。
- 导出文件不含测试注入的密钥片段；前端边界测试与 `make ui-check` 通过。
- 剩余项完成后补充：断线重连按 `since` 补读事件、缓冲溢出发出 `{kind:"reset"}` 并触发快照重建、单线程变化不触发所有项目探测。

### Phase B · `v0004` 与协作闭环

范围：`v0004` 迁移；`run_items` 写入与回退读取；真 Fork 与预算化 Handoff；协作 MCP 四工具（`delegate_task` / `task_status` / `task_cancel` / `thread_read`）；`delegations` 异步唤醒与级联取消；`GET /api/v1/search`；上下文用量检查器；同步更新架构、安全、参考文档与升级说明。

验收标准：

- 以真实 v3 夹具库升级：全部 13 张既有表的每一行与原始列值逐项不变（既有列不被重写），`user_version=4`；重复运行迁移为空操作；版本号高于 4 的库被 `SCHEMA_UNSUPPORTED` 拒绝；事务中途失败回滚后可重跑。
- Fork 拒绝在途边界；分叉后新线程的 `active_session_ref` 为空且不携带队列、待决交互或交付；`run_items` 前缀逐条一致。
- Handoff 摘要不超预算且包含可回读引用；切换 Harness 后旧会话引用仅存在于历史 Run。
- 协作 MCP：令牌与其它 Run / 引擎 Bearer 交叉使用全部 401；子会话传更高 `runtime_mode` 返回 `runtime_mode_escalation_denied`；超过深度与 8 个活跃子任务被拒；`CancelRun(parent)` 级联取消所有后代并等进程静默后释放写锁；子终态恰好入队一条父唤醒且重启后不重复；没有阻塞等待工具。
- 工具清单负例断言：任何 MCP 或子会话清单不出现审批、交付、命令批准或设置写入工具。
- `GET /api/v1/search` 在有无 FTS5 两种构建下返回稳定排序和脱敏片段；归档线程默认不出现在结果。

### Phase C · 多 Bot 身份与阶段 5 就绪

范围：多 Bot 身份展示与按 Bot 的凭据 / 能力隔离；`#thread` 跨会话引用与输入框引用卡片；Prompt 模板与本地暂存；评估 RFC-005 阶段 5 远程委派所需的来源围栏字段，必要时追加新的 schema 迁移。

验收标准：

- 多 Bot 并行会话中每个子线程的 Harness / 模型 / 创建者徽标正确；禁用项与能力位只按各自 Profile 生效，无跨 Bot 凭据泄漏。
- `#thread` 前缀解析在同项目歧义时要求完整 ID，跨项目不自动解析；引用记录新增 `thread` 类型并有边界测试。
- 外部来源请求低于 `full_access` 时无法修改项目设置或触发仓库 setup 脚本；对应的来源字段与校验以届时迁移和测试为准。

## 8. 备选方案与取舍

| 议题 | 备选方案 | 取舍与结论 |
|---|---|---|
| 上下文真源 | 依赖运行器原生会话历史 + `resume` | 换运行器即失忆，无法搜索与分叉；采**引擎自持 `run_items`**，运行器引用降为可替换的 Session Ref |
| 历史存储形态 | 只存原始流式文本，派生结构按需解析 | Fork / Handoff / 用量 / 导出需反复解析且易漂移；采**结构化 `run_items` + `run_outputs` 尾窗缓存**，缓存与真源职责分离 |
| 刷新模型 | 维持全量快照轮询 / 粗粒度 `change` | 多会话下重拉成本放大；采**按线程详情 + SSE `since` / `reset`**，保留快照作为权威重建路径 |
| Skill 来源 | 自建数据库或远程技能市场 | 锁定生态且引入供应链风险；采**开放 `SKILL.md` 文件标准 + 来源分层授权**，代价是仓库来源需按内容哈希批准 |
| Skill 下发 | 一律提示注入 / 一律透传 | 一律注入消耗 token 且覆盖运行器原生流程，一律透传在弱运行器上失效；采**按 `native_skills` 能力位分流**，注入有界且可见 |
| MCP 密钥存储 | 落库加密或依赖系统密钥链 | 加密密钥仍在本机且扩大落盘面；采 **`${ENV}` 引用 + 启动时物化 + 输出脱敏**，代价是用户需在宿主环境准备变量，缺失时跳过并提示 |
| 协作 MCP 端点 | 共享端点 + 按 Run 作用域令牌 | 共享端点需要维护多 Run 令牌路由、吊销与旧连接隔离；采**每 Run 独立回环端口与随 Run 生灭的短生命周期令牌**，代价是每次 Run 多一个短暂监听端口 |
| 委派等待 | 提供阻塞 `task_wait` 工具 | 父持物理目录写锁等待子会死锁；采**异步唤醒队列**，父结束 Turn 让出写锁，由唤醒项续跑 |
| 搜索加速 | 强依赖 FTS5 扩展 | 部分 SQLite 构建无 FTS5 会阻断启动；采**可选 FTS5 + 有界扫描回退**，代价是大库扫描较慢 |
| 迁移方式 | 继续手写补列 / 重建整套表 | 补列不可审计且已出现完整性漂移，重建表违背数据保留；采**增量 `v0004` + 事务迁移器**，不做降级写回 |

**落地前待实证**：各内置 ACP 运行器对 `session/fork` 与 `mcpCapabilities.http` 的真实支持分布（决定过滤矩阵的默认值）；协作 MCP 在 Streamable HTTP 下的长连接行为；`run_outputs` 与 `run_items` 双写期间尾窗一致性边界；超长连续回答与长时间工具调用的有界输出表现。以上在对应阶段以实机测试回填，未实证前不写成已支持。
