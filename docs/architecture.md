# AgentHub 架构

> 主入口。规则见 [../AGENTS.md](../AGENTS.md)；长期路线图见 [../ROADMAP.md](../ROADMAP.md)；身份与安全见 [architecture/auth-identity.md](architecture/auth-identity.md)；部署与 CI 见 [architecture/deployment-and-ci.md](architecture/deployment-and-ci.md)。

## 产品定位

AgentHub 是 **IM 优先的多 Agent 协作工作台 + ADE（Agent Development Environment）数据面**：上层让真人与 AI Agent 在共享会话/群聊中围绕 Diff、Preview、Approval、Artifact 协作（消息即任务流，聊天即工作台）；底层数据面（`daemon/`）负责本地运行环境、并发 Git Worktree 隔离、多 Runtime 适配与持久化事件日志。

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
