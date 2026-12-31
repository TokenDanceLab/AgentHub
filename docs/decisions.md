# AgentHub Decisions

本表记录当前约束 `engine/`、`ui/`、`shell/` 与共享 `pkg/` 的核心架构决策，完整背景与契约见 [RFC 索引](rfcs/README.md) 与 [architecture.md](architecture.md)。

| ID | 当前结论 |
|---|---|
| WD-001 | 单文件 SQLite WAL + 非阻塞数据目录独占锁；实体变更与事件同事务提交，启动时执行只读核验与 fail-closed 崩溃对账（[RFC-001](rfcs/001-storage-and-reconciliation.md)）。 |
| WD-002 | 执行层正交拆分为 `proc` 进程树监督、`acp`/`cli` 协议驱动、声明式 `HarnessProfile` 与三档持久化审批闸门，内核零硬编码具体 Agent（[RFC-002](rfcs/002-harness-drivers-and-process-tree.md)）。 |
| WD-003 | 免 `mtime` 信任的流式 `AHG1` 内容指纹与 `AHT1` 目标指纹，任何文件变动令旧检查与旧批准失效（`409 STALE_REVISION`）；支持 `branch` 与 `local_apply` 双模式交付（[RFC-003](rfcs/003-revision-digest-and-delivery.md)）。 |
| WD-004 | 浏览器与纯 Go MyGo 桌面壳 `shell/` 共用 `ui/`，经 `go:embed` 打进单二进制并同进程嵌入 `engine/embedded`，零外部 sidecar 进程（[RFC-004](rfcs/004-workbench-ui-and-desktop-shell.md)）。 |
| WD-005 | 按六阶段复杂度演进（单机 ADE → 多设备 → 多环境 → 中心化 Relay → 多用户 IM → 多用户 Agent IM）；Engine 永远保有私有会话、审批与执行主权，Relay 严格无状态且不执行任务（[RFC-005](rfcs/005-remote-access-and-evolution.md)）。 |
| WD-006 | Secret 门禁由 `gitleaks` 默认规则集承担（`.gitleaks.toml`）；CI 不变量与文档 SSOT 由仓库内验证脚本和编译级 `engine/internal/architecture/architecture_test.go` 守卫。 |
