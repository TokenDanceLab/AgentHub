# AgentHub 架构

> 主入口。规则见 [../AGENTS.md](../AGENTS.md)；长期路线图见 [../ROADMAP.md](../ROADMAP.md)；身份与安全见 [architecture/auth-identity.md](architecture/auth-identity.md)；部署与 CI 见 [architecture/deployment-and-ci.md](architecture/deployment-and-ci.md)。

<a id="local-workbench"></a>
## 本地工作台

浏览器和 MyGo 桌面窗口共用 `ui/`。命令行和桌面宿主通过 `engine/embedded` 打开同一个本地引擎实现。一个 Work 代表一次任务，拥有独立的 Git 工作树。一次 Run 可以产生一个新的 Revision。用户审阅的是冻结的修订，操作前引擎再核对工作树内容。

| 模块 | 调用方可以依赖的行为 |
|---|---|
| `engine/internal/store` | `ReadSnapshot` 在同一个 SQLite 读事务中读取事件序号、仓库、任务列表、摘要和所选任务的证据。读取失败会返回错误。 |
| `engine/internal/domain` | `ReviewChecks` 只看同一修订和指纹的证据。至少一项有效检查通过，所有有效检查均通过，且每项中断检查都有同名有效通过记录，才满足检查条件。 |
| `engine/internal/app` | 同一 Work 的写运行登记、终态捕获和审阅命令串行准入。Agent 写入或进程树尚未静默时，捕获、同步、发起检查、批准和新交付返回 `409 WORK_BUSY`。同一修订的不同检查可以并行。检查未退出时阻止写入、捕获、同步、批准和交付。不同 Work 各自推进。内置 Go 检查使用工作树根目录的 `go.work`，缺少该文件时关闭工作区自动发现，避免读取上层项目的配置。 |
| `engine/internal/adapter/git` | 计算内容与目标指纹，计划和执行 Git 写入，并通过只读核验区分已生效、未生效和无法确认。 |

### 工作台界面

`ui/src/lib/host.ts` 负责 Web 和 MyGo 的启动差异。浏览器使用同源会话，桌面窗口通过受限 IPC 获得本地连接。引擎快照决定当前工作、可用操作和交付条件。切换工作后，前一项工作的异步结果不能替换当前界面。

`ui/src/components/ui/` 保存按主题调整的 shadcn/ui 源码，`ui/src/components/ai-elements/` 保存会话、消息和输入控件，来源与许可在各目录中。Agent 输出按不可信文本处理。Markdown 支持代码复制，禁止执行原始 HTML、加载外部图片或直接跳转链接。字体和样式随 Vite 产物打包。已知运行器按配置 ID 映射到本地打包的 [LobeHub Icons](https://github.com/lobehub/lobe-icons) SVG，许可随 `licenses.txt` 分发。自定义配置名不用于加载图片。升级 Radix Select 时需核对 `ui/src/components/ui/radix-select.patch`，检查菜单、焦点恢复和宿主的样式限制。

对话默认加载最近三轮，较早内容按需读取。收到有文件变化的修订后展开审阅。用户可收起当前修订的审阅栏，刷新同一修订时保留选择。窄屏在对话与审阅间切换。变更计数只用于展示，批准与交付始终使用完整修订身份。

Windows 桌面宿主在 WebView2 浏览器或渲染进程退出时，最多自动重载两次受信首页。视图重新获取引擎快照，按工作项核对宿主内存里的选择和草稿。只接受当前页面按序提交的临时副本。宿主最多保留 16 份草稿，每份正文最多 64 KiB，不写入磁盘。运行器选择和续接偏好按本次启动加载的运行器 ID 保存。未知或重复的偏好不会影响正文。恢复流程不重放请求，不保存授权决定。

### 执行器、会话与输出

ACP 运行器通过标准输入输出接入。工作台管理 Git 工作树、权限和进程树，运行器负责模型调用和会话。探测只执行 `initialize`，不传运行器的认证环境变量。只有配置允许 `capabilities.session_resume` 且对端声明对应能力时，探测才返回 `session_resume: true` 和 `session_resume_method`。

| 对端能力 | 续接方法 | 历史消息 |
|---|---|---|
| `sessionCapabilities.resume`，包括同时支持加载 | `resume` | 调用 `session/resume`，沿用工作台的历史 |
| 仅有 `loadSession` | `load` | 等待 `session/load` 返回，忽略回放的消息和工具事件 |
| 均无 | 无 | 只能新建会话 |

每轮按实际握手结果执行。续接只使用同一工作项和运行器最近一轮的已确认引用。引擎在创建续接运行时保留原引用，收到有效绑定响应后，在发送指令前保存可恢复的会话引用。绑定失败时不换方法、不新开会话、不发送指令。用户主动新开会话后，不再回退到更早的引用。

加载历史时收到的审批请求先回复拒绝，再进入新一轮。取消立即停止接收新的授权决定。运行器最多有 250 毫秒处理 `session/cancel` 并结束当前请求，随后仍由宿主确认进程树静默。宿主异常退出时，重启恢复会拒绝未决审批。再次续接只恢复会话上下文，不重发上一轮指令。

`GET /v2/runs/{id}/output` 读取最近 256 KiB 的有效 UTF-8 输出。每个 Run 单独编号，`next_cursor` 对应 SSE 增量的序号。客户端用 `?cursor=…` 补取后续内容。引擎保留最近 1,024 个增量的边界，边界已淘汰或已结束的运行需要回读时，`reset: true` 表示用返回值替换整个窗口。`truncated: true` 表示开头已被截去。

ACP 的无路径编辑请求仍需 T2 单次批准。若同一会话、同一工具调用先报告过差异，界面可展示经工作树边界校验的文件路径。后续差异替换旧路径，工具结束时清除。通知中的路径不扩大授权范围。CLI 的 `stream-json` 输出可能在进程正常退出时仍报告请求失败，工作台以最后一次助手终态为准。

引擎在推流和截取前遮盖传给进程的非系统环境变量值。运行结束时，输出、终态与新修订在同一事务写入本地 SQLite，正文不进入事件表或工作台快照。首次打开旧数据目录会将 schema 从 1 升至 2。旧版会话 ID 原样保留，但未确认加载能力，升级后首次运行会新建会话。旧记录或引擎意外中断可能没有保存输出，返回 `unavailable: true`，与正常空输出区分。不存在的 Run 返回 404。

没有文件变化的首轮运行不生成空修订。捕获失败时保存输出和 `REVISION_CAPTURE_FAILED`，修复后可手动捕获。再次确认相同指纹会保留原修订和历史记录。

如果终态写入在重试后仍然失败，引擎尝试单独记录 `RUN_OUTPUT_UNAVAILABLE`，跳过自动捕获。连失败记录也无法保存时，工作项保持锁定。恢复存储后，点击 **Stop run** 重试写入失败记录。进程树未确认退出时仍然禁止写入。

检查结果、对应运行的终态以及必要的新修订一起提交。保存失败时，工作台先尝试记录检查失败。存储持续不可写时，快照在该运行上返回 `CHECK_RESULT_UNAVAILABLE`。恢复存储后点击检查旁的 **Stop**，再重跑该检查。并行检查尚未结束时，检测到文件变化也不会提前切走当前修订。

### 恢复审阅与交付

`GET /v2/snapshot?work_id=…` 返回的 `selected.review` 对应最新修订。无修订时省略该字段。客户端以 `revision_id` 匹配当前选择，用 `checks_passed` 和 `rerun_checks` 展示检查结论和待重跑项。审批绑定交付模式、目标分支及基线，`approved_mode` 从已保存的目标指纹恢复。没有可验证的批准时，界面不得猜测模式。历史修订只读。

`allowed_actions` 供界面展示。引擎处理写请求时重新验证当前条件。批准和交付必须通过同一套检查，缺少有效通过记录时返回 `409 CHECKS_REQUIRED`。浏览器刷新、切换任务或引擎重启后，Local Apply 仍要求用户确认目标、基线提交和完整修订指纹。

交付进入 `committing` 后，客户端断开不应丢失已取得的 Git 结果。引擎在独立限时内写回结算，保留同一幂等键的回执。若结果仍为 `committing` 或 `uncertain`，调用 `POST /v2/deliveries`，提交 `{"op":"probe","delivery_id":"…"}` 只读核对 Git 并更新回执。核验不会重新执行交付。

下文说明已有的多人协作栈，其前端与执行路径独立于本地工作台。

## 3-Stack 结构

```text
┌─ Desktop（MyGo 纯 Go 宿主 + React 19 前端）─────────────────────────┐
│  app/desktop-ui renderer ──► typed Go↔TS IPC → desktop/（宿主能力）  │
│                          ──► loopback HTTP/WS → daemon/embedded     │
│                                              → Runtime → CLI/SDK    │
│                                  ↓ 出站 HTTPS（可选配对）            │
└──────────────────────────────────┼──────────────────────────────────┘
                                   ↓
┌─ Web（React 19，Server-only）────┼──────────────────────────────────┐
│  app/web → Server（server/，控制面）→ relay/设备路由 → Remote Daemon │
└──────────────────────────────────┼──────────────────────────────────┘
                                   ↓
┌─ AgentHub Server（Go 1.27+）────────────────────────────────────────┐
│  OIDC RP · Session · IM · AgentTeam · 路由 outbox                  │
│  · 审批 · 审计 · 设备管理（不执行模型 Turn）                          │
└─────────────────────────────────────────────────────────────────────┘
```

| 层 | 目录 | 职责 |
|---|---|---|
| Hub 控制面 | `server/` | OIDC 接入、Hub session、IM、路由 outbox、审批、审计、设备配对 |
| Edge 数据面 | `daemon/` | 本地项目、Thread、Run lifecycle、Runtime adapter、SQLite 事件存储、产物 |
| 共享 Go 包 | `pkg/` | errcode、jwtutil、reqlog、outboundmetrics、testkit 等；独立 module 经 `go.work` 联编 |
| 桌面宿主 | `desktop` | MyGo（版本见 `desktop/go.mod`），纯 Go `CGO_ENABLED=0`；原生 WebView + typed IPC，Edge 生命周期、OIDC loopback、OS keyring、allowlist 文件访问、托盘 |
| 前端共享层 | `app/shared/`, `app/workbench/` | 共享 UI/契约/Hub client SSOT；端级工作台壳；依赖方向 workbench → shared 单向 |
| 客户端 | `app/web/`, `app/desktop-ui/` | Hub-only 浏览器工作台；MyGo Desktop 前端 |
| 契约 | `api/` | OpenAPI、WS 事件、dispatch、conventions（SSOT） |

## 双平面模型

- **Hub 是控制面**：身份、会话、IM、多端同步、设备路由、审批、审计。**不执行模型 Turn**。
- **Edge 是数据面**：本地执行、adapter、workspace、事件和产物。本地执行不依赖 Hub。
- **本地执行线**：`Desktop Workbench → loopback HTTP/WS (daemon/embedded) + typed IPC (desktop host) → Runtime adapter → CLI/SDK`。
- **远程执行线**：`Web → Hub → relay/设备路由 → Edge → Runtime adapter`。Web 不直连 Local Edge。
- **确定性状态机**：路由、重试、审批、超时、dead-letter 不由 LLM 决定；LLM 只提供建议。
- **交付语义**：Hub→Edge dispatch 走 outbox（record / ack / retry / dead-letter），至少一次、幂等、可审计。
- **证据与执行同侧**：`runtimeEvidence` 与 `artifact` 由数据面产生，Server 负责校验与审计，UI 只读展示。

## MyGo Desktop Host 接缝

- `desktop/` 以纯 Go（`CGO_ENABLED=0`）提供原生桌面壳，并同进程内嵌 `daemon/embedded`，零外部 sidecar。
- renderer 不获得 raw process 权限；native 能力只在 typed Go↔TS IPC 接口后面。
- 宿主职责：内嵌 Daemon 生命周期、OIDC loopback callback（`127.0.0.1:53682`）、OS keyring 存储、allowlist 文件访问、托盘与窗口。
- 前端通过 `app/shared/src/platform/types.ts` 的 `AgentHubPlatform` 消费宿主能力；Web 仅暴露服务端协作能力集。

## 核心产品概念

| 概念 | 含义 |
|---|---|
| Conversation | 用户可见 IM 会话：私聊、群聊、项目会话 |
| Agent Runtime | 执行器 adapter（如 `claude-acp`、`codex-acp`、`opencode-acp`、`openai-sdk`），不是用户管理的 Agent |
| Agent Profile | 用户可管理的 Agent 实体，绑定 Runtime 与默认配置 |
| Agent Configuration | 单次 run 的模型、推理强度、权限模式、Skill、MCP 等 |
| Execution Target | 运行位置：`local_edge`、`remote_ssh`、`tailscale`、`cloud_edge`、`hub_relay` |
| Run Session | 一次执行的生命周期与事件序列（Edge lifecycle + EventStore） |
| Artifact | Agent 产物的索引、预览、应用与版本 |

## 前端分层

- `app/shared`：通用 UI（`src/ui`）、transcript/composer/inspector、platform contract、Hub client SSOT（`src/hub/hubClient.ts`）、认证状态机（`src/api/auth`）。
- `app/workbench`：端级工作台壳（rail、sidebar、inspector、routes）；只能 import shared。
- `app/web` 与 `app/desktop-ui`：只做平台适配、认证接线、查询缓存与壳层；禁止复制 shared UI 或分叉 Hub REST 实现。
- 桌面端原生宿主能力走 typed host port，本地执行数据面经内嵌 `daemon` 的本机 HTTP/WS；Web 只走 Hub。

## 协议边界

- 产品契约 SSOT 是 `api/openapi.yaml`、`api/events.md`、`api/dispatch.md`、`api/conventions.md`。
- 外部协议（MCP、A2A、AG-UI）只做 capability mapping，不替换自有 REST/WS。
- ACP / Agent SDK 是 Edge 与 coding agent runtime 的进程契约，仅在数据面使用。
- Edge 对 Hub 只发起出站 HTTPS；浏览器只连 Hub。

## Runtime adapter

- 完整适配边界、Worktree 隔离、Item 归一化与审批状态机见 [runtime-adapters.md](runtime-adapters.md)。
- Edge adapter registry 将各 Runtime 事件 normalize 为统一 `RunEvent` → EventStore → WebSocket → Transcript。
- ACP 家族（`claude-acp`、`codex-acp`、`opencode-acp`）共享 ACP 运行时；SDK adapter（`anthropic-sdk`、`openai-sdk`）走 HTTP；新增 runtime 只经 adapter 接口接入。
- 前端不感知 CLI 差异，只消费规范化后的 transcript blocks。

## 反目标（Anti-goals）

- 不让 LLM 充当控制面、路由或审批状态机。
- 不让 Web 直连本地 Daemon 或 raw runtime。
- 不把上游 OIDC token、Daemon API JWT 或设备凭据混作 Server 产品会话。
- 不引入多套并行内部控制面协议。
