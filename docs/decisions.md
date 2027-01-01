# AgentHub Decisions

> 何时读：需要了解某项架构取舍的背景与后果，或在落地重大设计决策后追加记录时读。

本表保留作出决定时的背景与代价。后续调整追加新记录并引用被替代的决定，保留原条目。现行契约见[运行架构](architecture.md)，设计过程见 [RFC 索引](rfcs/README.md)。

| ID | 背景 | 决定与后果 |
|---|---|---|
| ADR-001 | 单进程引擎需要崩溃后状态可信、避免外部数据库依赖。 | 采用单文件 SQLite WAL + 非阻塞数据目录独占锁；实体变更与事件同事务提交，启动时执行崩溃对账（[RFC-001](rfcs/archive/001-storage-and-reconciliation.md)）。代价是写操作串行化，并由事务与对账代码保证一致性。 |
| ADR-002 | 支持多种编码 Agent，但不想为每个 Agent 修改内核。 | 执行层拆为 `proc` 进程树监督、`acp`/`cli` 协议驱动、声明式 `HarnessProfile` 与三档持久化审批（[RFC-002](rfcs/archive/002-harness-drivers-and-process-tree.md)）。内核只依赖窄驱动接口；新增 Agent 通过 Profile 或轻量驱动接入。 |
| ADR-003 | 文件时间戳不足以证明检查与交付针对同一份内容。 | 使用流式 `AHG1` 内容指纹与 `AHT1` 目标指纹，文件变动令旧检查与旧批准失效（`409 STALE_REVISION`）；支持 `branch` 与 `local_apply` 两种交付模式（[RFC-003](rfcs/archive/003-revision-digest-and-delivery.md)）。代价是交付前需计算完整内容指纹。 |
| ADR-004 | 桌面端与浏览器端需要一致的界面，并减少分发与进程管理成本。 | 两端共用 `ui/`，经 `go:embed` 打进单二进制，桌面壳 `shell/` 同进程嵌入 `engine/embedded`，不运行外部 sidecar 进程（[RFC-004](rfcs/archive/004-workbench-ui-and-desktop-shell.md)）。 |
| ADR-005 | 单机工作台要能逐步演进到多设备与多人协作，同时保留本机执行主权。 | 按六阶段演进，Engine 保有私有会话、审批与执行，Relay 保持无状态且不执行任务（[RFC-005](rfcs/005-remote-access-and-evolution.md)）。远端能力在对应阶段实现，不在单机版提前引入。 |
| ADR-006 | 密钥与文档漂移需要自动检查。 | Secret 扫描由 `gitleaks` 默认规则集承担（`.gitleaks.toml`）；CI 不变量与文档 SSOT 由仓库内验证脚本和编译级 `architecture_test.go` 守卫。 |
| ADR-007 | 旧的 `Repo / Work` 审稿机模型绑定 Git，无法覆盖任意目录。 | 0.x 阶段改为通用 `Environment → Project → Thread → Turn` ADE 模型：任意本地目录、多仓发现、自定义 Worktree、直接发送任务、`RuntimeMode` 与实时 Diff（[RFC-007](rfcs/archive/007-project-thread-ade-model.md)）。旧模型与对应测试在同一批清理。 |
| ADR-008 | 用户需要在普通文件夹中预览产物、排队追问并接入自定义运行器。 | 文件树与多格式预览对所有目录开放；追问队列（`thread_queue`）与结构化工作流项（`items_json`）持久化在 SQLite v3；运行器发现收口于 `ProviderAdapter` 并支持免重启的 `custom_harnesses`；前端保持 `useSyncExternalStore` 状态层，不引入额外状态库。 |
| ADR-009 | `app` 与 `ExecutionPane` 同时承担存储、协议适配、界面与连接逻辑，难以独立测试和演进。 | 拆分 `ports_*.go`；抽离 `internal/workspace`（文件索引、预览注册表、隔离附件）与 `internal/eventbus`；`app` 不直接导入 `harness/acp`、`harness/cli` 或 `adapter/git`，由 `engine/embedded` 装配；前端拆出 `ui/src/types/protocol.ts` 与框架无关的 `ui/src/runtime/`。后果：依赖方向由 `architecture_test.go` 守卫，新增适配器须在组合根登记。 |
| ADR-010 | 新增预览格式、检查器标签和命令会反复改动壳层，连接重试逻辑也散落在页面中。 | 预览器、检查器标签与命令面板走开放注册表，国际化使用类型化键值字典并支持 `registerLocale`；连接监督器统一负责重连退避与前台 `/api/v1/health` 探活，并分离 `online` 与 `syncing`。后果：扩展优先挂注册表；重连只重读快照与 `seq` 增量，不重放写命令；相关行为由 `ui/test/runtime-connection.test.ts` 等守卫（[desktop.md](architecture/desktop.md)）。 |
| ADR-011 | 会话续接依赖运行器私有历史，换运行器后上下文丢失；运行器无法共享可复用的工作流；外部 MCP 缺少受控的配置方式。 | 以引擎自持 `run_items` 与 Thread 谱系承载 Fork、Handoff、导出和搜索；采用开放 `SKILL.md` 标准并按来源分层授权，仓库 Skill 需按内容哈希显式批准；出向 MCP 仅允许 `${ENV}` 引用，协作 MCP 每 Run 使用独立令牌，委派深度上限 2（[RFC-008](rfcs/008-session-primitives-open-skills-dual-mcp.md)）。后果：Phase A 不改 schema，Phase B 通过 `v0004` 增量加表加列；完整边界见 RFC-008 与[安全模型](architecture/security.md)。 |
