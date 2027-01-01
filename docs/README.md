# AgentHub 文档

> 按读者任务快速定位 AgentHub 的文档。本页只做索引，具体契约见各文档。

## 第一次使用

- [3 分钟上手](user/getting-started.md)：启动工作台、打开第一个目录、接入一个 Agent 并发起任务。
- [接入 Agent 与 Bot](user/agents-and-bots.md)：启用内置运行器、选择模型与思考强度、添加自定义 ACP/CLI Agent 与设定自主权限。
- [工作区与文件预览](user/workspaces-and-files.md)：普通文件夹、多仓目录、Scratch、`@file` 引用、附件与多格式预览。
- [Git 工作树与交付](user/git-and-delivery.md)：`Local` / `Worktree`、实时 Diff、`agenthub.json` 检查与分支交付。
- [Skills、MCP 与会话记录](user/skills-and-mcp.md)：编写和调用 `SKILL.md`、仓库 Skill 批准、配置出向 MCP Server、复制 ID 与导出线程记录。
- [核心术语表](concepts/glossary.md)：`Environment`、`Project`、`Thread`、`Turn`、`Run`、`Session Ref`、`Harness`、`Agent` 等术语的统一定义，以及 RFC-008 提案术语。

## 接入运行器与接口

- [Harness Profile 与 ACP 接入](reference/harnesses.md)：Profile 配置格式、`ProviderAdapter` 模型发现、会话续接、权限分级与 `RuntimeMode`。
- [本机 HTTP 与 SSE API](reference/local-api.md)：配对鉴权、REST 端点、队列、交互决定、文件与预览、Skills、MCP 配置、导出、交付回执、SSE 与 CLI 子命令。

## 架构与贡献

- [产品与设计准则](concepts/product-principles.md)：产品定位、底层严谨与表层零阻力、注意力预算、克制排版与演进原则。
- [运行架构](architecture.md)：系统分层、一次任务的执行流、模块归属与编译期依赖约束。
- [安全模型与信任边界](architecture/security.md)：本机鉴权、权限分级、审批与交付边界、密钥隔离、路径防护与已知限制。
- [本地数据与崩溃恢复](architecture/storage.md)：SQLite v4 表结构、完整 `run_items` 历史与 v3 升级、物理目录写锁、运行状态机与重启对账。
- [工作区、文件预览与 Git 交付](architecture/delivery.md)：VCS 探测、文件索引与预览、附件、自定义 Worktree、检查、`AHG1` 指纹与 Git 交付。
- [浏览器与桌面宿主](architecture/desktop.md)：双宿主差异、桌面 IPC 边界、UI 扩展点、连接恢复、国际化与分层约束。
- [CI 与发布](architecture/deployment-and-ci.md)：必需检查、版本号、原生打包与发布审批。
- [验证映射](governance/verifier-map.md)：规则与验证脚本、CI 工作流的对应关系。
- [开发快速上手](developer-quickstart.md)（[English](developer-quickstart.en.md)）· [贡献指南](../CONTRIBUTING.md) · [仓库规则](../AGENTS.md) · [机器索引](../llms.txt) · [安全策略](../SECURITY.md)

## 路线与提案

- [路线图](../ROADMAP.md)：当前阶段目标与后续里程碑。
- [RFC 索引](rfcs/README.md)：活跃提案、已冻结历史快照与 RFC 生命周期。
- [决策记录](decisions.md)：架构决策（ADR）的背景与后果。
