# AgentHub 运行架构

> 何时读：了解当前主干已实现代码的 `Environment → Project → Thread → Turn` 域模型、通用核心与按需领域能力分层、模块所有权与编译级依赖边界时读；安全与信任边界见[安全模型](architecture/security.md)，术语口径见[核心术语表](concepts/glossary.md)。

一个 AgentHub Engine 对应带持久身份的 `Environment`，统一管理多种 Agent / Bot 运行器、通用 `Project` 目录、持久 `Thread` 对话、持久化追问队列与受监督执行记录。桌面窗口与浏览器共用同一份薄前端 `ui/`；单机工作台零云端依赖即可独立运行，并以 `environment_id`、`epoch` 与单调 `events.seq` 为后续跨设备、多环境与团队 `@Agent` IM 保留清晰边界（见 [RFC-005](rfcs/005-remote-access-and-evolution.md)）。

## 系统分层

```text
Clients
  ui/ Workbench (React 19 + TS; features/ + runtime/)
    ├─ Browser host     same-origin Cookie + CSRF over loopback HTTP/SSE
    └─ MyGo desktop      shell/ trusted-origin IPC + embedded engine
                                      │
                                      │  HTTP + SSE (/api/v1/*)  ·  loopback + Host/Origin/CSRF/HMAC boundary
                                      ▼
engine/embedded (sole composition root; assembles app on demand)
  server/      routes, pairing & auth, SSE, static UI embedding
  mcp/         scoped CLI MCP (stage/check/read) and run-scoped collaboration MCP
  app/         use-case orchestration (protocol- and adapter-agnostic)
               threads · projects · runs/queue · review/checks/delivery · worktree_setup
  skills/      read-only SKILL.md discovery, $skill mention parsing, bounded prompt prefix
  mcpclient/   secret-free outbound MCP validation, merge and ${ENV} materialization
  domain/      pure-stdlib entities, states, port interfaces, error codes
  ── injected adapters & infrastructure ──
  store/       SQLite WAL, STRICT tables, runs_writer_lock, reconcile
  workspace/   file index, PreviewRegistry, isolated attachments
  harness/     profiles, ProviderAdapter, T0/T1/T2 classifier, interaction broker
               ├─ harness/acp (ACP driver + SDK)   └─ harness/cli (JSON/text driver)
  proc/        process-tree supervision, SanitizeEnv, OutputFilter
  adapter/git  dynamic VCS probe, worktree, live diff, AHG1/AHT1, delivery
```

`engine/embedded` 负责组合各模块。启动时加载内置与自定义运行器配置、锁定数据目录、恢复已授权项目与自定义工作树目录，完成启动对账后才开放回环服务。命令行 `serve` 与桌面宿主各自创建实例，同一数据目录仅允许一个实例独占。

## 跟随一次任务

1. **打开任意工作区。** 任意已授权目录（桌面端经系统目录选择器授权，浏览器经 `--allow` 授权）均可注册为 `Project`：普通非 Git 文件夹、单 Git 仓库、多仓父目录或受管 Scratch 临时区。文件树搜索与多格式预览对所有目录默认可用，Git 能力由适配器按目录状态动态探测解锁。
2. **零弹窗发起任务。** 选中 Project 或新建 Thread，选择 Harness、`Local | Worktree` 与 `RuntimeMode` 后直接发送首句；指令落库为 Thread 的首个 Turn（`Run`），运行期间追加的指令进入持久化队列 `thread_queue`。
3. **受监督执行与权限闸门。** 引擎为 Run 启动受进程树监督的运行器子进程，仅传递净化后的环境；续接绑定在 Thread / 运行器会话引用上。每轮启动前 `app` 从环境与项目设置物化只存在于内存的 `SessionSpec`（出向 MCP 与 `$skill` 有界上下文，密钥值不落库并加入输出脱敏），驱动按能力位消费。运行器权限请求经分类器归入 T0 / T1 / T2 并交由 `RuntimeMode` 或人类确认；同一物理目录同时至多一个未静默写 Run。
4. **浏览产物与实时差异。** 运行输出以流式 `delta` 与尾窗快照呈现；右侧检查器浏览任意目录文件并预览 Markdown、代码、PDF、Office、CSV/TSV、图片与交互式 HTML 沙箱；Git 线程额外提供实时工作区 Diff 与按需触发的 `agenthub.json` 检查。
5. **人类审批与受控交付。** 检查绑定 `AHG1` 内容指纹；接受、拒绝与交付由人类发起，`branch` 与 `local_apply` 绑定目标指纹与幂等键，结果未确认时只读探测回执。
6. **重启对账。** 引擎崩溃或强杀后重启，先拒绝待决交互、将未终态 Run 标为中断并等待进程树静默，再允许新的写入与交付，绝不自动续跑或重放写命令。

## 模块所有权与现行契约

| 要修改的行为 | 实现入口 | 随实现更新的文档 |
|---|---|---|
| 实体、状态、SQLite 持久化、队列、物理目录写锁与启动恢复 | [domain](../engine/internal/domain)、[store](../engine/internal/store)、[reconcile](../engine/internal/reconcile)、[eventbus](../engine/internal/eventbus) | [本地数据与崩溃恢复](architecture/storage.md) |
| 通用文件索引、可扩展 `PreviewRegistry`、隔离附件库、Git 探测 / Worktree / Diff / 交付 | [workspace](../engine/internal/workspace)、[app](../engine/internal/app)、[adapter/git](../engine/internal/adapter/git) | [工作区、文件预览与 Git 交付](architecture/delivery.md) |
| 运行器配置、`ProviderAdapter` 模型发现、进程树监督、权限分类与会话续接 | [harness](../engine/internal/harness)、[proc](../engine/internal/proc) | [Harness Profile 与 ACP 接入](reference/harnesses.md) |
| 开放 `SKILL.md` 发现、`$skill` 触发与有界注入、出向 MCP 配置校验/合并/物化与传输过滤 | [skills](../engine/internal/skills)、[mcpclient](../engine/internal/mcpclient)、[session.go](../engine/internal/app/session.go) | [Skills、MCP 与会话记录](user/skills-and-mcp.md)、[Harness Profile 与 ACP 接入](reference/harnesses.md) |
| 配对、回环鉴权、CSRF、REST 端点、SSE 流与 MCP 工具 | [server](../engine/internal/server)、[mcp](../engine/internal/mcp)、[protocol.ts](../ui/src/types/protocol.ts) | [本机 HTTP 与 SSE API](reference/local-api.md) |
| 多环境客户端运行时、连接监督、桌面宿主 IPC、薄状态存储与 UI 门禁 | [ui/src/runtime](../ui/src/runtime)、[host.ts](../ui/src/lib/host.ts)、[ui/src/state](../ui/src/state)、[shell/host.go](../shell/host.go) | [浏览器与桌面宿主](architecture/desktop.md) |
| 信任边界、权限分级、人类独占审批、密钥隔离、路径与宿主越界防护、只缩不扩 | [server/auth.go](../engine/internal/server/auth.go)、[classify.go](../engine/internal/harness/classify.go)、[env.go](../engine/internal/proc/env.go)、[pathguard](../pkg/pathguard)、[escape.go](../shell/escape.go) | [安全模型与信任边界](architecture/security.md) |
| 跨模块术语与命名口径（`Thread`、`Turn（Run）`、`Session Ref`、`Fork`、`Delegation`、`Skill` 等） | 全部模块与文档共用 | [核心术语表](concepts/glossary.md) |
| 必需检查、版本号、制品与发布 | [.github/workflows](../.github/workflows) | [CI 与发布](architecture/deployment-and-ci.md) |

## 编译期依赖不变量

[依赖检查](../engine/internal/architecture/architecture_test.go)在编译测试层守住以下边界：

- `engine/internal/domain` 只依赖 Go 标准库，零外部依赖。
- `engine/internal/app` 协议与适配器无关，禁止直接导入 `store`、`harness/acp`、`harness/cli` 或 `adapter/git`；适配器统一由唯一组合根 [engine/embedded](../engine/embedded/embedded.go) 装配注入，`app` 只按端口调用存储。
- `engine/internal/skills` 只依赖 `domain` 与 `pkg/pathguard`，`engine/internal/mcpclient` 只允许依赖 `domain` 与 `proc`（当前仅导入 `domain`）；两者均禁止导入 `store` 或 SQLite，由 `app` 消费并装配进 `SessionSpec`。
- `engine/internal/workspace` 与 `engine/internal/adapter/git` 完全正交、互不依赖。
- SQLite 驱动只出现在 `engine/internal/store`；`acp-go-sdk` 只出现在 `engine/internal/harness/acp`。
- HTTP 路由与 [MCP 工具](../engine/internal/mcp/tools.go)只经领域服务接口编排业务，不直接操作存储或 Git；`agenthub mcp --thread <thread_id>` 绑定单个 Thread，仅提供 `get_thread_status`、`get_revision_diff`、`stage_revision`、`run_check`，授权与交付仍由人类控制。
- 新增引擎包必须登记到同一边表，否则检查失败。

[验证映射](governance/verifier-map.md)列出各项检查的执行位置；关键取舍记录在[决策记录](decisions.md)，跨设备与 `@Agent` IM 提案见 [RFC 索引](rfcs/README.md)。
