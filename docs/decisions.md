# AgentHub Decisions

> 当前仍约束实现的架构裁决，每条一句话。ADR 编号保留历史追溯。主架构见 [architecture.md](architecture.md)。

| ID | 当前结论 |
|---|---|
| ADR-001 | Hub/Edge 双层：Hub 负责账号、IM、同步、路由、审批、审计；Edge 负责本地执行、adapter、workspace、事件与本地持久化。 |
| ADR-002 | 运行事件走 typed WebSocket event stream；CLI NDJSON/JSONL 只在 Edge adapter 内解析；REST 负责查询与普通 RPC。 |
| ADR-003 | 服务端状态用 TanStack Query，客户端 UI 临时状态用 Zustand。 |
| ADR-004/007 | Edge 用 Go `os/exec` + AgentAdapter/Registry 管理 runtime；新增 runtime 只经 adapter 接口接入，前端不感知 CLI 差异。 |
| ADR-006 | Agent 间协作以 Hub typed TeamAssignment / TeamRun 为事实源；IM message 只是人可读投影，不作为 Agent 决策输入。 |
| ADR-008 | 设计 token 化：`app/shared/src/styles/` 与 `app/shared/src/designTokens.ts` 是 SSOT；CSS Modules + OKLCH + `--td-*`，禁止组件级硬编码色值。 |
| ADR-010 | Edge 暴露 MCP-compatible capability 时只做 narrow tool surface，不为每个外部工具做专用协议。 |
| ADR-011 | 前端保持 pnpm workspace / shared package 架构；Web/Desktop 共享类型与 UI contract，平台能力留在各端 adapter。 |
| ADR-015 | 服务间禁止循环依赖；优先窄接口、构造函数显式依赖和事件中介。 |
| ADR-016 | Hub→Edge dispatch 必须有 delivery outbox / ACK / retry / dead-letter；禁止 fire-and-forget 造成状态永久分歧。 |
| ADR-017 | 授权区分身份令牌与 per-run capability token；最小代理权按 task-scoped / per-action 执行。 |
| ADR-018 | 仓库根布局保持 README/AGENTS/LICENSE/go.work/.github 与根级 CI/编辑器配置。 |
| ADR-019 | WebSocket 事件流走单一 bus 抽象；reconnect 补数据、dispatch、停机广播、jitter、CAS 由 bus 统一承担。 |
| ADR-020 | execution target `target_type` 的 DB CHECK 与 service/route 取值集合同名同序，组合约束留在 service 层。 |
| ADR-022 | 已发布迁移不可变；修复走后续迁移，新迁移使用幂等语法，legacy 数据另走 backfill。 |
| ADR-023 | 桌面宿主安全：最小权限 command/IPC capability、出站 URL allowlist、renderer 无 raw process/文件系统访问。 |
| ADR-024 | `hub-server/internal/service/` 与 `edge-server/internal/adapters/` 按领域/Agent 家族拆子包；新领域逻辑不放回平铺包。 |
| ADR-025 | 双平面：Hub 是控制面、不执行模型 Turn；Edge 是数据面并产生证据。 |
| ADR-026 | 自有 REST/WS 是产品契约 SSOT；MCP/A2A/AG-UI 只做 capability mapping；事件一致性与最小代理权进入实施合同。 |
| ADR-027 | OTel GenAI 命名口径：GenAI span 用 `agenthub.run*` / `gen_ai.*`；不为 WS 帧、DB/Redis 建 GenAI span。 |
| ADR-028 | secret 门禁由 `gitleaks` 默认规则集承担，仓库只维护 `.gitleaks.toml`；夹具只允许 `condition = "AND"` 的精确 `(path, literal)` 放行，禁止目录/glob 包级豁免（`.gitleaks.toml` / `.github/workflows` 依赖此约束）。 |
| ADR-030 | 对外契约：`x-agenthub-owner` 只用 Hub/Edge；端点级 `x-agenthub-status` 只取 implemented/planned，schema 级另允许 contract-draft（`api/conventions.md` 依赖此约定）。 |
| ADR-031 | 分页超过声明上限时夹到上限并回传 `nextCursor`/`hasMore`，不返回 400；被夹短的页仍可续取。 |
| ADR-032 | CI 保留 Windows 原生 Go/前端合同；`go-hub`/`go-edge` 为单 lane（lint/gosec+vet/race 单测/govulncheck），不再分片或维护覆盖率合并。 |
| ADR-033 | regenerate 的 identity 是 task id；不从 message id / client_msg_id 猜 task id；demo 与未登录端 fail-closed、零请求。 |
| ADR-034 | Project lifecycle 只由服务端契约定义；后端没有 status 字段时，前端不发明筛选或状态标签。 |
| ADR-029/035 | Web 的 Query key 唯一产出点是 `app/shared/src/stores/queryKeys.ts`；键工厂必须有消费者，失效只引用工厂；Web 使用 `webQueryKeys`，Desktop 的 Hub query keys 按同一规则收敛。 |
| ADR-036 | Browser preview：`frame-src` 放行任意 https 与 loopback http；HTML/远程 iframe 用 `sandbox=allow-scripts`（不含 `allow-same-origin`）；PDF 不加 sandbox。 |
| ADR-037 | 授权/会话撤销世代是持久安全事实：browser session 绑定 subject epoch，Account back-channel logout 推进 epoch 并可拒绝旧 callback；不可回退到不检查 generation/client 的旧代码。 |
| ADR-038 | 桌面宿主迁移：Tauri 2 / Rust → MyGo v1.0.0-beta.18（纯 Go，`CGO_ENABLED=0`）。原生 WebView + typed Go↔TS IPC 承担 Edge 生命周期、OIDC loopback（`127.0.0.1:53682`）、OS keyring、allowlist 文件访问与托盘；Rust/Tauri 不再属于构建栈。 |
| ADR-039 | 退役 Expo / React Native 移动端车道：产品端收敛为 MyGo Desktop + Web；移动端相关包、依赖、CI lane 与发布路径全部移除，不再作为 fixture/边界验证 lane 存在。 |
| ADR-040 | CI 与 verifier 收敛到高杠杆契约：保留 7 个 required checks 与 `docs/governance/verifier-map.md` 登记的门禁；Tauri/Mobile/真实 E2E/性能泄漏等重 verifier 与遗留 lane 退休，证据改由实际运行命令与运维/发布流程单独记录。 |
| ADR-041 | Local-First 同进程内嵌 Edge：MyGo `desktop-shell` 通过公开包 `edge-server/embedded` 同进程运行本地 Edge，彻底淘汰外部 sidecar 子进程监管与打包；独立 `agenthub-edge` 二进制仅用于远端/无头节点。 |
| ADR-042 | 并发 Agent 一等公民 Git Worktree 隔离：`edge-server/internal/worktree` 提供 fail-closed allowlist、严格 `ThreadID` 与主仓防删保护，避免多 Agent 同目录互踩。 |
| ADR-043 | 单一聊天面与生产单一真实模式：`assistant-ui` ExternalStore 是唯一聊天表面，彻底清除 `UnifiedComposer`/`ConversationSidebar`/`ChatViewBridge` 死轨；生产 Web/Desktop 恒为真实数据模式，demo/mock 不进入生产回退路径。 |
| ADR-044 | Runtime 与流式原语收敛：数据面 Adapter 向 `ACP + Direct SDK + 可选 Codex App-Server` 收敛，逐步淘汰手搓 CLI stdout 解析器；内部执行流向 `Thread → Turn → Item` 与确定性审批回执收敛。 |
| ADR-045 | 倒金字塔工程治理（Poteto Pyramid + Harness Engineering）：优先用强类型、自愈 `architecture_test.go`、标准 GC 工具（`knip` / Go `deadcode`）与协议代码生成替代散文规则和手写正则门禁；退役双轨同批次删净。 |
