# AgentHub 文档

> 何时读：按读者身份（终端用户、接口集成者或贡献者）快速定位 AgentHub 的权威文档时读。

本仓文档按四类读者意图组织：上手教程与任务指南、架构说明、接口参考、演进提案。主干文档反映当前代码行为；使用已发布安装包时，请对照对应 Git 标签查看同版本说明。

## 1. 用户指南（终端用户）

| 文档 | 内容 |
|---|---|
| [3 分钟上手](user/getting-started.md) | 下载或运行工作台、打开第一个目录、接入第一个 Agent 并发起任务 |
| [接入 Agent 与 Bot](user/agents-and-bots.md) | 内置运行器探测、模型与思考强度选择、自定义 ACP/CLI Agent、权限护栏与排队续聊 |
| [工作区与文件预览](user/workspaces-and-files.md) | 普通文件夹、多仓目录、Scratch 临时区、`@file` 引用与 PDF/Office/表格/图片预览 |
| [Git 工作树与交付](user/git-and-delivery.md) | 代码仓库专享的 `Local` / `Worktree` 切换、实时 Diff、`agenthub.json` 检查与分支交付 |

## 2. 源码开发与发布包

- [开发快速上手（中文）](developer-quickstart.md) · [Developer Quickstart (English)](developer-quickstart.en.md) —— 发行包校验、离线演示、源码构建与热重载。
- [GitHub Releases](https://github.com/TokenDanceLab/agenthub/releases) —— 各版本二进制制品、`SHA256SUMS` 与当版发布说明。

## 3. 系统架构与核心契约（贡献者）

从[运行架构](architecture.md)查看整体域模型与模块边界。下表文档随主干实现同步维护：

| 问题 | 权威文档 |
|---|---|
| SQLite v3 十三张表、物理写锁与崩溃对账怎样工作？ | [本地数据与崩溃恢复](architecture/storage.md) |
| 项目探测、自定义 Worktree、文件预览、检查与 Git 交付怎么实现？ | [工作区、检查与 Git 交付](architecture/delivery.md) |
| 桌面壳 IPC、界面分层、草稿恢复与 UI 静态门禁有哪些要求？ | [浏览器与桌面宿主](architecture/desktop.md) |
| CI 必需检查、版本号与发版流程如何运行？ | [CI 与发布](architecture/deployment-and-ci.md) |
| 校验脚本与 CI 检查如何一一对应？ | [验证映射](governance/verifier-map.md) |

## 4. 接口与协议参考（集成者）

| 文档 | 内容 |
|---|---|
| [本机 HTTP 与 SSE API](reference/local-api.md) | 配对鉴权、REST 端点、队列、文件搜索/预览、交付回执与 SSE 游标补读 |
| [Harness Profile 与 ACP 接入](reference/harnesses.md) | Profile 配置格式、ProviderAdapter 模型发现、会话续接与 `RuntimeMode` 权限分级 |

## 5. 演进路线与协作规范

- [路线图](../ROADMAP.md) —— 从个人多 Agent 工作台走向跨设备与 `@Agent` IM 的未完成里程碑。
- [RFC 索引](rfcs/README.md) —— 区分活跃提案（RFC-005、RFC-006）与已冻结的历史设计快照。
- [决策记录](decisions.md) —— 关键架构取舍及背景。
- [贡献指南](../CONTRIBUTING.md) · [仓库规则](../AGENTS.md) · [机器索引](../llms.txt) · [安全策略](../SECURITY.md)
