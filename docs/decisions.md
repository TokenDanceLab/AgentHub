# AgentHub Decisions

> 何时读：需要了解某项架构取舍的历史背景，或在落地重大设计决策后追加记录时读。

本表保留作出决定时的背景与取舍。后续调整追加新记录并引用被替代的决定，保留原条目。现行契约见[运行架构](architecture.md)，设计过程见 [RFC 索引](rfcs/README.md)。

| ID | 决策记录 |
|---|---|
| ADR-001 | 单文件 SQLite WAL + 非阻塞数据目录独占锁；实体变更与事件同事务提交，启动时执行只读核验与 fail-closed 崩溃对账（[RFC-001](rfcs/archive/001-storage-and-reconciliation.md)）。 |
| ADR-002 | 执行层正交拆分为 `proc` 进程树监督、`acp`/`cli` 协议驱动、声明式 `HarnessProfile` 与三档持久化审批闸门，内核零硬编码具体 Agent（[RFC-002](rfcs/archive/002-harness-drivers-and-process-tree.md)）。 |
| ADR-003 | 免 `mtime` 信任的流式 `AHG1` 内容指纹与 `AHT1` 目标指纹，任何文件变动令旧检查与旧批准失效（`409 STALE_REVISION`）；支持 `branch` 与 `local_apply` 双模式交付（[RFC-003](rfcs/archive/003-revision-digest-and-delivery.md)）。 |
| ADR-004 | 浏览器与纯 Go MyGo 桌面壳 `shell/` 共用 `ui/`，经 `go:embed` 打进单二进制并同进程嵌入 `engine/embedded`，零外部 sidecar 进程（[RFC-004](rfcs/archive/004-workbench-ui-and-desktop-shell.md)）。 |
| ADR-005 | 按六阶段复杂度演进（单机 ADE → 多设备 → 多环境 → 中心化 Relay → 多用户 IM → 多用户 Agent IM）；Engine 永远保有私有会话、审批与执行主权，Relay 严格无状态且不执行任务（[RFC-005](rfcs/005-remote-access-and-evolution.md)）。 |
| ADR-006 | Secret 门禁由 `gitleaks` 默认规则集承担（`.gitleaks.toml`）；CI 不变量与文档 SSOT 由仓库内验证脚本和编译级 `engine/internal/architecture/architecture_test.go` 守卫。 |
| ADR-007 | 0.x 阶段放弃旧的 Git 强绑定 `Repo / Work` 审稿机模型，零垫片重构为通用 `Environment → Project → Thread → Turn` ADE 模型：支持任意本地目录与多仓发现、可自定义 Worktree 策略、无弹窗直聊、`RuntimeMode` 自主度与实时 Diff（[RFC-007](rfcs/archive/007-project-thread-ade-model.md)）。 |
| ADR-008 | 将 AgentHub 明确为通用多 Agent 工作台与未来 Agent IM 底座：工作区文件树与纯标准库多格式预览（PDF/Office/CSV/HTML/Markdown/图片）对所有目录开放；追问队列（`thread_queue`）与结构化工作流项（`items_json`）持久化在引擎侧 SQLite v3；运行器发现收口于 `ProviderAdapter` 并支持零重启 `custom_harnesses`；前端保持零额外重依赖的 `useSyncExternalStore` 薄状态层。 |
| ADR-009 | 确立高可扩展正交模块骨架并编入编译/静态守卫：淘汰 `m1_ports.go` 拆分为 `ports_{workspace,vcs,runtime,service}.go`；将通用文件索引、可扩展 `PreviewRegistry` 与隔离附件库（存放在 `<data_dir>/attachments/`，绝不污染用户工作区）抽离为 `internal/workspace`；抽离带背压溢出信号的 `internal/eventbus`；`internal/app` 禁止直连 `harness/acp`、`harness/cli` 与 `adapter/git`；前端抽离纯协议 `ui/src/types/protocol.ts` 与框架无关的 `ui/src/runtime/`（可实例化多环境 `EngineClient` + 单一 `/api/v1/health` 连接监督器）。 |
| ADR-010 | 前端可扩展性与连接运行时收口为零新增依赖的一等契约：产物预览（`PreviewRegistry` / `registerPreviewRenderer`）、右侧检查器标签（`InspectorRegistry` / `registerInspectorTab`）与命令面板（`CommandRegistry` / `registerCommandProvider`）统一走开放注册表，新增能力优先挂注册表而非修改核心壳层；国际化采用 `useSyncExternalStore` 驱动的类型化键值字典（内置 `en` / `zh-CN`），开放 `registerLocale` 扩展社区语言包且缺键回退英文；连接监督器维持单一重连所有权（抖动指数退避 + 前台 `/api/v1/health` 探活，探活健康不拆流），严格分离传输连通性 `online` 与数据新鲜度 `syncing`，重连横幅经 1.5s 宽限期才展示、瞬时刷新不闪告警，重连只补读快照与 `seq` 增量事件、永不静默重放写命令（[desktop.md](architecture/desktop.md)）。 |
| ADR-011 | 确立 RFC-008 架构方向：以引擎自持 `run_items` 与 Thread 谱系承载会话原语（可移植 Fork、预算化 Handoff、导出与全局搜索）；以开放 `SKILL.md` 标准实现发现、`$skill` 触发、原生透传或有界注入且开关只减不加；出向 MCP 仅允许 `${ENV}` 引用并按 `mcpCapabilities` 注入，内向协作 MCP 每 Run 使用独立 256-bit 作用域令牌；委派沿 `parent_thread_id` 与 `delegations` 异步唤醒落地，全程遵循只缩不扩、人类独占审批与密钥零落盘，分 Phase A 零 Schema → Phase B `v0004` → Phase C 多 Bot / 阶段 5 就绪三阶段交付（[RFC-008](rfcs/008-session-primitives-open-skills-dual-mcp.md)、[security.md](architecture/security.md)）。 |
