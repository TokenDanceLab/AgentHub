# 本机 HTTP 与 SSE API

> 何时读：调用、改动或联调回环鉴权、配对、REST 端点、实时 Diff、SSE 事件流或 Run 输出游标时读。

桌面和浏览器共用这套接口。以下路径相对当前引擎地址，JSON 字段使用蛇形命名。请求结构和返回字段可对照[路由](../../engine/internal/server/routes.go)、[服务与输入端口](../../engine/internal/domain/ports_service.go)和[实体类型](../../engine/internal/domain/models.go)。

## 连接与配对

引擎只监听 `127.0.0.1:<port>`，默认动态分配端口。`Host` 必须与监听地址完全一致。提供 `Origin` 时只接受单个同源值或宿主明确允许的来源。可信跨源页面使用 Bearer，不能依赖浏览器 Cookie。详见[请求边界](../../engine/internal/server/server.go)与[配对处理](../../engine/internal/server/auth.go)。

| 请求 | 条件与结果 |
|---|---|
| `POST /api/v1/pair-code` | 仅限有效的 `Authorization: Bearer <token>`。空正文或 `{}`。201 返回 `code`、`url`、`expires_at`（UTC）。每分钟最多签发 32 个，超限返回 409。 |
| `GET /auth/callback?code=…` | 单个一次性码，1 分钟有效。兑换后设置 `ah_session`（HttpOnly、SameSite=Strict、Path=/），302 到 `/`。HEAD 不消耗码。 |
| `POST /api/v1/pair` | 同源 Origin，正文 `{"code":"…"}`。兑换同一种码并设置 Cookie，200 返回 `{"ok":true}`。 |

常规请求用本次引擎的 Bearer 或浏览器会话。浏览器用 Cookie 执行 `POST` / `PATCH` / `DELETE` 时须带同源 Origin 和单个 `X-AgentHub-CSRF: 1`。

浏览器会话由 `ah_session` Cookie 承载（HttpOnly、SameSite=Strict、Path=/，30 天 TTL）。非演示引擎在 `<data_dir>/session.key` 原子创建并复用 32 字节随机 HMAC-SHA256 密钥（`0600`；文件已存在但长度不符时拒绝启动）。Cookie 载荷含过期时间、绑定当前 `environment_id` 的环境标签与截断 HMAC-SHA256 签名：同一数据目录重启引擎后已配对浏览器继续有效；更换 `environment_id`、删除或轮换 `session.key` 后旧 Cookie 一律返回 401。演示模式使用进程内临时密钥，重启或跨实例即失效。Bearer 令牌每次引擎启动重新生成。

GET 不带正文。JSON 正文最多 1 MiB，提交单个对象，拒绝未知字段和尾随内容。仅路径参数的动作接受空正文或 `{}`。正文若重复提供路径中的 ID，必须一致。

<a id="skills-and-export"></a>
## 读取与环境设置

| 路径 | 说明 |
|---|---|
| `GET /api/v1/health` | 轻量级存活性与新鲜度探针，返回 `{"ok":true,"environment_id":"…","epoch":1,"seq":…}`，供前端连接监督器切回前台或网络恢复时探活。 |
| `GET /api/v1/snapshot` | 返回 `seq`、`environment`、`projects`、`threads`、`thread_summaries`、`harnesses`、`harness_installed`（无子进程 `PATH` 检测）、`harness_status`（按需探测缓存）、`harness_commands`（按运行器 ID 存放的内存级 ACP 斜杠命令，见[输出项与运行器命令](#run-items)）和 `check_templates`。追加 `?thread_id=…` 获取 `selected`，未知线程返回 404。 |
| `GET /api/v1/threads/{id}` | 返回单个线程的 `ThreadDetail`：`thread`、`active_session_ref`（可选，取该线程各 Run 中最近一个非空 `harness_session_ref`，无则省略）、`runs`、`queue?`、`review?`、`interactions`、`revisions`、`checks`、`decisions`、`deliveries`、`allowed_actions`、`blockers`。不返回全量快照；未知线程返回 404。 |
| `GET /api/v1/skills?project_id=…` | 返回 `{"skills":[…]}`，每项为 `SkillSummary`：`name`、`description`、`source`（`project` / `data` / `user`）、`path`、`user_invocable`、`disabled`。带 `project_id` 时合并环境级与项目级 `disabled_skills` 并额外扫描项目根；省略时只扫描数据目录与用户目录且仅应用环境级禁用；无结果为 `[]`；未知项目返回 404。发现顺序与禁用规则见[Skills、MCP 与会话记录](../user/skills-and-mcp.md)。 |
| `GET /api/v1/threads/{id}/export` | 导出线程记录。`format` 省略默认 `md`，支持 `md` / `markdown` / `json`，其它值返回 400 `INVALID_REQUEST`；成功 200 返回正文，`Content-Type` 为 `text/markdown; charset=utf-8` 或 `application/json; charset=utf-8`，固定带 `X-Content-Type-Options: nosniff` 与 `Cache-Control: no-store`；追加 `&download=1` 时附加 `Content-Disposition: attachment; filename="agenthub-<slug>-<id8>.<ext>"`（文件名已清洗）。JSON 顶层为 `schema`（固定 `"agenthub.thread_export.v1"`）、`exported_at`、`thread`、`active_session_ref?` 与 `runs[]`（`run_id`、`attempt`、`harness_id`、`model?`、`reasoning_effort?`、`runtime_mode`、`state`、`instruction`、`created_at`、`started_at?`、`finished_at?`、`error_code?`、`error_message?`、`truncated?`、`items[]`）。只包含已脱敏落盘内容，不导出审批载荷与附件；未知线程返回 404。 |
| `PATCH /api/v1/environment/settings` | 更新本机默认设置（`default_env_mode`、`worktree_root`、`branch_prefix`、`default_runtime_mode`、`enabled_harnesses`、`custom_harnesses`、`mcp_servers`、`disabled_skills`），热重载自定义运行器，200 返回 `EnvironmentMeta`。`mcp_servers` 与 `disabled_skills` 省略时保留原值、显式传 `[]` 清空；写入前校验 MCP 配置，`disabled_skills` 小写化、去空白并去重。 |
| `GET /api/v1/harnesses` | `{"harnesses":[…]}`，列出[运行器配置](harnesses.md)。 |
| `GET /api/v1/threads/{id}/diff` | 实时计算工作区 Diff（含未跟踪文件）。多仓项目支持 `?repo=<rel_path>`，分页支持 `?cursor=…`。200 返回 `LiveDiffResult`。 |
| `GET /api/v1/threads/{id}/files` | 列出并模糊筛选线程工作区内的相对文件路径（`?q=…&limit=…`，Git 仓库自动遵循 `.gitignore`），用于 `@file` 引用与工作区文件浏览器。 |
| `GET /api/v1/threads/{id}/file` | 读取并预览线程工作区内受 `pathguard` 保护的文件（`?path=…` 返回结构化 JSON 预览，支持 Markdown、交互式 HTML、代码、CSV/TSV、`.docx`/`.xlsx`/`.pptx`、PDF 与图片元信息；追加 `&raw=1` 或访问 `/api/v1/{threads,projects}/{id}/files/raw?path=…` 以 `nosniff` + `sandbox` CSP 安全返回原始字节流；对 `.html`/`.htm` 追加 `&preview=html` 时下发 `sandbox allow-scripts` CSP 以在独立 opaque origin 沙箱内允许内联脚本与样式）。原始字节流追加 `&download=1` 时附加 `Content-Disposition: attachment; filename="<文件名>"`（文件名仅保留 basename，引号、反斜杠、斜杠与控制字符替换为 `_`，空值或 `.`/`..` 回退为 `download`），同时保持 `nosniff`、`sandbox` CSP 与 `no-store`；该参数仅在 `download=1` 精确匹配且未命中 `preview=html` 时生效，HTML 预览优先。 |
| `POST /api/v1/threads/{id}/attachments` | 通过 `multipart/form-data`（字段名 `file`，单文件上限 16 MiB）上传图片或文件附件至引擎独立附件库 `<data_dir>/attachments/<scope_id>/`（不修改用户工作目录，运行轮次自动授予 T0 只读权限），201 返回 `WorkspaceAttachment`（含 `path` 与 `storage_name`）。 |
| `GET /api/v1/threads/{id}/attachments/{name}` | 以 `nosniff` + `sandbox` CSP 安全读取该会话已上传的附件原始字节流。 |
| `GET /api/v1/projects/{id}/files` | 列出并模糊筛选项目根目录内的相对文件路径（`?q=…&limit=…`），用于新建草稿线程时的 `@file` 引用。 |
| `GET /api/v1/projects/{id}/file` | 读取并预览项目根目录内的文件（契约同 `/api/v1/threads/{id}/file`）。 |
| `POST /api/v1/projects/{id}/attachments` | 上传新建草稿线程的附件至引擎独立附件库（契约同 `/api/v1/threads/{id}/attachments`）。 |
| `GET /api/v1/projects/{id}/attachments/{name}` | 安全读取该项目已上传的附件原始字节流。 |
| `GET /api/v1/revisions/{id}/diff` | 读取已冻结修订 Diff。可传 `content_digest` 核对身份，支持 `cursor` 翻页。 |
| `GET /api/v1/runs/{id}/output` | 返回单个 Run 的输出窗口（含 `content` 与结构化 `items`），支持 `cursor`。未知 Run 返回 404。 |
| `GET /api/v1/events` | `text/event-stream`。收到 `change` 后重新读取快照。 |

## 项目、线程与执行

下表中 `?` 表示可省略字段。

| 请求 | 输入 | 成功响应 |
|---|---|---|
| `POST /api/v1/harnesses/{id}/probe` | 空 | 200 `ProbeResult`（含 `auth_required`、`models`、`current_model`、`thought_levels`、`current_thought_level`，以及 ACP 探测的 `mcp_stdio`、`mcp_http`、`mcp_sse`） |
| `POST /api/v1/projects` | `workspace_root`、`name?`、`settings?`（含 `mcp_servers?`、`disabled_skills?`，校验与规范化同环境设置）。任意已授权目录 | 201 `Project`（重复路径返回已有项目） |
| `PATCH /api/v1/projects/{id}` | `name?`、`pinned?`、`state?`、`settings?`（含 `mcp_servers?`、`disabled_skills?`；省略的数组字段保留原值，`[]` 清空） | 200 `Project` |
| `DELETE /api/v1/projects/{id}` | 空 | 200 `{"ok":true}`（软归档，不删磁盘文件） |
| `POST /api/v1/projects/{id}/git-init` | 空，将普通文件夹初始化为 Git 仓库 | 200 `Project` |
| `POST /api/v1/projects/{id}/approve-command` | `command_parts`（推荐，字符串数组，与 `agenthub.json` 逐项 argv 一致）或 `command` / `command_text`（单字符串兼容），批准 `agenthub.json` 中的检查或 setup 命令 | 200 `Project` |
| `POST /api/v1/threads` | `project_id?`（空则自动使用 Scratch）、`title?`、`goal?`、`env_mode?`、`runtime_mode?`、`model?`、`reasoning_effort?`、`target_branch?`、`start_run?`、`harness_id?`、`instruction?` | 201 `{thread, run}` |
| `PATCH /api/v1/threads/{id}` | `title?`、`state?`、`runtime_mode?`、`model?`、`reasoning_effort?` | 200 `Thread` |
| `DELETE /api/v1/threads/{id}` | 可选 `?force=true`。脏 Worktree 默认返回 `409 WORKSPACE_DIRTY` | 200 `{"ok":true}` |
| `POST /api/v1/threads/{id}/runs` | `harness_id`、`instruction`、`model?`、`reasoning_effort?`、`resume_session?`、`runtime_mode?` | 202 `Run` |
| `POST /api/v1/threads/{id}/queue` | `harness_id`、`instruction`、`model?`、`reasoning_effort?`、`resume_session?`、`runtime_mode?` | 201 `QueuedTurn` |
| `PATCH /api/v1/threads/{id}/queue/{qid}` | `instruction?`、`harness_id?`、`model?`、`reasoning_effort?`、`runtime_mode?` | 200 `QueuedTurn` |
| `DELETE /api/v1/threads/{id}/queue/{qid}` | 空 | 200 `{"ok":true}` |
| `POST /api/v1/runs/{id}/cancel` | 空 | 202 `{"ok":true}` |
| `POST /api/v1/interactions/{id}/decide` | `run_id`、`decision`（`approved_once` / `approved_for_run` / `rejected` / `answered`）、`answer?`、`comment?`、`remember_for_project?` | 200 `{"ok":true}` |
| `POST /api/v1/threads/{id}/revisions` | 空，显式捕获不可变修订 | 201 `Revision` |
| `POST /api/v1/threads/{id}/sync-base` | 空，将 Worktree rebase 至本地目标分支最新提交 | 201 `Revision` |
| `POST /api/v1/checks` | `thread_id`、`check_name`、`revision_id?`、`expected_revision_digest?` | 202 `Check` |
| `POST /api/v1/decisions` | `thread_id`、`revision_id`、`expected_revision_digest`、`verdict`、`mode?`、`comment?`、`target_digest?` | 201 `Decision` |

新建线程并立即启动失败时，错误的 `details.created_thread_id` 指向已创建的线程，先打开它再重发消息，避免重复创建 Worktree。

<a id="mcp-config"></a>
### 出向 MCP 配置对象与错误

环境设置与项目设置的 `mcp_servers` 数组元素为 `MCPServerConfig`：

| 字段 | 约定 |
|---|---|
| `name` | 必填，匹配 `^[a-z][a-z0-9_-]*$` 且 ≤48 字符；`agenthub`、`agenthub-collab`、`agenthub_collab` 为保留名。 |
| `transport` | `stdio` 或 `http`。 |
| `command`、`args`、`env` | 仅 `stdio`。`command` 必填（≤1,024 字符，无控制字符）；`args` 最多 64 项、每项 ≤4,096 字节且不含 NUL；`env` 元素为 `{"name":"[A-Z_][A-Z0-9_]*","from":"env"}`，表示从宿主环境取值。 |
| `url`、`headers` | 仅 `http`。`url` 必填（≤2,048 字符、绝对 `http(s)` URL、不得内嵌用户凭据），可含 `${ENV}` 占位符；`headers` 元素为 `{"name":…,"from":"env","template":"Bearer ${ENV}"}`，`from` 必须为 `env`，模板 ≤1,024 字符且至少引用一个 `${ENV}`。 |
| `enabled` | 可选布尔；显式 `false` 可在该层禁用 server。项目层同名项整体覆盖环境层，因此项目传 `enabled: false` 可关闭环境级配置。 |

- 持久化配置只接受 `${ENV}` 引用，不接受明文凭据。含字面密钥或占位符越界的配置返回 422 `mcp_config_secret_literal`（例如 `Authorization: Bearer sk-…`、不含 `${ENV}` 的鉴权头、URL 内嵌凭据、敏感查询参数字面值、非法或未闭合占位符、`from` 不是 `env` 的引用）；结构性错误返回 422 `mcp_config_invalid`（名称非法/保留、未知传输、缺少必填字段或混用互斥字段、URL 非绝对 `http(s)`、参数/头部数量或长度越界、控制字符等）。错误消息不会回显配置值。
- 环境设置与项目设置按 `name` 合并：项目同名定义整体替换环境定义；两层 `mcp_servers` 与 `disabled_skills` 在 PATCH 中省略保持原值、`[]` 清空。
- 保存时校验通过不代表本轮一定注入：Run 启动时缺失或为空的 `${ENV}` 变量会使整台 server 被跳过并产生 `notice`（`mcp_server_skipped_missing_env`），不会由保存接口返回 422。完整行为与能力矩阵见[Skills、MCP 与会话记录](../user/skills-and-mcp.md)。

### 交互决定语义

- `comment` 仅在 `decision` 为 `rejected` 时生效。去除首尾空白后非空时写入决定载荷的 `comment`，并在落盘决定前向该线程队列追加一条以该 `comment` 为指令的后续轮次：沿用该 Run 的 `harness_id`、`model`、`reasoning_effort` 与线程当前 `runtime_mode`，仅当该 Run 绑定了可续接会话时设置 `resume_session`。决定失败会回滚已入队的队列项；空白 `comment` 不写入载荷也不排队。
- `remember_for_project: true` 只能配合 `approved_once` 或 `approved_for_run`，且仅适用于 T1 命令类权限请求（`scope_key` 以 `command:` 开头并带非空精确命令哈希）。决定成功后把该命令的精确哈希与文本写入项目的 `project_command_approvals`；同一项目后续遇到哈希完全一致的命令自动放行且不再生成交互，任一参数变化都会重新询问。与 `rejected` 组合或用于非 T1 请求返回 400 `INVALID_REQUEST`。`answer` 仅用于 `answered`。

<a id="run-items"></a>
### 输出项与运行器命令

`GET /api/v1/runs/{id}/output` 与 `delta` 事件中的 `items` 除 `reasoning`、`tool`、`message` 外，还包含以下结构化类型（均经输出脱敏，不混入 `content` 文本）：

- `plan`：`item_id` 为 `plan`（带 ACP 计划 ID 时为 `plan:<id>`），`plan_entries` 列出 `content`、`priority?`、`status`；同一 ID 的后续更新原地覆盖，最多保留 64 项，每项正文截断至 2,048 字符，空计划忽略。
- `usage`：`item_id` 为 `usage`，`usage` 给出最新上下文窗口 `used` / `size` 及可选 `cost_amount` / `cost_currency`（货币代码截断至 8 字符，负值归零，全零报告忽略）；后续用量报告原地覆盖。
- `notice`：引擎生成的提示项，`item_id` 为 `notice:<n>`，正文在 `text`，用于 Worktree 初始化进度与失败原因等。

`EngineSnapshot.harness_commands` 按运行器 ID 提供 ACP 会话经 `AvailableCommandsUpdate` 声明的临时斜杠命令（`AgentCommand`：`name`、`description?`、`input_hint?`），去除前导 `/`、按名称去重并截断至 128 条，内容同样经过脱敏。它们只存在于引擎进程内存，不写入数据库或 Run 输出；收到空列表时清除，运行器配置被移除时回收，更新时广播 `change` 事件 `harness.commands_updated`。

<a id="delivery"></a>
## 交付与核验

`POST /api/v1/deliveries` 支持 `deliver` 与 `probe` 两种 `op`。Worktree 线程省略 `revision_id` 时自动捕获当前快照后交付：

```json
{
  "op": "deliver",
  "thread_id": "<thread_id>",
  "mode": "branch",
  "idempotency_key": "<unique-request-id>"
}
```

- `deliver` 返回 202 `Delivery`。`mode` 默认 `branch`，可选 `local_apply` 或自定义 `delivery_branch`。复用同一 `idempotency_key` 时严格校验绑定字段，冲突返回 `409 IDEMPOTENCY_KEY_CONFLICT`。
- `{"op":"probe","delivery_id":"<delivery_id>"}` 返回 200 `Delivery`，对 `committing` / `uncertain` 只读核实 Git 状态。
- 依据 `state` 判断结果，`committed` 的 `receipt_json` 包含 `commit_oid`、`tree_oid`、`target_ref`、`target_head_before` 等核验回执。

## SSE 与输出补读

[事件流](../../engine/internal/server/sse.go)先发送 `: connected`，默认每 15 秒发送 `: keepalive`。业务帧以 `event: change` 或 `event: delta` 标识，`data` 为含 `kind`、`event_type` 和可选 `thread_id`、`run_id` 的 JSON 对象。订阅队列满时可能丢帧，没有基于 `Last-Event-ID` 的历史回放。

1. 建立订阅后读取快照，收到 `change` 或重连时刷新，丢弃旧选择的迟到响应。快照 `seq` 是持久事件水位，不能充当输出游标。
2. `delta` 事件的 `seq` 在每个 Run 内递增。发现缺口或重连时用 `GET /api/v1/runs/{id}/output?cursor=<最后连续序号>` 补读运行中的任务。
3. Run 进入终态时，不带游标重读 `output`，以持久化窗口替换实时文本，确保不丢失尾帧。
4. [输出窗口](../../engine/internal/app/output.go)保留最近 256 KiB 有效 UTF-8 与运行中最近 1,024 帧边界。无游标或 `reset: true` 时替换窗口，否则追加。

## 错误处理

[错误响应](../../engine/internal/server/errors.go)包含 `code`、`message` 和可空 `details`。程序按 `code` 分支：400 检查输入，401 重新配对，403 核对来源/路径/CSRF，404 核对 ID，409 常见于 `THREAD_BUSY`、`WORKSPACE_DIRTY`、`STALE_REVISION`、`TARGET_MOVED`、`IDEMPOTENCY_KEY_CONFLICT`、`INTERACTION_CLOSED`、`COMMAND_APPROVAL_REQUIRED`，413 为超限，422 常见于 `GIT_REQUIRED`、不支持快照、`mcp_config_invalid`、`mcp_config_secret_literal`，429 表示 `RATE_LIMITED`，503 表示存储/运行器/需登录（`AUTH_REQUIRED`）/进程资源暂不可用。导出接口的 `format` 非 `md` / `markdown` / `json` 时返回 400 `INVALID_REQUEST`。Run 异步失败时以 `error_code` 记录原因，例如 `WORKTREE_SETUP_FAILED`（未批准的 `worktree_setup` 不会执行，已批准命令失败或非法时在首个 Agent 轮次前终止并可在修复后重试）。
