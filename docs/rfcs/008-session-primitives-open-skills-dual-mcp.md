# RFC-008 · 会话原语、开放 Skills 与双向 MCP

> 何时读：设计或实现会话谱系与 Fork / Handoff、开放 `SKILL.md` 技能、出向与协作 MCP、多会话与多 Bot 协作，或评估 SQLite `v0004` 迁移时读；现行契约见[运行架构](../architecture.md)与[安全模型](../architecture/security.md)，长期演进边界见 [RFC-005](005-remote-access-and-evolution.md)。

- **状态**：Active Direction
- **关联文档**：[architecture.md](../architecture.md) · [security.md](../architecture/security.md) · [glossary.md](../concepts/glossary.md) · [decisions.md](../decisions.md) · [storage.md](../architecture/storage.md) · [harnesses.md](../reference/harnesses.md) · [local-api.md](../reference/local-api.md) · [ROADMAP.md](../../ROADMAP.md) · [RFC-005](005-remote-access-and-evolution.md) · [RFC-006](006-harness-ecosystem-and-builtin-agent.md) · [RFC-007](archive/007-project-thread-ade-model.md)

本提案定义 AgentHub 在单机 ADE 基座上长出「可长期承载多会话、多 Bot 协作」的四个正交原语，并把它们安放在同一套只缩不扩、人类独占审批的安全模型内。它是 RFC-007 落地后的下一段主干工程，也是 RFC-005 阶段 2–6 在单机引擎内必须先完成的前置抽象。

## 1. 背景与动机

RFC-007 把 AgentHub 从 Git 强绑定审稿机重塑为通用 `Environment → Project → Thread → Turn` 工作台，ADR-008 至 ADR-010 又补齐了多格式预览、开放前端注册表与连接运行时。今天单会话日常使用已经成立，但四类跨会话能力要么缺失、要么被临时结构卡住：

| 能力维度 | 现状与真实障碍 | 直接后果 |
|---|---|---|
| 会话身份与谱系 | 运行器会话引用只挂单次 Run（`runs.harness_session_ref`），续接靠 `(thread_id, harness_id)` 查最近一轮；没有 Thread 谱系、Fork 或 Handoff | 换运行器即丢上下文；无法从历史节点分叉探索；无法把长会话安全迁移到另一模型 |
| 历史持久化 | `run_outputs` 只保留每 Run 最后 256 KiB / 1,024 帧尾窗，结构化项存在 `items_json` | 全局搜索、真 Fork、预算化 Handoff、上下文用量检查与导出都没有可信数据源 |
| 开放 Skills | 只有运行器会话内存里的 ACP `available_commands`，没有文件标准发现、`$skill` 触发或开关 | 每个运行器各自维护私有技能形态，用户无法跨 Harness 复用工作流 |
| 双向 MCP | ACP 驱动的 `session/new|load|resume` 把 `McpServers` 硬编码为空，`Probe` 丢弃 `mcpCapabilities`；内置 MCP 只有手工 `agenthub mcp --thread` 的四个工具 | Agent 无法安全接入外部 MCP；会话之间无法通过受控总线异步协作 |
| 协作原语 | 没有 `parent_thread_id`、`delegations`、级联取消或跨会话引用 | 多 Bot 协作只能靠人复制粘贴，RFC-005 阶段 5–6 的 `@Agent` 无底座可接 |
| 结构债 | `app.Service` 承担 30+ 方法；前端靠全量快照与粗粒度 `change` 刷新；存储打开靠手写补列；`ExecutionPane` 860 行且 `PreviewRegistry` 为封闭联合 | 每加一个原语都在最拥挤的地方继续加分支，单会话竞态与回归风险随会话数放大 |

本提案同时受三条既有约束支配：RFC-005 的「Engine 是唯一真源、权限只缩不扩、跨环境来源围栏」；RFC-006 的「能力诚实声明、禁止按运行器名字分支、被动探针」；RFC-007 的「0.x 零垫片、复杂度留在适配器边界、面向阶段 2–6 零重写」。

## 2. 目标与非目标

**目标**

- **G1 会话原语归属引擎**：Thread 谱系、可移植 Fork、预算化 Handoff、全量 `run_items`、Transcript Export 与全局搜索都以引擎 SQLite 为真源，不依赖运行器私有历史。
- **G2 开放 Skills**：发现并解析标准 `SKILL.md`，通过 `$skill` 触发；运行器原生支持时透传，否则走有界提示注入；开关只减不加。
- **G3 双向 MCP**：出向 MCP 按 `mcpCapabilities` 过滤并注入 ACP 全部会话建立路径，配置只允许 `${ENV}` 引用；内向协作 MCP 为每个 Run 发独立最小作用域令牌。
- **G4 多会话与多 Bot 协作**：`parent_thread_id`、持久 `delegations`、异步唤醒、深度与并发上限、级联取消与 `#thread` 上下文引用成为引擎不变量。
- **G5 零破坏演进**：Phase A 零 schema 变更；Phase B 的 `v0004` 只做增量加列与加表，既有 v3 数据零丢失、迁移幂等、旧版本 fail-closed 拒绝。

**非目标（反膨胀护栏）**

- **不做多租户与云端服务**：不实现 Connect、Relay、IM Service 或远程鉴权，它们属于 RFC-005 阶段 4–6；本提案只产出它们需要消费的本地原语与字段。
- **不做技能市场或任意代码执行**：Skill 只提供模型可读的指令与资源，不新增执行入口、不自动运行脚本、不新增工具；远程注册中心不在范围内。
- **不做通用工作流引擎**：委派是「有界异步父子任务 + 摘要回传」，不提供 DAG 编排、定时调度、重试策略语言或阻塞式等待工具。
- **不做静默降级与伪装**：运行器未声明能力时显式降级并说明，绝不代答审批、绝不在不同运行器间伪造会话续接、绝不按运行器名字写特判。
- **不引入新存储引擎或硬依赖**：继续单文件 SQLite WAL；FTS5 仅作可选加速，缺失时降级扫描；前端零新增重量依赖。
- **不重做 RFC-007 已延后的能力**：PTY 终端、Forge PR 托管、每轮隐藏 Git ref 自动回滚仍不在范围内。

## 3. 架构前置重构（Top 5 深模块）

四条原语横跨执行、存储与 UI。先在既有边界内做五个深模块重构，遵循「小接口、大实现」，不拆碎包、不引入微框架，避免原语逻辑堆进已经过载的 `app.Service` 与 `ExecutionPane`。

| # | 重构 | 落点与深模块边界 | 为什么必须先做 |
|---|---|---|---|
| 1 | 收敛 `app.Service` 协作者 | 保持单包与编译守卫不变，在 `engine/internal/app` 内抽出 `runDirector`（运行态、取消、队列派发、子任务级联）、`threadWriter`（线程锁、谱系、Fork / Handoff）、`approvalGate`（权限与来源校验）；对协作 MCP 只暴露 5–6 个方法的窄接口 `CollabClient` | 委派、级联取消与只缩不扩都要在同一事务边界里改线程与运行态；对外包接口保持窄，`internal/mcp` 仍只依赖领域接口 |
| 2 | 增量线程刷新与 SSE 游标补读 | 新增 `GET /api/v1/threads/{id}` 复用现有线程详情读取；`GET /api/v1/events` 支持 `Last-Event-ID` / `?since=<seq>` 从既有 `events` 表补读；订阅缓冲溢出改发显式 `{kind:"reset"}`；前端状态改为 `{summaries, details}` | 多会话并发与子线程事件会让「全量快照 + 粗粒度 change」放大成 O(N²) 重拉；重置语义保证丢帧永不静默漂移 |
| 3 | 声明式能力位与 `SessionSpec` | `HarnessCapabilities` 扩充 `MCPServers{stdio,http}`、`NativeSkills`、`SessionFork`、`Steer`，由 `Probe` / `initialize` 填充；`app` 统一物化 `domain.SessionSpec`（MCP、Skills、模式上限、谱系、种子上下文）嵌入 `TurnRequest`；驱动只消费 spec 不碰存储；从 `acp/client.go` 抽出 `acp/approvalMapper.go` | 编排层判断必须只读能力位；否则 Skills 透传与 MCP 注入会立刻退化成按运行器名字分支 |
| 4 | 事务迁移器 `store/migrate.go` | 顺序编号迁移表，每个迁移在单个 `BEGIN IMMEDIATE` 事务内执行，配 `pragma_table_info` / `IF NOT EXISTS` 幂等守卫，并同步 `PRAGMA user_version`；以迁移取代手写补列，同时修正完整性检查与实际表集合的漂移 | `v0004` 要动既有 `threads` 表并新增两张表；没有可审计的迁移器就不能承诺零数据丢失升级 |
| 5 | 瘦身 `ExecutionPane` 与开放注册表 | 抽出 `useComposer.ts`（带类型 `contextRecords`：`file | response | skill | thread`）与 `useThreadFind.ts`；`PreviewRegistry` 从封闭联合升级为开放 `Map<string, PreviewRenderer>` + `registerPreviewRenderer(kind, renderer)` | `$skill`、`#thread` 与引用卡片都落在输入框；先收口状态与注册表，Phase B/C 只加数据源不改壳层 |

新增三个后端深模块包，并在 `engine/internal/architecture/architecture_test.go` 的边表中登记；未登记包一律编译测试失败：

```text
internal/skills    -> domain, pkg/pathguard
internal/mcpclient -> domain, proc                  (stdio 子进程监督与净化环境；HTTP 出站护栏)
internal/mcp       -> domain                        (协作 MCP 端点与令牌，只经窄接口调 app)
```

## 4. 核心设计：四个正交原语

四个原语互不依赖对方的内部表示：会话原语定义「持久历史与谱系」；Skills 定义「指令如何进入本轮上下文」；MCP 定义「能力如何出向注入与入向暴露」；协作定义「线程如何彼此触发」。它们共同汇入 `domain.SessionSpec`，由驱动按能力位执行。

### 4.1 原语一：会话原语（Session Primitives）

**身份分层。** Thread 是唯一持久主身份；`threads.active_session_ref` 是显式的可替换绑定，保存为 JSON 对象 `{harness_id, session_id, fingerprint, bound_at}`；单次 Run 的 `harness_session_ref` 仅作历史审计。`fingerprint` 是运行器 Profile 非密配置摘要（剔除 `auth_env_keys` 与一切密钥值）加环境标签，只用于判断引用是否陈旧，不参与认证。绑定在任何 `session/prompt` 之前持久化；指纹不匹配即视为无会话，需 `resume_session` 显式发起握手，绝不跨 Harness 猜测续接。

**谱系字段。** `threads` 以五个增量列表达来源：`parent_thread_id`、`origin_kind`（`root | fork | delegate | side_chat`）、`fork_after_run_id`、`delegation_depth`、`created_by`（`human | agent`），并以 `mode_ceiling` 收口权限上限、`tool_overrides_json` 承载线程级收窄项。血缘只用于溯源与权限计算，不赋予任何额外能力。

**可移植 Fork。** Fork 只允许从源 Thread 的**非在途终结 Run 边界**创建：省略 `fork_after_run_id` 时取最后一个终态 Run；源线程存在运行中 Run 且未指定更早边界时拒绝（`fork_boundary_in_flight`）。新 Thread 复制边界（含）之前的 `run_items` 作为种子历史，记录 `parent_thread_id` 与 `fork_after_run_id`，`origin_kind='fork'`、`created_by='human'`、`delegation_depth=0`。Fork 永不继承：在途 Run、待决交互、队列项、修订/检查/决定/交付、审批或源 `active_session_ref`；工作区策略沿用来源配置但 `worktree` 一律新建独立 checkout，`local` 共享目录仍由 `runs_writer_lock` 串行。新线程必须新建运行器会话；种子历史经预算化回放或 Handoff 进入首轮上下文。

**预算化 Handoff。** Handoff 在同一 Thread 内把后续 Turn 迁移到另一 Harness / 模型：引擎按固定预算（默认 16,000 token，可在环境设置收窄，不扩大）从 `run_items` 生成确定性摘要——目标与约束、关键决定、已改文件与当前 Diff 摘要、未完成事项、可回读引用（`run_item_id` 与文件路径）——绝不包含已脱敏剥离的密钥或未脱敏原始输出。新会话绑定成功后更新 `active_session_ref`，旧会话引用只留在历史 Run 行。摘要不超过预算时保留完整引用清单；超出时按优先级截断并在运行项 `notice` 中记录被省略区间。

**全量 `run_items`。** 每个结构化工作流项（`reasoning`、`tool`、`message`、`plan`、`usage`、`notice`）在产生时落 `run_items`，以 `(run_id, item_id)` 为主键、`seq` 为 Run 内顺序；`plan` 与 `usage` 同类原地覆盖并更新 `updated_at`。`run_outputs` 降级为流式与终态尾窗缓存（保留 256 KiB / 1,024 帧语义，用于 `GET /api/v1/runs/{id}/output` 与 SSE `delta`），不再是历史真源；终态读取、搜索、Fork、Handoff、上下文用量检查与导出统一读 `run_items`。

**Transcript Export。** `GET /api/v1/threads/{id}/export?format=markdown` 输出单线程 Markdown：头部元数据（Thread ID、标题、项目、时间范围、各 Run 的 Harness / 模型 / 自主度 / 状态），正文按 Turn 顺序展开结构化项，工具调用保留名称与摘要、省略大块原始输出。导出只含已脱敏落盘内容，不触达运行器私有历史。

**全局搜索。** `GET /api/v1/search?q=&project_id=&limit=` 在 `run_items` 上按 Thread 聚合检索（最小查询长度 2，结果含 `thread_id`、`run_id`、`item_id`、`kind` 与不超过 200 字符的命中片段）。SQLite 构建带 FTS5 时使用后端维护的 `run_items_fts` 虚拟表与触发器加速；缺失时对 `message` / `reasoning` / `notice` / `tool` 做有上限的扫描，结果按 `updated_at` 倒序稳定排序。归档线程默认排除；搜索永不返回未脱敏文本。

### 4.2 原语二：开放 Skills

**标准发现。** 一个 Skill 是含 `SKILL.md` 的目录，frontmatter（受限 YAML 子集：标量、短列表与折行，零新增外部依赖）必须含 `name`（小写 slug，与目录名一致）与 `description`（≤1,024 字符），可选 `license`、`compatibility`、`metadata`。发现根按优先级从高到低：

| 优先级 | 发现根 | 信任级别与默认状态 |
|---|---|---|
| 1 | `<data_dir>/skills/<slug>/SKILL.md` | 人类在环境级安装，默认启用 |
| 2 | `<workspace_root>/.agenthub/skills/<slug>/SKILL.md` | 人类为本项目声明，需人类显式启用 |
| 3 | `<workspace_root>/.agents/skills/` 与 `<workspace_root>/.claude/skills/` | 仓库内容，默认禁用；需人类按 `(project_id, slug, sha256(SKILL.md))` 启用，内容变更即失效 |

同名 slug 以高优先级覆盖低优先级并给出诊断。SKILL.md 上限 128 KiB，单根最多 200 个；经 `pkg/pathguard` 校验不得经符号链接或 `..` 逃出根目录；非法 frontmatter、超限或越界条目跳过并返回可读诊断，核心流程 fail-closed 不因单个坏 Skill 中断。

**Composer 触发。** 统一正则 `SKILL_MENTION_PATTERN`（`(?:^|\s)\$([a-z][a-z0-9-]{0,63})(?=\s|$|[,.;:!?])`）驱动输入框 chip 与派发解析，刻意不匹配 `$5`、`$10k`、`$HOME` 等数字或大写开头片段。只有在当前有效 Skill 集合内的 token 才解析为引用；未知 `$token` 保留为普通文本，不报错。

**透传与有界注入。** `app` 把解析后的选择写入 `SessionSpec.Skills`（名称、来源根、内容哈希与边界内正文）：

- 运行器声明 `HarnessCapabilities.NativeSkills` 时，驱动按协商机制透传选择并把用户原文中的 `$skill` token 原样交给运行器，由运行器原生发现与加载；被禁用技能在发送前剥离 token 并以 `notice` 说明。
- 未声明原生技能时走**有界提示注入**：引擎以固定分隔符把所选 `SKILL.md` 正文拼入本轮系统上下文，单技能 ≤4,000 token、整轮 ≤12,000 token，超出按标题边界截断并标注；注入块只进入本轮 `TurnRequest`，不重复写入 `events` 或 `run_outputs`，界面以 chip 与 `notice` 呈现实际注入清单。

**只减不加的开关。** 有效 Skill 集合按严格减法计算：`有效 = 基础可用 − 环境禁用 − 项目禁用 − 线程禁用 − 本次 Run 收窄`。环境级禁用不能被项目或线程重新启用；仓库来源 Skill 只有在项目设置中有人类按内容哈希记录的启用项才进入「基础可用」。`settings_json` 与 `tool_overrides_json` 只由鉴权后的页面 / API 写入，agent 与协作 MCP 无任何写入路径；Skill 永不新增工具、永不提升 `runtime_mode` 或 `mode_ceiling`，其正文中的任何命令仍按 T0/T1/T2 走原有审批。

### 4.3 原语三：双向 MCP

两个方向正交且共享安全底线：**不落明文密钥、不按运行器名分支、不提供审批与交付工具**。

**A. 出向 MCP（`internal/mcpclient`）：把外部能力注入运行器会话。**

- **配置分层**：`环境 settings_json → 项目 settings_json → 线程 tool_overrides_json` 按 server `name` 合并，高层整体替换低层定义或置 `enabled:false` 禁用；环境级 `mcp_servers`、项目级 `mcp_servers`、线程级 `tool_overrides_json.mcp_servers` 复用现有 JSON 列，不新建配置表。保留名 `agenthub_collab` 不可被用户配置占用。
- **`${ENV}` 引用边界**：`env`、`headers` 与 URL 中只允许 `${ENV_NAME}` 占位符与不构成凭据的字面片段；键名匹配 `Authorization`、`*_TOKEN`、`*_KEY`、`*_SECRET`、`*PASSWORD` 时不得含明文片段且必须至少引用一个环境变量，其余明文形态按校验失败拒绝并返回 `mcp_config_secret_literal`。物化只在会话启动瞬间发生；缺失变量的 server 整台跳过并记 `notice`（`mcp_server_skipped_missing_env`），不发送残缺配置，日志与提示只报变量名与 server 名。
- **注入点与能力过滤**：ACP 驱动在 `session/new`、`session/load`、`session/resume`、`session/fork` 四条路径都携带按本次 `SessionSpec` 物化的 `mcpServers`；按 `initialize` 协商结果填充 `HarnessCapabilities.MCPServers{stdio, http}` 并过滤——HTTP 传输只在声明支持时注入，未声明的传输直接剔除并记诊断。CLI 或未声明 MCP 能力的运行器不注入，也不以提示词伪装 MCP。物化后的值同步登记进该 Run 的 `proc.OutputFilter` 脱敏词表。
- **被动探测**：`Probe` 只记录非密能力位到 `harness-probe-cache.json`，绝不拉起 MCP 服务器或触发真实工具调用（延续 [RFC-006](006-harness-ecosystem-and-builtin-agent.md)）。

**B. 内向协作 MCP（`internal/mcp`）：让运行中的 Run 受控地读写协作状态。**

引擎为每个启用协作的 Run 启动一次性回环 HTTP 端点（随机端口、仅 `127.0.0.1`），以标准 MCP 传输注册进同一份 `mcpServers`，名固定为 `agenthub_collab`。每次 Run 用 CSPRNG 生成独立 256-bit 令牌，经 `Authorization: Bearer` 常量时间比对，令牌绑定 `run_id`、`thread_id` 与作用域，随 Run 终态销毁，绝不复用引擎 Bearer、`session.key` 或其它 Run 的令牌。

| 工具 | 可用条件 | 行为与约束 |
|---|---|---|
| `delegate_task` | `delegation_depth < MaxDelegationDepth`；调用 Run 为活跃 Run | 在当前项目下创建子 Thread（`origin_kind='delegate'`、`created_by='agent'`）与 `delegations` 行并立即返回 `delegation_id` / `child_thread_id`；不阻塞等待子任务 |
| `task_status` | 归属调用方谱系 | 只返回状态、结果摘要与错误码等有界元数据，不返回子会话完整转录；谱系外 ID 一律按不存在处理 |
| `task_cancel` | 归属调用方谱系 | 幂等取消子 Run 并级联其未终态后代；已终态返回当前状态 |
| `thread_read` | 调用方自身、祖先链与由本链派生的后代 | 分页读取有界片段（单响应 ≤16 KiB，按 `run_items.seq` 游标），已脱敏，不跨项目、不跨环境 |

工具集按深度、来源与 `mode_ceiling` 裁剪：达到 `MaxDelegationDepth` 的子会话清单中不再出现 `delegate_task`。任何清单永不含审批、交付、修订决定、项目命令批准或设置写入。所有调用经 `CollabClient` 窄接口进入 `app` 协作者，并在 `events` 留审计记录。

### 4.4 原语四：多会话与多 Bot 协作

**委派模型与上限。** 根 Thread `delegation_depth=0`，每层委派加一；运行时 `MaxDelegationDepth = 2`（schema 预留 `0..3`，放宽须新提案），单个父 Thread 同时处于 `queued` / `running` 的子委派上限 8。`delegate_task` 指定的子会话参数受严格约束：`runtime_mode` 缺省继承父 Run 当前模式，显式指定时有效值取 `min(父 runtime_mode, 父 mode_ceiling, requested)`，越权返回 `runtime_mode_escalation_denied`；`mode_ceiling` 由引擎写入且 agent 不可修改。子 Thread 继承父的项目、`target_branch`、可用 Skills 与 MCP 集合的交集（只减不加）；`worktree` 子线程获得独立 checkout，`local` 子线程共享物理目录并受 `runs_writer_lock` 串行。超过深度返回 `delegation_depth_exceeded`，超过活跃子任务数返回 `delegation_limit_exceeded`；子线程 ID 由引擎生成，天然无环，拒绝任何把既有祖先设为子线程的请求（`delegation_cycle_denied`）。

**异步唤醒邮箱。** 协作 MCP 刻意不提供阻塞等待工具。子 Run 进入终态时，引擎在**同一事务**内把 `delegations.state` 从 `queued` / `running` 迁移到 `completed` / `failed` / `cancelled` / `interrupted` 并写入 `result_summary`（子线程最后助手消息的脱敏摘要，≤4 KiB；失败时为错误码加脱敏错误摘要），同时向父 Thread 的 `thread_queue` 追加一条引擎生成的唤醒项（固定模板 + 摘要，幂等由状态迁移的条件更新保证恰好一次）。父 Thread 已 `archived` 时只记录状态不入队；父 Run 仍在运行时唤醒项按既有队列规则在其静默后派发，不打断当前 Turn。父会话若需要细节，可经 `thread_read` 按游标回读，不把子转录灌进父上下文。

**级联取消。** `CancelRun(parent)` 在同一事务里取消所有未终态后代委派的 Run，并沿用既有 `draining → quiescent` 进程树静默确认后才释放物理目录写锁；子失败不会自动令父失败，父通过 `task_status` 或唤醒摘要感知。重启对账对未终态委派沿用既有中断语义（`interrupted`），不自动重试、不自动续跑。

**`#thread` 上下文引用。** 输入框 `#<thread_id 前缀>` 经同项目内唯一前缀解析为带类型的 `contextRecords` 项（`thread`），以有界卡片展示标题、状态与最近若干条摘要，发送时物化为 `SessionSpec` 的只读引用；跨项目或存在歧义时要求完整 ID 或拒绝，不自动扩大到未授权目录。agent 侧对应能力只有 `thread_read`，受谱系作用域约束。

**多 Bot 身份与阶段 5 就绪。** Bot 身份由 Thread 的 `harness_id`、`model` 与 `created_by` 表达，不另立实体；凭据继续按 Profile 的 `auth_env_keys` 隔离。RFC-005 阶段 5 所需的 `parent_thread_id`、`created_by`、`mode_ceiling`、`linkOrigin` 与每 Run 作用域令牌在本提案中一次定形：未来远程委派只把外部来源写入 `linkOrigin` 并套用同一「只缩不扩」计算，无需再次改写 `threads` 或 `delegations`。

## 5. SQLite `v0004` 迁移设计

`v0004` 只做增量：给 `threads` 增加 8 列、新增 `run_items` 与 `delegations` 两张 STRICT 表，不删除、不改名、不重写任何既有列或表。`store/migrate.go` 用顺序编号迁移表执行：先 `PRAGMA user_version` 预检，低于 4 时在单个 `BEGIN IMMEDIATE` 事务内应用下述语句并写回 `PRAGMA user_version=4`；每条语句再以 `pragma_table_info` / `IF NOT EXISTS` 守卫，重复执行或中途失败回滚后重跑均为安全空操作。高于 4 的数据库由打开流程 fail-closed 拒绝（`SCHEMA_UNSUPPORTED`），不提供降级写回。

```sql
-- v0004: session lineage, tools narrowing, durable run items, async delegations
ALTER TABLE threads ADD COLUMN parent_thread_id TEXT REFERENCES threads(thread_id) ON DELETE SET NULL;
ALTER TABLE threads ADD COLUMN origin_kind TEXT NOT NULL DEFAULT 'root'
  CHECK (origin_kind IN ('root','fork','delegate','side_chat'));
ALTER TABLE threads ADD COLUMN fork_after_run_id TEXT;
ALTER TABLE threads ADD COLUMN delegation_depth INTEGER NOT NULL DEFAULT 0
  CHECK (delegation_depth BETWEEN 0 AND 3);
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

**零数据丢失与幂等。**

- 既有行自动获得列默认值：`origin_kind='root'`、`delegation_depth=0`、`created_by='human'`、`tool_overrides_json='{}'`；`parent_thread_id`、`fork_after_run_id`、`mode_ceiling`、`active_session_ref` 为 `NULL`（人类根线程无额外上限）。
- 既有 `run_outputs` 原样保留。打开 v4 库时对没有 `run_items` 的历史 Run 走回退读取 `run_outputs.items_json`；迁移期间不重写旧输出，首轮新 Run 起双写 `run_items` 与尾窗缓存。`run_outputs` 不再被删除，缓存与真源职责分离。
- 迁移前由用户侧备份 `engine.db`（随 Phase B 提供升级 runbook）；迁移在单事务内完成，崩溃回滚保持版本 3，重开重跑即可；迁移后校验 15 张业务表与列集合匹配，否则 `SCHEMA_UNSUPPORTED`。
- MCP 与 Skills 配置复用 `environment_meta.settings_json`、`projects.settings_json`、`threads.tool_overrides_json`，不新增配置表；FTS5 索引 `run_items_fts` 在启动时按 SQLite 能力探测 best-effort 创建，不属于 schema 版本契约。

## 6. 五条硬安全不变量

1. **只缩不扩**：子会话与委派的有效权限恒为 `child.runtime_mode = min(parent.runtime_mode, parent.mode_ceiling, requested)`，越权返回 `runtime_mode_escalation_denied`；Fork、技能开关、MCP 覆盖与跨来源请求同样只能收窄。agent 与协作 MCP 永远无法修改 `runtime_mode`、`mode_ceiling`、项目设置或技能启用项。
2. **人类独占审批与交付**：任何 MCP 工具清单与子会话清单永不含审批、交付、项目命令批准、修订决定或设置写入；子会话审批上浮到父会话徽标由人类决定；交付继续绑定精确内容与目标指纹，只接受本机鉴权入口发起。
3. **密钥零落盘**：出向 MCP 配置只允许 `${ENV}` 引用，校验器拒绝明文密钥；缺失变量整台跳过；物化值同步进入该 Run 的 `OutputFilter` 脱敏词表；判断会话陈旧只用非密指纹；密钥不进入 SQLite、快照、事件、运行项、探测缓存、导出文本或错误消息。
4. **每 Run 最小作用域令牌**：协作 MCP 使用随 Run 生灭的独立 256-bit 令牌，恒定时间校验并绑定 `run_id` / `thread_id` / 作用域；绝不复用引擎 Bearer 或 `session.key`；工具集按深度、来源与权限上限裁剪，回环端点随 Issue 终止关闭。
5. **深度、并发与无环约束**：`MaxDelegationDepth = 2`、单父活跃子任务 ≤ 8、委派图由引擎生成 ID 保证无环；`CancelRun(parent)` 级联取消未终态后代；子结果只以 ≤4 KiB 摘要回传父队列，不污染父上下文；不存在阻塞等待工具，避免父持写锁等待子导致死锁。

## 7. 三阶段交付计划与验收标准

每个阶段独立可交付、独立验收；每阶段同步更新受影响的架构 / 参考文档，并在 0.x 零垫片原则下删除被替代的旧路径。

### Phase A · 零 Schema 变更（会话与上下文底座）

范围：能力位与 `SessionSpec`（前置 3）、`app.Service` 协作者收敛（前置 1）、增量刷新与 SSE `since` / `reset`（前置 2）、`ExecutionPane` 拆分与开放 `PreviewRegistry`（前置 5）；出向 MCP 注入 `session/new|load|resume`（`session/fork` 随能力位开启）；开放 `SKILL.md` 发现、`$skill` 触发与有界注入 / 原生透传；Overview 展示并复制 Thread ID 与 Session ID；Markdown 导出。零 schema 变更，不写 `v0004`。

验收标准：

- 带 `MCPServers{stdio:true, http:false}` 的桩驱动收到 `session/new|load|resume` 的 `mcpServers` 且 HTTP server 被过滤；未声明能力的运行器不收到注入，正负例均测。
- 含 `${ENV}` 的配置物化成功并把值从输出流遮盖；缺失变量时整台 server 被跳过并产生 `notice`；含明文密钥的配置返回 `mcp_config_secret_literal`。
- `SKILL.md` 发现覆盖三个根与优先级；越界符号链接与坏 frontmatter 被跳过且有诊断；仓库 Skill 未启用时不出现在有效集合；`$5` / `$10k` 不被解析为技能；禁用列表严格只减。
- 断线重连带 `since` 补读事件；缓冲溢出发出 `{kind:"reset"}` 并触发快照重建；`GET /api/v1/threads/{id}` 不回传全量快照。
- 导出文件不含任何测试注入的密钥片段；前端边界测试与 `make ui-check` 通过。

### Phase B · `v0004` 与协作闭环

范围：事务迁移器与 `v0004`（前置 4）；`run_items` 写入与回退读取；真 Fork 与预算化 Handoff；协作 MCP 四工具（`delegate_task` / `task_status` / `task_cancel` / `thread_read`）；`delegations` 异步唤醒与级联取消；`GET /api/v1/search`；上下文用量检查器（读 `usage` 与 `run_items` 估算并给出压缩 / Handoff 建议）；随功能更新术语、安全、参考文档与升级 runbook。

验收标准：

- 以真实 v3 夹具库升级：全部 13 张既有表的每一行与原始列值逐项不变（既有列不被重写），`user_version=4`；重复运行迁移为空操作；篡改版本号高于 4 的库被 `SCHEMA_UNSUPPORTED` 拒绝；事务中途失败回滚后可重跑。
- Fork 拒绝在途边界；分叉后新线程的 `active_session_ref` 为空且不携带队列、待决交互或交付；`run_items` 前缀逐条一致。
- Handoff 摘要不超预算且包含可回读引用；切换 Harness 后旧会话引用仅存在于历史 Run。
- 协作 MCP：令牌与其它 Run / 引擎 Bearer 交叉使用全部 401；子会话试图传更高 `runtime_mode` 返回 `runtime_mode_escalation_denied`；超过深度与 8 个活跃子任务被拒；`CancelRun(parent)` 级联取消所有后代并等进程静默后释放写锁；子终态恰好入队一条父唤醒且重启后不重复；没有阻塞等待工具。
- 工具清单负例断言：任何 MCP / 子会话清单不出现审批、交付、命令批准或设置写入工具。
- `GET /api/v1/search` 在有无 FTS5 两种构建下返回稳定排序和脱敏片段；归档线程默认不出现在结果。

### Phase C · 多 Bot 身份与阶段 5 就绪

范围：多 Bot 身份展示与按 Bot 的凭据 / 能力隔离；`#thread` 跨会话引用与 Cite-in-composer；Prompt 模板与暂存（仅本地）；把 `created_by`、`parent_thread_id`、`mode_ceiling`、`linkOrigin` 映射到 RFC-005 阶段 5 的远程委派契约，补齐前向兼容测试。

验收标准：

- 多 Bot 并行会话中每个子线程的 Harness / 模型 / 创建者徽标正确；禁用项与能力位仅按各自 Profile 生效，无跨 Bot 凭据泄漏。
- `#thread` 前缀解析在同项目歧义时要求完整 ID，跨项目不自动解析；`contextRecords` 新增 `thread` 类型并有边界测试。
- 一个外部来源模拟请求携带 `linkOrigin` 且低于 `full_access` 时无法修改项目设置或触发仓库 setup 脚本，且无需迁移 `threads` / `delegations` 即可承载。

## 8. 备选方案与取舍

| 议题 | 备选方案 | 取舍与结论 |
|---|---|---|
| 上下文真源 | 依赖运行器原生会话历史 + `resume` | 换运行器即失忆、无法搜索与分叉；**引擎自持 `run_items`**，运行器引用降为可替换的 `Session Ref` |
| 历史存储形态 | 只存原始流式文本，派生结构按需解析 | Fork / Handoff / 用量 / 导出需反复解析且易漂移；采**结构化 `run_items` + `run_outputs` 尾窗缓存**，缓存与真源职责分离 |
| 刷新模型 | 维持全量快照轮询 / 粗粒度 `change` | 多会话下重拉放大；采**按线程详情 + SSE `since` / `reset`**，保留快照作为权威重建路径 |
| Skill 来源 | 自建数据库或远程技能市场 | 锁死生态且引入供应链；采**开放 `SKILL.md` 文件标准 + 只减开关**，代价是仓库来源需人类按内容哈希启用 |
| Skill 下发 | 一律提示注入 / 一律透传 | 一律注入浪费 token 且覆盖运行器原生流程，一律透传在弱运行器上失效；采**按 `NativeSkills` 能力位分流**，注入有界且可见 |
| MCP 密钥存储 | 落库加密或依赖系统密钥链 | 加密密钥仍在本机且扩大落盘面；采**`${ENV}` 引用 + 启动物化 + 输出脱敏**，代价是用户需在宿主环境准备变量，缺失时显式跳过 |
| 协作 MCP 令牌 | 复用引擎 Bearer 或长生命周期会话令牌 | 单点泄露放大到全引擎；采**每 Run 256-bit 一次性令牌 + 回环端点**，代价是每次 Run 多一个短暂监听端口与绑定开销 |
| 委派等待 | 提供阻塞 `task_wait` 工具 | 父持物理目录写锁等待子会死锁；采**异步唤醒队列**，父结束 Turn 让出写锁，由唤醒项续跑 |
| 搜索加速 | 强依赖 FTS5 扩展 | 部分 SQLite 构建无 FTS5 会阻断启动；采**可选 FTS5 + 有界扫描回退**，代价是大库扫描较慢，0.x 可接受 |
| 迁移方式 | 继续手写补列 / 重建整套表 | 补列不可审计且已出现完整性漂移，重建表违背零丢失；采**增量 `v0004` + 事务迁移器**，不做降级写回 |

**落地前待实证**：各内置 ACP 运行器对 `session/fork` 与 `mcpCapabilities.http` 的真实支持分布（决定 Phase A 过滤矩阵的默认值）；协作 MCP 在 Streamable HTTP 下的长连接行为；`run_outputs` 与 `run_items` 双写期间尾窗一致性边界。以上在对应阶段以实机测试回填，未实证前不写成已支持。
