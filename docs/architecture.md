# AgentHub 运行架构

> 何时读：了解当前主干已实现代码的模块所有权与编译级依赖边界时读；已拍板的下一阶段 `Project / Thread` 通用 ADE 重构设计见 [RFC-007](rfcs/007-project-thread-ade-model.md)。

<a id="local-workbench"></a>
## 本地工作台

一个 Engine 管理本机的仓库、工作树和执行记录。浏览器与桌面窗口共用同一份 UI。两种宿主都能在本机独立运行，使用外部模型时由选定的运行器连接模型服务。

```text
Browser / MyGo UI   --> HTTP + SSE --+
CLI / scoped MCP    -----------------+--> EngineService
                                             |
                         +-------------------+------------------+
                         |                   |                  |
                   SQLite + events    Git + snapshots    Harness + processes
```

[engine/embedded](../engine/embedded/embedded.go) 负责组合各模块。启动时加载 Profile、锁定数据目录、建立 Git 路径授权范围，完成启动对账后才开放回环服务。命令行 `serve` 和桌面宿主分别创建实例，同一数据目录只能由一个实例占用。

## 跟随一次任务

1. **选择仓库。** 浏览器从启动时允许的路径登记仓库，桌面端使用系统目录选择器。新建 Work 时从目标分支的基线提交创建独立工作树。一个仓库可以并行处理多个 Work。
2. **执行。** Work 可以有多轮 Run。引擎启动受监督的运行器进程，处理授权并推送输出。也可以在工作树内手动编辑，随后主动捕获。
3. **审阅。** Revision 标识一次冻结的内容。工作台展示差异、检查和决定。引擎在每个写入边界重新验证证据。切换任务或断线后，客户端从快照恢复当前视图。
4. **交付。** 引擎先记录意图，再按批准的模式更新本地 Git 引用，最后核实并保存回执。一次交付对应一份修订，工作项可以继续使用。

## 模块所有权与现行契约

| 要修改的行为 | 实现入口 | 随实现更新的文档 |
|---|---|---|
| 实体、状态、持久化、启动恢复 | [domain](../engine/internal/domain)、[store](../engine/internal/store)、[reconcile](../engine/internal/reconcile) | [数据模型与崩溃恢复](architecture/storage.md) |
| 工作树、指纹、检查、审批和交付 | [app](../engine/internal/app)、[adapter/git](../engine/internal/adapter/git) | [修订与 Git 交付](architecture/delivery.md) |
| 页面连接、目录授权、演示和视图恢复 | [ui](../ui/src/lib/host.ts)、[shell](../shell/host.go) | [浏览器与桌面宿主](architecture/desktop.md) |
| 配对、请求字段、快照、流式输出和错误 | [server](../engine/internal/server)、[UI 客户端](../ui/src/lib/api.ts) | [本机 HTTP 与 SSE](reference/local-api.md) |
| 运行器配置、进程、权限和会话 | [harness](../engine/internal/harness)、[proc](../engine/internal/proc) | [Harness Profile 与 ACP](reference/harnesses.md) |
| 必需检查、版本与制品 | [工作流](../.github/workflows) | [CI 与发布](architecture/deployment-and-ci.md) |

`domain` 只依赖标准库。SQLite 驱动集中在 `store`，ACP SDK 集中在 `harness/acp`。HTTP 和 [MCP](../engine/internal/mcp/tools.go) 通过领域接口调用应用服务，不能直接操作存储或 Git。`agenthub mcp --work <work_id>` 绑定一个 Work，仅提供 `get_work_status`、`get_revision_diff`、`stage_revision`、`run_check`。授权、批准与交付仍由用户控制。

[依赖检查](../engine/internal/architecture/architecture_test.go)约束模块边界。[验证映射](governance/verifier-map.md)列出各项检查的执行位置。要了解设计取舍，查阅[决策记录](decisions.md)。跨设备和团队协作的提案见 [RFC 索引](rfcs/README.md)。
