# AgentHub 路线图（Roadmap）

> 架构现状见 [docs/architecture.md](docs/architecture.md)，稳定裁决见 [docs/decisions.md](docs/decisions.md)，开发上手见 [docs/developer-quickstart.md](docs/developer-quickstart.md)。本文件是 AgentHub 独立开源仓库的唯一长期路线图，社区上手与贡献不依赖任何私有运维仓库。

## 1. 产品定位与保留边界

- **独立品牌与形态**：AgentHub 保持独立产品定位——**IM 优先的多 Agent 协作工作台 + ADE（Agent Development Environment）数据面**：上层让真人与 AI 队友在共享会话/群聊中围绕 Diff、Preview、Approval 与 Artifact 协作，底层以 Orca / T3 Code 风格的 ADE 数据面承载环境隔离、并发 Git Worktree、多 Runtime 适配与持久化事件流。
- **完整协作与托管能力**：完整保留 `server`（控制面）、TokenDance Account 公开 OIDC 接入、多人 IM 协作、社区自托管能力与未来官方托管扩展面；不恢复已退役的生产服务或历史移动端/Rust 桌面栈。

## 2. 行业对标与工程原则（2026）

| 参考系 | 核心机制 | AgentHub 吸收与落地策略 |
|---|---|---|
| **OpenCode 2.0** | 轻量本地 Daemon（HTTP/OpenAPI + SSE）+ 无状态薄客户端；原生 `opencode acp` | Local-First 守护进程优先，Web 与 Desktop 走同一套客户端契约，消除双端胶水分叉 |
| **Codex App-Server / Desktop** | 双向 JSON-RPC 2.0；三层原语 **`Thread → Turn → Item`**；`turn/steer`、`turn/interrupt` 与 Server 主动发起的交互式 Approval；不用 MCP 做控制面 | 保留自有 REST/WS 控制面 SSOT；将碎片 `run.agent.*` 归一为 `Thread → Turn → Item` 流式模型与确定性 Approval 状态机 |
| **Claude Code（2026）** | Agent SDK + Desktop/Remote Channels + 原生 Git Worktree + 隔离上下文 Orchestrator-Worker | 强化 `daemon/internal/worktree` 一等公民会话隔离；子任务按隔离上下文与模型路由执行 |
| **T3 Code** | 严格分离环境拥有方 Server 与薄控制面 UI；Desktop 内嵌本地 server；Provider Adapter 封死多 Agent 差异 | MyGo `desktop` 同进程内嵌 `daemon/embedded`，消灭外部 sidecar；UI 层彻底与 CLI 差异解耦 |
| **Orca ADE / Conductor / Vibe Kanban / Cursor 2.0** | 并发多 Agent 各自独占 Git worktree + 内联 Diff 审查 + 舰队编排 + 远程续跑 | 放大 AgentHub 长板：**真人 + AI 队友同群聊协作（IM + Diff + Approval + Worktree 舰队）** |
| **Poteto (`pstack`) + OpenAI Harness Engineering** | 倒金字塔信任：强类型与单向架构 → 确定性标准工具链（`knip` / Go `deadcode` / 代码生成 / 自愈架构测试）→ 真实行为验证 → 地图式 `AGENTS.md` + 周期性 GC | 用标准工具与自愈结构测试取代手写正则仪式脚本；退役双轨同批次删净；验证只看真实架构与行为，不追纯数量指标 |

## 3. 协议栈分层边界

- **MCP**：仅用于 Agent ↔ Tools/Data（工具与上下文接入），不承载控制面路由、授权或流式 UI。
- **ACP / Direct SDK / 可选 Codex App-Server**：数据面进程与模型契约（Edge ↔ Coding Agent Runtime）。
- **自有 REST + Typed WebSocket**：AgentHub 产品控制面唯一 SSOT（[api/openapi.yaml](api/openapi.yaml)、[api/events.md](api/events.md)、[api/dispatch.md](api/dispatch.md)）。
- **A2A / AG-UI**：暂不作为内部协议；仅在跨域互操作或外部生态接入时作为边界翻译 adapter。

## 4. 工程宪法（长期可维护防回退）

1. **倒金字塔治理**：优先靠类型系统、单向依赖、代码生成和确定性工具保证质量，不靠堆叠散文规则祈祷遵守。
2. **先深后快**：先收敛小而深的接口接缝（`daemon/embedded`、`app/desktop-ui/src/host/desktopHost.ts`、`server/internal/service/auditport`），再放开并行开发。
3. **Data Shape First**：跨层改动先定死单一数据形态，减少手抄双份类型（MyGo 侧用 `mygo generate`，REST 侧逐步引入 OpenAPI → TypeScript 单向代码生成）。
4. **自愈结构门禁**：`server` 与 `daemon` 均通过 `architecture_test.go` 机械锁死单向分层，报错信息直接给出修复动作。
5. **同批次删净双轨**：新实现经行为验证通过后在同一批次删除旧实现、旧开关与旧测试；不留长期兼容壳、不留零实现的假想 Port、不留 `continue-on-error` 假绿。

## 5. 分波次重构路线图

### Wave 1 — 止血与清基线（基线已成形）
- **去 Rust/Tauri 化**：删除 `src-tauri` 整套 Rust/Cargo 体系，以纯 Go **MyGo `v1.0.0-beta.18`**（`CGO_ENABLED=0`）重构 `desktop/`，前端收敛到唯一桥接 `app/desktop-ui/src/host/desktopHost.ts`（ADR-038）。
- **退役 Mobile 死车道**：彻底删除 Expo/RN 移动端及依赖（ADR-039）。
- **CI 与 Verifier 瘦身**：精简 `.github/workflows/checks.yml` 与 `.github/workflows/release.yml`，移除 Tauri/Mobile/E2E 仪式脚本，保留 7 个分支保护 required checks 与全部安全/契约门禁（ADR-040）。
- **文档基线重置**：收口冗余文档，统一根 `ROADMAP.md`，并在 `scripts/verify/verify-doc-ssot.py` 固化路径存在性自检。

### Wave 2 — 推翻结构性屎山与深度模块收敛（Milestone 1 收口中）
- **W2-1 同进程内嵌 Edge 与真实内嵌打包（ADR-041，已完成）**：导出 `daemon/embedded` 并接入 `desktop/`，消灭桌面端外部 sidecar 子进程监管；`release.yml` 与 `Makefile` 构建桌面端前强制同步 `app/desktop-ui` 构建产物至 `desktop/internal/frontend/dist` 并通过 `release_bundle` 校验（缺失或占位即失败）。
- **W2-2 一等公民 Git Worktree 管理器与 Run 隔离（ADR-042，已完成）**：落地 `daemon/internal/worktree`、Edge `/v1/worktrees` REST API 与 `POST /v1/runs` 的 opt-in `worktreeIsolation`。
- **W2-3 直连 SDK 组装统一与无审批方必拒（已完成）**：统一 `daemon/cmd/agenthub-daemon/adapter_registry.go` 与 `daemon/embedded/embedded.go` 至 `httpserver.BuildAdapterRegistry`；修复 ACP 无 permission broker 默认放行缺口为 fail-closed 拒绝；以受控上游验证流式首段、取消释放后同会话重入、终态与防重（在尚无真实工具循环前不作工具循环承诺）。
- **W2-4 清除旧版聊天死轨（ADR-043，已完成）**：已删除零生产渲染的 `UnifiedComposer`、旧 composer 子树、`ConversationSidebar` 与 `ChatViewBridge`，并将 `SplitConversationPane` 迁至只读 `AssistantConversation`。
- **W2-5 彻底清空五态 `dataMode` 与生产 mock/demo 污染（已完成）**：已彻底删除 `auto/mock/fixture/observed/approved-real` 五态体系、旧 shared/desktop demo 目录、`webPlatformFixtures.ts` 与全部 `WORKBENCH_MOCK_*` 回退，Web 与 Desktop 生产源码及构建产物零残留。
- **W2-6 深化 Workbench Shell、前端平台接缝与共享事件响应（已完成）**：已删除零实现的 `TerminalPort` / `WorkspaceFilesPort` / `WorkspaceGitPort` / `localTerminal` 与假终端面板，将 `AgentHubWorkbench` 收敛为 5 组领域模型（`shell`/`sidebar`/`conversation`/`actions`/`routes`）并将 `app/workbench/src/index.ts` 从 216 行收缩至 18 行，新增 `app/shared/src/hub/hubEventReactor.ts` 统一双端 Hub 事件响应。后续按需引入 `knip` 死代码门禁。
- **W2-7 后端消融与自愈守卫（ADR-045，已完成）**：已删除 Edge `FileStore`、log-only 路由与 demo seed；已统一 Hub `PrivilegedActionAuditor` 端口与 `NewDispatchService` 构造；已补齐 Edge 自愈 `architecture_test.go` 与 `make gc-check`。

### Wave 3 — 2026 SOTA ADE 数据面与协议跃迁（Milestone 2）
- **W3-1 ADE 数据面 Runtime Adapter 收敛（ADR-044，已完成）**：已将 `daemon/internal/adapters/` 从 6 族收口为 **ACP（`profiles.go` 统一 `claude`/`codex`/`opencode`）+ Direct SDK** 两条深度接缝，删除旧 `claude_code.go`、`parser_ndjson*`、控制协议桩与自由文本 `adapters/orchestrator/`（净删 >10,400 LOC），补齐 ACP `Plan`/`SessionInfoUpdate`/`ToolCallUpdate` 映射与防回退架构守卫。
- **W3-2 统一流式原语与确定性审批（ADR-044，已完成）**：Edge 侧已落地 `daemon/internal/events/item_normalizer.go`（`Thread → Turn → Item` 7 类原语 + 3 态生命周期）与 `GET /v1/runs/{id}/items`，并将 `surfacing` / `mcpconfig` 迁出 `adapters/`、删净 `sdk_fixture_mapper`；Hub 侧已落地持久化审批意图与执行回执分离（#2353，含 PostgreSQL 16 `REPEATABLE READ` 快照一致与双进程 Edge 重试幂等验证）。
- **W3-3 Worktree UI 闭环**：在工作台内联展示并发 Thread 的独立 Git worktree 分支 Diff、审查、应用与清理。
- **W3-4 前后端事件投影统一（已完成）**：已抽出 Web 与 Desktop 共享的 `app/shared/src/hub/hubEventReactor.ts`（统一消息、会话、置顶、设备、团队事件与断线恢复），保留 Desktop 独占 Local Edge 边界。
- **W3-5 原子目录/模块/CI 命名收口（已完成）**：保留独立品牌 `AgentHub`，已一次性原子收口顶层目录与 Go module（`server/`、`daemon/`、`desktop/`、`pkg/` → `github.com/TokenDanceLab/AgentHub/*`）、前端包与目录（`app/desktop-ui/`、`@agenthub/web`、`@agenthub/desktop`）、Docker/GHCR 镜像（`ghcr.io/tokendancelab/agenthub-server`）、CI 检查（`go-server`/`go-daemon`）及环境变量（`AGENTHUB_DAEMON_*`/`AGENTHUB_SERVER_*`/`VITE_DAEMON_*`/`VITE_SERVER_*`），不留双轨别名。

### Wave 4 — 舰队协作与远端沙箱（远期）
- 远端不可信代码执行接入隔离沙箱（microVM / 容器 + egress allowlist + 短生命周期凭据）。
- 在 IM 群聊工作台之上提供轻量化多 Agent 舰队总览（并发 Thread / Worktree 状态、批量审批、产物预览与成本预算上限）。

## 6. 反模式（不做清单）

- 不恢复 Tauri/Rust 桌面壳或 Expo/RN 移动端。
- 不为单次踩坑堆叠新的 Python 正则巡检脚本或散文规则，不以纯行数/数量指标替代架构与行为验证。
- 不在无真实消费者的情况下预造空 Port、空插件框架或长期双轨开关。
- 不把 `server` 变成模型 Turn 执行器，不让 LLM 充当确定性路由/审批状态机。
