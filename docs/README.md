# AgentHub 文档

> 何时读：按读者身份与任务快速定位 AgentHub 的权威文档时读；本文件只做索引，不重复陈述契约内容。

文档按 Diátaxis 意图分为五类：用户指南、核心概念、架构与安全契约、接口参考、演进与提案。**文档生命周期**：`user/`、`concepts/`、`architecture/`、`reference/`、`governance/` 是随主干代码同步维护的活文档；`rfcs/` 保存活跃提案，`rfcs/archive/` 保存已冻结的历史快照，`decisions.md` 以 ADR 编号记录取舍背景，两者不随实现改动。使用已发布安装包时，请对照对应 Git 标签查看同版本说明。

## 1. 用户指南（`user/`）

| 文档 | 用途 |
|---|---|
| [3 分钟上手](user/getting-started.md) | 下载或运行工作台、打开第一个目录、接入第一个 Agent 并发起任务 |
| [接入 Agent 与 Bot](user/agents-and-bots.md) | 内置运行器探测、模型与思考强度、自定义 ACP/CLI Agent、权限护栏与排队续聊 |
| [工作区与文件预览](user/workspaces-and-files.md) | 普通文件夹、多仓目录、Scratch 临时区、`@file` 引用与多格式产物预览 |
| [Git 工作树与交付](user/git-and-delivery.md) | 代码仓库的 `Local` / `Worktree` 切换、实时 Diff、`agenthub.json` 检查与分支交付 |
| [Skills、MCP 与会话记录](user/skills-and-mcp.md) | 放置与调用 `SKILL.md`、禁用 Skill、配置 `${ENV}` 出向 MCP Server 与能力矩阵、复制 Thread ID / Session ID 与导出线程记录 |

## 2. 核心概念（`concepts/`）

| 文档 | 用途 |
|---|---|
| [核心术语表](concepts/glossary.md) | `Environment`、`Project`、`Workspace`、`Thread`、`Turn（Run）`、`Attempt`、`Session Ref`、`Fork`、`Handoff`、`Delegation`、`Run Item`、`Interaction`、`Revision`、`Delivery`、`Harness`、`ProviderAdapter`、`Skill`、`MCP Server` 的唯一口径与用词规则 |

## 3. 架构与安全契约（`architecture/`、`governance/`）

| 文档 | 回答的问题 |
|---|---|
| [运行架构](architecture.md) | 系统分层、一次任务的执行流、模块所有权与编译期依赖边界 |
| [安全模型与信任边界](architecture/security.md) | 威胁模型、回环鉴权与 CSRF、T0/T1/T2 与 `RuntimeMode`、人类独占审批、密钥隔离、越界防护、只缩不扩 |
| [本地数据与崩溃恢复](architecture/storage.md) | SQLite v3 表结构、物理目录写锁、运行状态机与启动对账 |
| [工作区、文件预览与 Git 交付](architecture/delivery.md) | VCS 探测、文件索引与预览、附件隔离、自定义 Worktree、检查、`AHG1` 指纹与 Git 交付 |
| [浏览器与桌面宿主](architecture/desktop.md) | 双宿主差异、桌面 IPC 边界、UI 分层、扩展注册表、i18n、连接运行时与静态门禁 |
| [CI 与发布](architecture/deployment-and-ci.md) | 必需检查、版本号、原生打包与发布审批 |
| [验证映射](governance/verifier-map.md) | 规则与机器验证脚本、CI 工作流的对应关系 |

## 4. 接口与协议参考（`reference/`）

| 文档 | 用途 |
|---|---|
| [本机 HTTP 与 SSE API](reference/local-api.md) | 配对鉴权、REST 端点、队列、交互决定、文件与预览、技能列表、线程导出、交付回执、运行项与 SSE 游标补读 |
| [Harness Profile 与 ACP 接入](reference/harnesses.md) | Profile 配置格式、`ProviderAdapter` 模型发现、会话续接、T0/T1/T2 权限分级与 `RuntimeMode` |

## 5. 演进路线与提案

- [路线图](../ROADMAP.md) —— 当前阶段目标与跨设备、Agent IM 的未完成里程碑。
- [RFC 索引](rfcs/README.md) —— 活跃方向（RFC-005、RFC-008）、讨论稿（RFC-006）与归档于 `rfcs/archive/` 的已冻结历史设计快照（RFC-001–004、RFC-007）。
- [决策记录](decisions.md) —— 自 ADR-001 起的架构决策记录（ADR）及其背景。

贡献者与开发入口见[开发快速上手](developer-quickstart.md)（[English](developer-quickstart.en.md)）、[贡献指南](../CONTRIBUTING.md)、[仓库规则](../AGENTS.md)、[机器索引](../llms.txt)与[安全策略](../SECURITY.md)。
