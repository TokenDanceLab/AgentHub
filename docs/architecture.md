# AgentHub 运行架构

> 何时读：了解当前代码的 `Environment → Project → Thread → Turn` 领域模型、模块分层、一次任务的执行流与编译期依赖边界时读；安全边界见[安全模型](architecture/security.md)，术语见[核心术语表](concepts/glossary.md)。

每个 Engine 管理一个数据目录。桌面端和浏览器共用同一套本机 API 访问项目、对话和运行记录。一个 Engine 对应一个 `Environment`，管理任意已授权目录构成的 `Project`、持久 `Thread`、追问队列 `thread_queue` 与受监督的执行记录 `Run`。前端 `ui/` 由两个宿主共用：浏览器宿主通过回环 HTTP/SSE 和同源 Cookie 访问，桌面宿主 `shell/` 在进程内嵌 `engine/embedded`。`environment_id`、`epoch` 与单调递增的 `events.seq` 为后续跨设备同步保留边界（见 [RFC-005](rfcs/005-remote-access-and-evolution.md)）。

## 系统分层

```text
Clients
  ui/ Workbench (React 19 + TS; features/ + runtime/)
    ├─ Browser host     same-origin Cookie + CSRF over loopback HTTP/SSE
    └─ MyGo desktop      shell/ trusted-origin IPC + embedded engine
                                      │
                                      │  HTTP + SSE (/api/v1/*)  ·  loopback + Host/Origin/CSRF/HMAC boundary
                                      ▼
engine/embedded (composition root; assembles app on demand)
  server/      routes, pairing & auth, SSE, static UI embedding
  mcp/         scoped CLI MCP (stage/check/read) tools
  app/         use-case orchestration (protocol- and adapter-agnostic)
               threads · projects · runs/queue · review/checks/delivery · worktree_setup
  skills/      read-only SKILL.md discovery, $skill mention parsing, bounded prompt prefix
  mcpconfig/   outbound MCP validation, merge and ${ENV} materialization
  domain/      pure-stdlib entities, states, port interfaces, error codes
  ── injected adapters & infrastructure ──
  store/       SQLite WAL, STRICT tables, runs_writer_lock, reconcile
  workspace/   file index, PreviewRegistry, isolated attachments
  harness/     profiles, ProviderAdapter, T0/T1/T2 classifier, interaction broker
               ├─ harness/acp (ACP driver + SDK)   └─ harness/cli (JSON/text driver)
  proc/        process-tree supervision, SanitizeEnv, OutputFilter
  adapter/git  dynamic VCS probe, worktree, live diff, AHG1/AHT1, delivery
```

`engine/embedded` 是唯一的组合根。启动时它加载内置与自定义运行器配置、锁定数据目录、恢复已授权项目与自定义工作树目录，完成启动对账后才开放回环服务。`agenthub serve` 与桌面宿主各自创建实例；同一数据目录同时只能有一个实例持有锁。

TokenDance 三层栈的边界：L0 `TokenDance Agent SDK`（`agent-sdk-go`）→ L1 `TokenDance Code`（`tokendance-code`，CLI/ACP）→ L2 AgentHub（中立多 Agent 工作台）；AgentHub 只通过标准进程隔离 ACP 缝隙（`tokendance acp`）接入 `TokenDance Code`，与内部 Go 包零耦合。

## 一次任务的执行流

1. **打开工作区。** 已授权目录（桌面端经系统目录选择器授权，浏览器端经 `--allow` 授权）可注册为 `Project`：普通文件夹、单个 Git 仓库、多仓父目录或受管 Scratch 临时区。文件树搜索与预览对所有目录可用；Git 能力由适配器按目录状态动态探测。
2. **发送任务。** 在 Project 下新建 Thread 或选中已有 Thread，选择 Harness、`Local | Worktree` 与 `RuntimeMode` 后发送指令。指令落库为 Thread 的首个 Turn（`Run`）；运行期间追加的指令进入持久化队列 `thread_queue`。
3. **执行与权限。** 引擎为 Run 启动受进程树监督的运行器子进程，只传入净化后的环境变量；会话续接绑定在 Thread 与运行器的会话引用上。每轮启动前，`app` 从环境与项目设置物化只存在于内存的 `SessionSpec`（出向 MCP、`$skill` 上下文与模式上限），密钥值不落库并加入该 Run 的输出脱敏词表。运行器权限请求按 T0 / T1 / T2 分级，由 `RuntimeMode` 决定放行或交由用户确认；同一物理目录同时至多有一个未静默的写 Run。
4. **查看产物与差异。** 运行输出以流式 `delta` 与尾窗快照呈现。右侧检查器可浏览任意目录文件并预览 Markdown、代码、PDF、Office、CSV/TSV、图片与沙箱化 HTML；Git 线程额外提供实时工作区 Diff 与按需触发的 `agenthub.json` 检查。
5. **检查与交付。** 检查绑定 `AHG1` 内容指纹；接受、拒绝与交付由用户发起，`branch` 与 `local_apply` 绑定目标指纹与幂等键，结果未确认时以只读探测核验回执。
6. **重启恢复。** 引擎重启后先拒绝待决交互、将未结束的 Run 标为中断并等待进程树静默，再接受新的写入与交付。恢复过程不会自动续跑任务或重放写命令。

## 模块归属

| 行为 | 实现入口 | 文档 |
|---|---|---|
| 实体、状态、SQLite 持久化、队列、物理目录写锁与启动恢复 | [domain](../engine/internal/domain)、[store](../engine/internal/store)、[reconcile](../engine/internal/reconcile)、[eventbus](../engine/internal/eventbus) | [本地数据与崩溃恢复](architecture/storage.md) |
| 文件索引、可扩展 `PreviewRegistry`、隔离附件、Git 探测 / Worktree / Diff / 交付 | [workspace](../engine/internal/workspace)、[app](../engine/internal/app)、[adapter/git](../engine/internal/adapter/git) | [工作区、文件预览与 Git 交付](architecture/delivery.md) |
| 运行器配置、`ProviderAdapter` 模型发现、进程树监督、权限分类与会话续接 | [harness](../engine/internal/harness)、[proc](../engine/internal/proc) | [Harness Profile 与 ACP 接入](reference/harnesses.md) |
| `SKILL.md` 发现与批准、`$skill` 触发与有界注入、出向 MCP 配置校验/合并/物化与传输过滤 | [skills](../engine/internal/skills)、[mcpconfig](../engine/internal/mcpconfig)、[session.go](../engine/internal/app/session.go) | [Skills、MCP 与会话记录](user/skills-and-mcp.md)、[Harness Profile 与 ACP 接入](reference/harnesses.md) |
| 配对、回环鉴权、CSRF、REST 端点、SSE 流与 MCP 工具 | [server](../engine/internal/server)、[mcp](../engine/internal/mcp)、[protocol.ts](../ui/src/types/protocol.ts) | [本机 HTTP 与 SSE API](reference/local-api.md) |
| 客户端运行时、连接监督、桌面宿主 IPC、状态层与 UI 门禁 | [ui/src/runtime](../ui/src/runtime)、[host.ts](../ui/src/lib/host.ts)、[ui/src/state](../ui/src/state)、[shell/host.go](../shell/host.go) | [浏览器与桌面宿主](architecture/desktop.md) |
| 信任边界、权限分级、审批与交付、密钥隔离、路径防护 | [server/auth.go](../engine/internal/server/auth.go)、[classify.go](../engine/internal/harness/classify.go)、[env.go](../engine/internal/proc/env.go)、[pathguard](../pkg/pathguard)、[escape.go](../shell/escape.go) | [安全模型与信任边界](architecture/security.md) |
| 必需检查、版本号、制品与发布 | [.github/workflows](../.github/workflows) | [CI 与发布](architecture/deployment-and-ci.md) |

## 编译期依赖约束

[依赖检查](../engine/internal/architecture/architecture_test.go)在编译测试层守住以下边界：

- `engine/internal/domain` 只依赖 Go 标准库。
- `engine/internal/app` 不导入 `store`、`harness/acp`、`harness/cli` 或 `adapter/git`；适配器由 [engine/embedded](../engine/embedded/embedded.go) 装配注入，`app` 只通过端口接口访问存储。
- `engine/internal/skills` 只依赖 `domain` 与 `pkg/pathguard`；`engine/internal/mcpconfig` 只允许依赖 `domain`（以及将来可用的 `proc`）。两者不导入 `store` 或 SQLite，由 `app` 消费并装配进 `SessionSpec`。
- `engine/internal/workspace` 与 `engine/internal/adapter/git` 互不导入，由 `app` 组合。
- SQLite 驱动只出现在 `engine/internal/store`；`acp-go-sdk` 只出现在 `engine/internal/harness/acp`。
- HTTP 路由与 [MCP 工具](../engine/internal/mcp/tools.go)只经领域服务接口编排业务，不直接访问存储或 Git。`agenthub mcp --thread <thread_id>` 绑定单个 Thread，只提供 `get_thread_status`、`get_revision_diff`、`stage_revision`、`run_check`，不包含审批或交付工具。
- 新增引擎包必须登记到同一边表，否则检查失败。

各项检查的执行位置见[验证映射](governance/verifier-map.md)，关键取舍见[决策记录](decisions.md)。
