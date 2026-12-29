# AgentHub v2 架构演进与重构路线图（Roadmap）

> 架构现状见 [architecture.md](architecture.md)，稳定裁决见 [decisions.md](decisions.md)。本文件是 v2 激进清理与长期可维护架构的唯一路线图；只记录当前已验证方向与分波次任务，不写虚构进度。

## 1. 行业对标与第一性原理共识（2026）

横向吸收 2026 主流编码 Agent 与多 Agent 工作台架构，所有成熟系统已收敛到同一组核心原则：

| 参考系 | 核心机制 | AgentHub 吸收与落地策略 |
|---|---|---|
| **OpenCode 2.0** | 轻量本地 Daemon（HTTP/OpenAPI + SSE）+ 多无状态薄客户端；原生 `opencode acp` | Local-First 守护进程优先，Web 与 Desktop 走同一套客户端契约，消除双端胶水分叉 |
| **Codex App-Server / Desktop** | 双向 JSON-RPC 2.0；极简三层原语 **`Thread → Turn → Item`**；支持 `turn/steer`、`turn/interrupt` 与 Server 主动发起的交互式 Approval；明确不用 MCP 做控制面 | 保留自有 REST/WS 控制面 SSOT；将 40+ 碎片 `run.agent.*` 归一为 `Thread → Turn → Item` 流式模型与确定性 Approval 状态机 |
| **Claude Code（2026）** | Agent SDK + Desktop/Remote Channels + 原生 Git Worktree（`.worktreeinclude`）+ 隔离上下文 Orchestrator-Worker Subagents | 强化 `edge-server/internal/worktree` 一等公民会话隔离；子任务按隔离上下文与模型路由执行 |
| **T3 Code** | 严格分离环境拥有方 Server 与薄控制面 UI；Desktop 内嵌本地 server；Provider Adapter 封死多 Agent 差异 | MyGo `desktop-shell` 同进程内嵌 `edge-server/embedded`，消灭外部 sidecar；UI 层彻底与 CLI 差异解耦 |
| **Orca ADE / Conductor / Vibe Kanban / Cursor 2.0** | 并发多 Agent（4–8 路）各自独占 Git worktree + 内联 Diff 审查 + 看板/IM 舰队编排 + 远程 SSH/VM 续跑 | 坚持 AgentHub 的差异化长板：**真人 + AI 队友同群聊协作（IM + Diff + Approval + Worktree 舰队）** |
| **Poteto (`pstack`) + OpenAI Harness Engineering** | **倒金字塔信任**：强类型与单向架构 → 确定性标准工具链（`knip` / Go `deadcode` / 代码生成 / 带修复提示的自愈架构测试）→ 真实运行态验证 → 极简地图式 `AGENTS.md`（≤80 行）+ 周期性 GC | 用标准静态工具与自愈结构测试取代手写 Python 正则仪式脚本；每个大波次必做死代码 GC，拒绝兼容壳与散文治仓 |

## 2. 协议栈分层边界

- **MCP**：仅用于 Agent ↔ Tools/Data（工具与上下文接入），不承载控制面路由、授权或流式 UI。
- **ACP / Codex App-Server / Direct SDK**：数据面进程与模型契约（Edge ↔ Coding Agent Runtime）。
- **自有 REST + Typed WebSocket**：AgentHub 产品控制面唯一 SSOT（[api/openapi.yaml](../api/openapi.yaml)、[api/events.md](../api/events.md)、[api/dispatch.md](../api/dispatch.md)）。
- **A2A / AG-UI**：暂不作为内部协议；仅在跨域互操作或外部生态接入时作为边界翻译 adapter。

## 3. 工程宪法（长期可维护防回退）

1. **倒金字塔治理**：优先靠类型系统、单向依赖、代码生成和确定性工具保证质量，不靠拉长 `AGENTS.md` 祈祷遵守。
2. **先深后快（Go Deep First to Go Fast）**：先收敛小而深的接口接缝（例如 `edge-server/embedded`、`app/desktop/src/host/desktopHost.ts`），再放手多路并行。
3. **Data Shape First**：跨层改动先定死单一数据形态，禁止边猜字段边写兼容胶水；消除手抄双份类型（MyGo 侧用 `mygo generate`，REST 侧逐步引入 OpenAPI → TypeScript 单向代码生成）。
4. **自愈结构门禁**：`hub-server` 与 `edge-server` 均以 `architecture_test.go` 机械锁死单向分层，且报错信息直接写明修复路径，让 Agent 一次自修通过。
5. **同批次删净双轨（GC 纪律）**：新实现过绿后必须在同一批次删除旧实现、旧开关与旧测试；不留 `v1/v2` 长期切换、不留零实现的假想 Port、不留 `continue-on-error` 假绿。

## 4. 分波次重构路线图

### Wave 1 — 止血与清基线（基线已成形）
- **去 Rust/Tauri 化**：删除 `src-tauri` 整套 Rust/Cargo 体系，以纯 Go **MyGo `v1.0.0-beta.18`**（`CGO_ENABLED=0`）重构 `desktop-shell/`，前端收敛到唯一桥接 `app/desktop/src/host/desktopHost.ts`（ADR-038）。
- **退役 Mobile 死车道**：彻底删除 Expo/RN 移动端及依赖（ADR-039）。
- **CI 与 Verifier 瘦身**：`.github/workflows/checks.yml` 从 2,199 行压至 ~500 行，删除 25 个仪式脚本，保留 7 个分支保护 required checks 与全部安全/契约门禁（ADR-040）。
- **文档基线重置**：文档从 25 文件收口为高信噪比 owner 文档，并在 `scripts/verify/verify-doc-ssot.py` 固化路径存在性自检。

### Wave 2 — 推翻结构性屎山与深度模块收敛（进行中）
- **W2-1 同进程内嵌 Edge（ADR-041）**：导出 `edge-server/embedded` 并接入 `desktop-shell/`，彻底移除桌面端外部 sidecar 子进程监管、重启退避与跨进程日志管道，产出单二进制纯 Go 桌面应用。
- **W2-2 一等公民 Git Worktree 管理器（ADR-042）**：落地 `edge-server/internal/worktree`（fail-closed allowlist、严格 `ThreadID`、主仓防删、并发隔离与清理）。
- **W2-3 清除旧版聊天死轨（ADR-043）**：彻底删除零生产渲染的 `UnifiedComposer`、`app/workbench/src/composer`、`ConversationSidebar`，并将 `SplitConversationPane` 迁至 `assistant-ui` 后清退旧 `chatview` 渲染树。
- **W2-4 生产单一真实模式**：彻底剥离 `app/shared/src/demo` 与 `WORKBENCH_MOCK_*` 生产回退路径（修复 contacts 路由与 Desktop 根模式泄漏），测试 fixture 仅留开发/测试入口。
- **W2-5 深化 Workbench Shell 与前端平台接缝**：将 `AgentHubWorkbenchProps` / `WorkbenchFrameProps` 的百余标量 prop 聚拢为 4 个域视图模型，收缩 barrel 导出；删除零真实实现的假想 Port（如未接线终端/本地 Git 占位接口），收敛 `app/shared/src/platform/types.ts` 为精简深度契约。
- **W2-6 后端消融与自愈守卫（ADR-045）**：删除 Edge `FileStore`、log-only 路由分类器与 demo seed；合并 Hub 重复 5 份的 `PrivilegedActionAuditor` 与重复构造路径；补齐 Edge 自愈 `architecture_test.go` 并在前端接入 `knip` 死代码门禁。

### Wave 3 — 2026 SOTA 核心能力跃迁（规划中）
- **W3-1 Runtime Adapter 收敛（ADR-044）**：收敛 `edge-server/internal/adapters/` 为 **ACP 主干 + Direct SDK + 可选 Codex App-Server JSON-RPC 2.0** 三条深度接缝，淘汰脆弱的手写 CLI stdout/NDJSON 解析器。
- **W3-2 统一流式原语与确定性审批（ADR-044）**：内部实时流向 **`Thread → Turn → Item`** 收敛（含 `steer` / `interrupt`）；落地持久化审批意图与执行回执分离（关闭 #2353）。
- **W3-3 Worktree 接入 Run 生命周期与 UI**：每个并发 Agent Thread 可选自动分配独立 Git worktree，内联展示分支 Diff、审核与应用/清理。
- **W3-4 前后端事件投影统一**：抽出 Web 与 Desktop 同语义的 Hub 事件响应器到 `app/shared/src/hub/`，消除双端缓存桥重复逻辑。
- **W3-5 原子命名收口（待维护者拍板时机）**：一次原子切换消除模糊旧名——目录与概念收敛为 `daemon`（原 `edge-server`）/ `server` 或 `cloud`（原 `hub-server`）/ `desktop` / `web`，同步 `go.work`、发布工作流与部署配置，不留双轨别名。

### Wave 4 — 舰队协作与远端沙箱（远期）
- 远端不可信代码执行接入隔离沙箱（microVM / 容器 + egress allowlist + 短生命周期凭据）。
- 在 IM 群聊工作台之上提供轻量化多 Agent 舰队总览（并发 Thread / Worktree 状态、批量审批、产物预览与成本预算上限）。

## 5. 明确的反模式（不做清单）

- 不恢复 Tauri/Rust 桌面壳或 Expo/RN 移动端。
- 不为单次踩坑堆叠新的 Python 正则巡检脚本或百行散文规则。
- 不在无真实消费者的情况下预造空 Port、空插件框架或 v1/v2 长期双轨开关。
- 不把 `hub-server` 变成模型 Turn 执行器，不让 LLM 充当确定性路由/审批状态机。
