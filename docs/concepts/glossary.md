# 核心术语表

> 何时读：撰写代码、接口、界面文案或 RFC 时确认 `Thread`、`Turn`、`Run`、`Session` 等术语的精确含义与边界，或排查对话中的指代歧义时读；本表是 AgentHub 术语的唯一权威入口，安全边界见[安全模型](../architecture/security.md)，总体结构见[运行架构](../architecture.md)。

本表统一界面、API、事件载荷、RFC 与测试中的用词。标有 **RFC-008** 的条目是已认可的方向契约，落地前不代表现有字段已存在；其余条目以当前主干代码为准。

| 术语 | 定义 | 边界与不变量 |
|---|---|---|
| **Environment** | 一台运行 AgentHub Engine 的主机实例，持有持久 `environment_id`、数据目录 `epoch` 与单调 `events.seq`；Stage 1 即本机唯一实例。 | 执行与状态的唯一真源；不同环境不共享数据库、线程、审批或设置。 |
| **Project** | 锚定在一个已授权本地目录（`workspace_root`）的工作空间记录，不要求是 Git 仓库；Git 能力由引擎按目录状态动态探测。 | 归档或删除只改记录状态，绝不删除磁盘原目录。 |
| **Workspace** | 实际承载文件与进程写入的物理目录：`local` 线程指项目 `workspace_root`，`worktree` 线程指独立 Git checkout，Scratch 线程指 `<data_dir>/scratch/<thread_id>`。 | 写串行、路径校验与交付都以物理路径为粒度。 |
| **Thread** | 隶属于 Project（或受管 Scratch）的持久对话与任务载体，是引擎的主身份。生命周期为 `active → settled → archived`。 | 历史、队列、审批与交付都归属 Thread；不随运行器退出或引擎重启消失。 |
| **Turn（Run）** | Thread 内的一次执行记录（`runs` 表一行），区分 `agent` 与 `check`，由用户消息、排队项或系统唤醒触发。 | **Turn 与 Run 同义**：界面与叙述用 Turn，API、数据库与事件载荷用 `Run` / `run_id`；不要用它指代 Thread 或会话绑定。 |
| **Attempt** | 同一 Thread 内 Turn 的顺序编号，`(thread_id, attempt)` 唯一，表示线程内的第几轮。 | 是轮次序号，不是失败重试计数。 |
| **Session Ref** | 运行器原生的会话引用（现行 `harness_session_ref`，RFC-008 起由 `active_session_ref` 显式承载），由 `{harness_id, session_id, fingerprint}` 描述。 | 属于外部运行器，可替换、可失效；换 Harness 不影响 Thread 与历史；永不包含密钥值，陈旧判定只用非密指纹。 |
| **Fork**（RFC-008） | 从源 Thread 的非在途前缀创建新 Thread，复制到指定 Run 边界为止的 `run_items`，记录 `parent_thread_id` 与 `fork_after_run_id`。 | 不继承在途 Run、待决交互、队列、审批或运行器会话绑定；委派深度归零，不继承委托权限。 |
| **Handoff**（RFC-008） | 在预算（默认 16k token）内把上下文摘要迁移到另一 Harness / 模型续接的动作，保留 `run_item` 与文件引用供按需回读。 | 预算化摘要不静默覆盖原始历史；源 Thread 的 `run_items` 保持完整。 |
| **Delegation**（RFC-008） | 父 Thread / 父 Run 经协作 MCP 创建子 Thread 的异步委托，落为 `delegations` 一行，记录父子 ID、状态与 `result_summary`。 | 只沿 `parent_thread_id` 向下创建；异步唤醒不阻塞父 Turn；权限只缩不扩；深度上限 2、单父活跃子任务 ≤ 8、父取消级联取消。 |
| **Run Item** | Run 内的结构化工作流项：`reasoning`、`tool`、`message`、`plan`、`usage`、`notice`；现行存于 `run_outputs.items_json` 尾窗，RFC-008 起全量落 `run_items`。 | 全部经脱敏，带稳定 `item_id` 与 `seq`；`plan` / `usage` 同类覆盖，`notice` 由引擎生成。 |
| **Interaction** | 运行器向人类发起的待决请求（权限确认、澄清提问、计划确认等），`(run_id, request_id)` 唯一。 | 只有人类可决定；仅带范围的 T1 请求可本轮放权；重启后统一 `rejected_on_recovery`。 |
| **Revision** | Thread 内的不可变内容快照，按 `seq` 串成修订链，以 `AHG1` 内容指纹标识。 | 身份、来源、父修订、基线与指纹不可改、不可删；`stale` 或 `delivered` 后不再是候选。 |
| **Delivery** | 把修订确定性写入 Git 的受控动作（`branch` 或 `local_apply`），绑定幂等键、`AHG1` 与 `AHT1`。 | 人类独占；状态 `planned → committing → committed / failed / uncertain`；结果未确认先只读 `probe`，禁止重复交付。 |
| **Harness** | 由 `HarnessProfile` 声明如何启动的本机 Agent 运行器（ACP 或 CLI 驱动），由引擎以子进程与进程树监督执行。 | 引擎不硬编码具体 Agent；运行器只诚实声明原生能力，编排层按能力位而非名称分支。 |
| **ProviderAdapter** | `engine/internal/harness` 内负责发现运行器模型、思考强度、版本与本地配置并归一化的适配器接口。 | 探测必须被动无副作用；同驱动多实例各自隔离状态与凭据。 |
| **Skill**（RFC-008） | 按开放 `SKILL.md` 标准组织的指令与资源包（frontmatter 至少含 `name` 与 `description`），向模型提供上下文与流程。 | 仓库内 Skill 是不可信输入，需人类启用；开关只减不加；永不执行代码、永不新增工具或提升权限。 |
| **MCP Server** | 两类正交角色：**出向 MCP** 是 AgentHub 注入运行器会话的外部 MCP 服务（stdio / HTTP）；**内向协作 MCP**（RFC-008）是引擎为单个 Run 自托管的回环端点。 | 出向配置只许 `${ENV}` 变量引用并按 `mcpCapabilities` 过滤；内向端点持每 Run 256-bit 令牌并按深度、来源、权限裁剪工具；两者均不提供审批、交付或设置写入。 |

## 用词规则

- **Turn 与 Run 同义、分工固定**：界面和说明文字写 Turn；代码、协议、SQL 与事件载荷写 `run` 或 `run_id`。
- **Session 不是 Thread 的同义词**：Session 只指运行器原生会话绑定（Session Ref）或浏览器会话 Cookie（`ah_session`）；持久对话一律称 Thread。
- **Agent / Bot 是运行器身份的用户侧称呼**：驱动契约叫 Harness，发现适配器叫 ProviderAdapter；多 Bot 身份（RFC-008）由 Thread 上的 `harness_id`、`model` 与 `created_by` 表达，不另立实体。
