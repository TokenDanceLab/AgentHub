# AgentHub 文档

> 规则入口：[../AGENTS.md](../AGENTS.md)。[本地工作台](architecture.md#local-workbench)使用引擎 REST 和 SSE。[协作协议](../api/)用于 Hub 和 Edge。

## 文档地图

| 文档 | 回答什么 |
|---|---|
| [developer-quickstart.md](developer-quickstart.md) · [English](developer-quickstart.en.md) | 如何本地启动、打包纯 Go 桌面端、测试、排障与提交 |
| [architecture.md](architecture.md) | 本地工作台与多人协作两条运行路径的职责、数据和恢复方式 |
| [runtime-adapters.md](runtime-adapters.md) | ACP / Direct SDK 双接缝、Git Worktree 隔离、Run 生命周期与确定性审批 |
| [../ROADMAP.md](../ROADMAP.md) | 产品路线图与演进方向 |
| [architecture/auth-identity.md](architecture/auth-identity.md) | 登录、会话、设备凭据与安全不变量 |
| [architecture/deployment-and-ci.md](architecture/deployment-and-ci.md) | 端口、环境变量、自托管 Docker 与 CI 必过检查 |
| [decisions.md](decisions.md) | 当前仍约束实现的架构裁决（ADR） |
| [governance/verifier-map.md](governance/verifier-map.md) | 规则 → 机器验证脚本 → CI job 映射 |

## API 契约

| 内容 | 权威文件 |
|---|---|
| REST 路径与 schema | [`api/openapi.yaml`](../api/openapi.yaml) |
| WebSocket envelope 与事件族 | [`api/events.md`](../api/events.md) |
| Hub→Edge dispatch / admission / callback | [`api/dispatch.md`](../api/dispatch.md) |
| 命名、分页、错误、权限 | [`api/conventions.md`](../api/conventions.md) |

改动顺序：REST 先改 `api/openapi.yaml`；WS 事件先改源码 owner 再同步 `api/events.md`；跨 Hub→Edge 语义先改 `api/dispatch.md`。

## 变更与发布

| 需要 | 去看 |
|---|---|
| 分支、PR、worktree 纪律 | [../AGENTS.md](../AGENTS.md) |
| 贡献流程 | [../CONTRIBUTING.md](../CONTRIBUTING.md) |
| 安全策略与漏洞报告 | [../SECURITY.md](../SECURITY.md) |
| 历史版本 | Git 历史 · [../CHANGELOG.md](../CHANGELOG.md) · GitHub Releases |
