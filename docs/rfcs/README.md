# AgentHub RFCs

> 何时读：发起跨模块设计提案、查阅演进方向，或确认已落地 RFC 与现行契约对应关系时读。

要了解工作台如何运行，请从[运行架构](../architecture.md)进入对应的架构文档或接口参考。RFC 保存提案与当时的设计背景：活跃提案位于 `docs/rfcs/` 根目录，已落地的冻结快照归档在 `docs/rfcs/archive/`。

## 方向与提案

| 文档 | 状态 | 讨论范围 |
|---|---|---|
| [RFC-005](005-remote-access-and-evolution.md) | Active Direction | 多设备、多环境、Connect、无状态 E2EE Relay 与团队协作的边界 |
| [RFC-006](006-harness-ecosystem-and-builtin-agent.md) | Draft | 内置运行器、ACP 严格规范与多 Harness 适配判据 |
| [RFC-008](008-session-primitives-open-skills-dual-mcp.md) | Active Direction | 会话原语（谱系 / Fork / Handoff / `run_items`）、开放 `SKILL.md` Skills、双向 MCP、多会话与多 Bot 协作，以及 `v0004` 迁移与三阶段交付 |

## 已落地的历史快照

以下归档在 `docs/rfcs/archive/` 中的 RFC 均为 **Implemented**，正文冻结，可能与后续版本不同。修改已实现的行为时更新右栏文档。

| 历史设计 | 现行契约 |
|---|---|
| [RFC-001 · 存储和对账](archive/001-storage-and-reconciliation.md) | [数据模型与恢复](../architecture/storage.md) |
| [RFC-002 · 驱动和进程树](archive/002-harness-drivers-and-process-tree.md) | [运行器接入](../reference/harnesses.md)、[运行与物理目录写锁](../architecture/storage.md#运行与物理目录写锁) |
| [RFC-003 · 指纹、交付和本地协议](archive/003-revision-digest-and-delivery.md) | [交付](../architecture/delivery.md)、[HTTP 与 SSE](../reference/local-api.md)、[MCP 边界](../architecture.md) |
| [RFC-004 · 工作台和桌面壳](archive/004-workbench-ui-and-desktop-shell.md) | [宿主边界](../architecture/desktop.md) |
| [RFC-007 · 通用 Project / Thread ADE 模型](archive/007-project-thread-ade-model.md) | [运行架构](../architecture.md)、[存储与物理目录锁](../architecture/storage.md)、[工作区与交付](../architecture/delivery.md)、[HTTP 与 SSE](../reference/local-api.md) |

## 提案生命周期

1. 在 Issue 中说明用户遇到的问题。涉及多模块边界、协议兼容性或持久化取舍时，再提交带编号的 Draft，写清约束、备选方案、迁移和验证办法。局部修正直接走 PR。
2. 讨论中更新提案。Active Direction 表示认可演进方向，实际排期和待验目标见[路线图](../../ROADMAP.md)。
3. 实现落地的 PR 同步更新正式架构、接口参考和受影响的指南，必要时追加[决策记录](../decisions.md)。在提案顶部标记 Implemented，链接到现行契约，将文件移入 `docs/rfcs/archive/` 并在历史快照表登记，同时从 [llms.txt](../../llms.txt) 的活跃提案中移除。
4. 冻结后保留原文，归档文件仅修复相对链接，不再随实现更新。**RFC 编号永久不复用**：已撤回、被替代或大幅改写的提案编号也不回收；新设计另取下一个未用编号并引用被替代编号。历史版本的行为查阅对应 Git 标签和发布说明。
