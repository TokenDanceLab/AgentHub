# AgentHub RFCs

本目录维护 AgentHub v2 的公开设计规范（RFC），供维护者与外部贡献者对齐核心边界、不变量和演进方向。

- 代码目录：`engine/`、`ui/`、`shell/`、`pkg/`
- 工程约束与验证入口见 [AGENTS.md](../../AGENTS.md)，运行架构总览见 [architecture.md](../architecture.md)，产品长期方向见 [ROADMAP.md](../../ROADMAP.md)。

## RFC 索引

| 编号 | 标题 | 状态 | 覆盖模块 |
|---|---|---|---|
| [RFC-001](001-storage-and-reconciliation.md) | 本地存储、并发边界与崩溃对账 | Implemented | `engine/internal/store`、`engine/internal/reconcile` |
| [RFC-002](002-harness-drivers-and-process-tree.md) | 通用 Harness 抽象、协议驱动与进程树托管 | Implemented | `engine/internal/harness`、`engine/internal/proc`、`pkg/winjob` |
| [RFC-003](003-revision-digest-and-delivery.md) | 修订指纹、双模式 Git 交付与本地协议 | Implemented | `engine/internal/adapter/git`、`engine/internal/server`、`engine/internal/mcp` |
| [RFC-004](004-workbench-ui-and-desktop-shell.md) | 共用工作台 UI 与 MyGo 桌面宿主 | Implemented | `ui/`、`shell/`、`engine/embedded` |
| [RFC-005](005-remote-access-and-evolution.md) | 多环境执行、中心化中继与六阶段演进架构 | Active Direction | 产品阶段边界与端云拓扑 |
| [RFC-006](006-harness-ecosystem-and-builtin-agent.md) | Harness 生态深化与内置 Agent 提案 | Draft | `engine/internal/harness`、`tdagent` 演进方向 |
