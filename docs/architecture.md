# AgentHub 运行架构

> 何时读：了解当前主干已实现代码的 `Environment → Project → Thread → Turn` 域模型、通用核心与按需领域能力分层、模块所有权与编译级依赖边界时读。

<a id="local-workbench"></a>
## 总体架构：通用核心 + 按需领域能力

一个 AgentHub Engine（对应带持久身份的 `Environment`）统一管理多种 Agent / Bot 运行器、通用 `Project` 目录、持久 `Thread` 对话、持久化追问队列与受监督执行记录。桌面窗口与浏览器共用同一份薄前端 `ui/`；单机工作台零云端依赖即可独立运行，同时以 `environment_id`、`epoch` 与单调 `events.seq` 为后续跨设备、多环境与团队 `@Agent` IM 预留清晰边界（见 [RFC-005](rfcs/005-remote-access-and-evolution.md)）。

```text
Browser / MyGo UI (ui/src/features + ui/src/runtime) --> HTTP + SSE + /v2/health --+
CLI / scoped MCP                                     ------------------------------+--> EngineService (internal/app + eventbus)
                                                                                           |
                                                        +----------------------------------+----------------------------------+
                                                        |                                  |                                  |
                                                  SQLite v3 + events            internal/workspace                 internal/harness + proc
                                                  (13 STRICT tables)            (PreviewRegistry + attachments)    (ProviderAdapter + Drivers)
                                                                                + optional internal/adapter/git
```

[engine/embedded](../engine/embedded/embedded.go) 负责组合各模块。启动时加载内置与自定义运行器配置、锁定数据目录、恢复已授权项目与自定义工作树目录，完成启动对账后才开放回环服务。命令行 `serve` 和桌面宿主分别创建实例，同一数据目录仅允许一个实例独占。

## 跟随一次任务

1. **打开任意工作区。** 任意已授权目录（桌面端由系统目录选择器授权，浏览器由 `--allow` 授权）均可注册为 `Project`：普通非 Git 文件夹、单 Git 仓库、多仓父目录或受管 `Scratch` 临时区。文件树搜索与多格式预览面向所有目录默认可用，Git 能力由适配器按目录状态动态探测解锁。
2. **驱动任意 Agent / Bot。** 在工作台直接输入指令创建 `Thread`，按需选择内置或自定义 ACP / CLI 运行器、模型、思考强度与自主度（`supervised` / `auto_edit` / `full_access`）。运行期间输入框保持可用，后续追问写入引擎持久化队列 `thread_queue`，当前轮次正常完成后自动派发。
3. **浏览产物与实时差异。** 所有目录均可在右侧 **Files** 面板浏览文件并预览 Markdown、代码、PDF、Office（`.docx`/`.xlsx`/`.pptx`）、CSV/TSV 与图片；Git 仓库额外提供实时工作区 **Changes** 差异视图（含未跟踪文件与词级行内对比）以及按需触发的 `agenthub.json` 自定义检查。
4. **受控收尾与交付。** Git Worktree 线程支持一键创建本地分支（`branch`）或应用回目标分支（`local_apply`），未显式传入修订时自动捕获不可变 `AHG1` 快照并记录交付意图与 Git 回执。

## 模块所有权与现行契约

| 要修改的行为 | 实现入口 | 随实现更新的文档 |
|---|---|---|
| 实体、状态、SQLite v3（13 表）持久化、队列与启动恢复 | [domain](../engine/internal/domain)、[store](../engine/internal/store)、[reconcile](../engine/internal/reconcile)、[eventbus](../engine/internal/eventbus) | [本地数据与崩溃恢复](architecture/storage.md) |
| 通用文件索引、可扩展 `PreviewRegistry`、隔离附件库、Git Worktree/Diff/交付 | [workspace](../engine/internal/workspace)、[app](../engine/internal/app)、[adapter/git](../engine/internal/adapter/git) | [工作区、文件预览与 Git 交付](architecture/delivery.md) |
| 多环境客户端运行时、连接监督、桌面宿主 IPC、薄状态存储与 UI 门禁 | [ui/src/runtime](../ui/src/runtime)、[ui/src/lib/host.ts](../ui/src/lib/host.ts)、[ui/src/state](../ui/src/state)、[shell/host.go](../shell/host.go) | [浏览器与桌面宿主](architecture/desktop.md) |
| 配对、健康探针、REST 端点、队列、文件/附件与 SSE 流 | [server](../engine/internal/server)、[ui/src/types/protocol.ts](../ui/src/types/protocol.ts) | [本机 HTTP 与 SSE API](reference/local-api.md) |
| 运行器配置、ProviderAdapter 模型发现、进程监督、RuntimeMode 权限与会话 | [harness](../engine/internal/harness)、[proc](../engine/internal/proc) | [Harness Profile 与 ACP 接入](reference/harnesses.md) |
| 必需检查、版本与制品 | [.github/workflows](../.github/workflows) | [CI 与发布](architecture/deployment-and-ci.md) |

`engine/internal/domain` 只依赖 Go 标准库。`engine/internal/app` 协议与适配器无关，禁止直接导入 `harness/acp`、`harness/cli` 或 `adapter/git`（统一由唯一组合根 [engine/embedded](../engine/embedded/embedded.go) 装配注入）。`engine/internal/workspace` 与 `engine/internal/adapter/git` 完全正交互不依赖；SQLite 驱动集中在 `engine/internal/store`，ACP SDK 集中在 `engine/internal/harness/acp`。HTTP 路由与 [MCP 工具](../engine/internal/mcp/tools.go)仅通过领域服务接口编排业务，不能直接操作存储或 Git。`agenthub mcp --thread <thread_id>` 绑定单个 Thread，仅提供 `get_thread_status`、`get_revision_diff`、`stage_revision`、`run_check`；授权与交付仍由人类控制。

[依赖检查](../engine/internal/architecture/architecture_test.go)在编译测试层守卫上述模块边界。[验证映射](governance/verifier-map.md)列出各项检查的执行位置。关键架构取舍记录在[决策记录](decisions.md)，跨设备与 `@Agent` IM 提案见 [RFC 索引](rfcs/README.md)。
