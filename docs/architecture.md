# AgentHub 运行架构

> 何时读：了解当前主干已实现代码的 `Environment → Project → Thread → Turn` 域模型、模块所有权与编译级依赖边界时读。

<a id="local-workbench"></a>
## 本地工作台

一个本地 Engine（即一个带持久身份的 `Environment`）管理本机的通用 `Project`、持久 `Thread` 和受监督执行记录。浏览器与桌面窗口共用同一份薄前端 `ui/`。两种宿主都能在本机独立运行，使用外部模型时由选定的运行器连接模型服务。

```text
Browser / MyGo UI   --> HTTP + SSE --+
CLI / scoped MCP    -----------------+--> EngineService
                                             |
                         +-------------------+------------------+
                         |                   |                  |
                   SQLite v3 + events   Git / FS + snapshots  Harness + processes
```

[engine/embedded](../engine/embedded/embedded.go) 负责组合各模块。启动时加载 Profile、锁定数据目录、恢复已授权项目与自定义工作树目录，完成启动对账后才开放回环服务。命令行 `serve` 和桌面宿主分别创建实例，同一数据目录只能由一个实例占用。

## 跟随一次任务

1. **打开项目。** 任意已授权目录（桌面端由系统目录选择器授权，浏览器由 `--allow` 授权）均可注册为 `Project`：单 Git 仓库、包含多个独立子仓的多仓目录、普通非 Git 文件夹或受管 `Scratch` 临时区。Git 能力由适配器动态探测。
2. **启动线程。** 在工作台直接输入指令创建 `Thread` 并按需选择运行模式（`local` 原地执行，或在有提交的 Git 仓库中选用 `worktree` 独立隔离）与自主度（`supervised` / `auto_edit` / `full_access`）。
3. **实时审阅与检查。** 引擎直接返回实时工作区 Diff（含未跟踪文件，多仓支持按子仓切换），并按需执行项目 `agenthub.json` 检查（需先由人类批准命令指纹）或内置模板。
4. **轻量交付。** Worktree 线程支持一键创建本地分支（`branch`）或应用回目标分支（`local_apply`），未显式传入修订时自动捕获当前不可变 AHG1 快照并记录交付意图与 Git 回执。

## 模块所有权与现行契约

| 要修改的行为 | 实现入口 | 随实现更新的文档 |
|---|---|---|
| 实体、状态、SQLite v3 持久化、启动恢复 | [domain](../engine/internal/domain)、[store](../engine/internal/store)、[reconcile](../engine/internal/reconcile) | [数据模型与崩溃恢复](architecture/storage.md) |
| 项目探测、自定义 Worktree、实时 Diff、检查和交付 | [app](../engine/internal/app)、[adapter/git](../engine/internal/adapter/git) | [工作区、检查与 Git 交付](architecture/delivery.md) |
| 页面连接、目录授权、原生逃生舱、演示与视图恢复 | [ui](../ui/src/lib/host.ts)、[shell](../shell/host.go) | [浏览器与桌面宿主](architecture/desktop.md) |
| 配对、请求字段、快照、流式输出和错误 | [server](../engine/internal/server)、[UI 客户端](../ui/src/lib/api.ts) | [本机 HTTP 与 SSE](reference/local-api.md) |
| 运行器配置、进程、RuntimeMode 权限和会话 | [harness](../engine/internal/harness)、[proc](../engine/internal/proc) | [Harness Profile 与 ACP](reference/harnesses.md) |
| 必需检查、版本与制品 | [工作流](../.github/workflows) | [CI 与发布](architecture/deployment-and-ci.md) |

`domain` 只依赖标准库。SQLite 驱动集中在 `store`，ACP SDK 集中在 `harness/acp`。HTTP 和 [MCP](../engine/internal/mcp/tools.go) 通过领域接口调用应用服务，不能直接操作存储或 Git。`agenthub mcp --thread <thread_id>` 绑定单个 Thread，仅提供 `get_thread_status`、`get_revision_diff`、`stage_revision`、`run_check`。授权与交付仍由用户控制。

[依赖检查](../engine/internal/architecture/architecture_test.go)约束模块边界。[验证映射](governance/verifier-map.md)列出各项检查的执行位置。要了解设计取舍，查阅[决策记录](decisions.md)。跨设备和团队协作的提案见 [RFC 索引](rfcs/README.md)。
