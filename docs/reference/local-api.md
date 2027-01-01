# 本机 HTTP 与 SSE API

> 何时读：调用、改动或联调回环鉴权、配对、REST 端点、实时 Diff、SSE 事件流或 Run 输出游标时读。

桌面和浏览器共用这套接口。以下路径相对当前引擎地址，JSON 字段使用蛇形命名。请求结构和返回字段可对照[路由](../../engine/internal/server/routes.go)、[服务与输入端口](../../engine/internal/domain/ports_service.go)和[实体类型](../../engine/internal/domain/models.go)。

## 连接与配对

引擎只监听 `127.0.0.1:<port>`，默认动态分配端口。`Host` 必须与监听地址完全一致。提供 `Origin` 时只接受单个同源值或宿主明确允许的来源。可信跨源页面使用 Bearer，不能依赖浏览器 Cookie。详见[请求边界](../../engine/internal/server/server.go)与[配对处理](../../engine/internal/server/auth.go)。

| 请求 | 条件与结果 |
|---|---|
| `POST /v2/pair-code` | 仅限有效的 `Authorization: Bearer <token>`。空正文或 `{}`。201 返回 `code`、`url`、`expires_at`（UTC）。每分钟最多签发 32 个，超限返回 409。 |
| `GET /auth/callback?code=…` | 单个一次性码，1 分钟有效。兑换后设置 `ah_session`（HttpOnly、SameSite=Strict、Path=/），302 到 `/`。HEAD 不消耗码。 |
| `POST /v2/pair` | 同源 Origin，正文 `{"code":"…"}`。兑换同一种码并设置 Cookie，200 返回 `{"ok":true}`。 |

常规请求用本次引擎的 Bearer 或浏览器会话。浏览器用 Cookie 执行 `POST` / `PATCH` / `DELETE` 时须带同源 Origin 和单个 `X-AgentHub-CSRF: 1`。引擎重启后重新配对。

GET 不带正文。JSON 正文最多 1 MiB，提交单个对象，拒绝未知字段和尾随内容。仅路径参数的动作接受空正文或 `{}`。正文若重复提供路径中的 ID，必须一致。

## 读取与环境设置

| 路径 | 说明 |
|---|---|
| `GET /v2/health` | 轻量级存活性与新鲜度探针，返回 `{"ok":true,"environment_id":"…","epoch":1,"seq":…}`，供前端连接监督器切回前台或网络恢复时探活。 |
| `GET /v2/snapshot` | 返回 `seq`、`environment`、`projects`、`threads`、`thread_summaries`、`harnesses`、`harness_installed`（无子进程 `PATH` 检测）、`harness_status`（按需探测缓存）和 `check_templates`。追加 `?thread_id=…` 获取 `selected`，未知线程返回 404。 |
| `PATCH /v2/environment/settings` | 更新本机默认设置（`default_env_mode`、`worktree_root`、`branch_prefix`、`default_runtime_mode`、`enabled_harnesses`、`custom_harnesses`），热重载自定义运行器，200 返回 `EnvironmentMeta`。 |
| `GET /v2/harnesses` | `{"harnesses":[…]}`，列出[运行器配置](harnesses.md)。 |
| `GET /v2/threads/{id}/diff` | 实时计算工作区 Diff（含未跟踪文件）。多仓项目支持 `?repo=<rel_path>`，分页支持 `?cursor=…`。200 返回 `LiveDiffResult`。 |
| `GET /v2/threads/{id}/files` | 列出并模糊筛选线程工作区内的相对文件路径（`?q=…&limit=…`，Git 仓库自动遵循 `.gitignore`），用于 `@file` 引用与工作区文件浏览器。 |
| `GET /v2/threads/{id}/file` | 读取并预览线程工作区内受 `pathguard` 保护的文件（`?path=…` 返回结构化 JSON 预览，支持 Markdown、交互式 HTML、代码、CSV/TSV、`.docx`/`.xlsx`/`.pptx`、PDF 与图片元信息；追加 `&raw=1` 或访问 `/v2/threads/{id}/files/raw?path=…` 以 `nosniff` + `sandbox` CSP 安全返回原始字节流；对 `.html`/`.htm` 追加 `&preview=html` 时下发 `sandbox allow-scripts` CSP 以在独立 opaque origin 沙箱内允许内联脚本与样式）。 |
| `POST /v2/threads/{id}/attachments` | 通过 `multipart/form-data`（字段名 `file`，单文件上限 16 MiB）上传图片或文件附件至引擎独立附件库 `<data_dir>/attachments/<scope_id>/`（不修改用户工作目录，运行轮次自动授予 T0 只读权限），201 返回 `WorkspaceAttachment`（含 `path` 与 `storage_name`）。 |
| `GET /v2/threads/{id}/attachments/{name}` | 以 `nosniff` + `sandbox` CSP 安全读取该会话已上传的附件原始字节流。 |
| `GET /v2/projects/{id}/files` | 列出并模糊筛选项目根目录内的相对文件路径（`?q=…&limit=…`），用于新建草稿线程时的 `@file` 引用。 |
| `GET /v2/projects/{id}/file` | 读取并预览项目根目录内的文件（契约同 `/v2/threads/{id}/file`）。 |
| `POST /v2/projects/{id}/attachments` | 上传新建草稿线程的附件至引擎独立附件库（契约同 `/v2/threads/{id}/attachments`）。 |
| `GET /v2/projects/{id}/attachments/{name}` | 安全读取该项目已上传的附件原始字节流。 |
| `GET /v2/revisions/{id}/diff` | 读取已冻结修订 Diff。可传 `content_digest` 核对身份，支持 `cursor` 翻页。 |
| `GET /v2/runs/{id}/output` | 返回单个 Run 的输出窗口（含 `content` 与结构化 `items`），支持 `cursor`。未知 Run 返回 404。 |
| `GET /v2/events` | `text/event-stream`。收到 `change` 后重新读取快照。 |

## 项目、线程与执行

下表中 `?` 表示可省略字段。

| 请求 | 输入 | 成功响应 |
|---|---|---|
| `POST /v2/harnesses/{id}/probe` | 空 | 200 `ProbeResult`（含 `auth_required`、`models`、`current_model`、`thought_levels`、`current_thought_level`） |
| `POST /v2/projects` | `workspace_root`、`name?`、`settings?`。任意已授权目录 | 201 `Project`（重复路径返回已有项目） |
| `PATCH /v2/projects/{id}` | `name?`、`pinned?`、`state?`、`settings?` | 200 `Project` |
| `DELETE /v2/projects/{id}` | 空 | 200 `{"ok":true}`（软归档，不删磁盘文件） |
| `POST /v2/projects/{id}/git-init` | 空，将普通文件夹初始化为 Git 仓库 | 200 `Project` |
| `POST /v2/projects/{id}/approve-command` | `command_parts`（推荐，字符串数组，与 `agenthub.json` 逐项 argv 一致）或 `command` / `command_text`（单字符串兼容），批准 `agenthub.json` 中的检查或 setup 命令 | 200 `Project` |
| `POST /v2/threads` | `project_id?`（空则自动使用 Scratch）、`title?`、`goal?`、`env_mode?`、`runtime_mode?`、`model?`、`reasoning_effort?`、`target_branch?`、`start_run?`、`harness_id?`、`instruction?` | 201 `{thread, run}` |
| `PATCH /v2/threads/{id}` | `title?`、`state?`、`runtime_mode?`、`model?`、`reasoning_effort?` | 200 `Thread` |
| `DELETE /v2/threads/{id}` | 可选 `?force=true`。脏 Worktree 默认返回 `409 WORKSPACE_DIRTY` | 200 `{"ok":true}` |
| `POST /v2/threads/{id}/runs` | `harness_id`、`instruction`、`model?`、`reasoning_effort?`、`resume_session?`、`runtime_mode?` | 202 `Run` |
| `POST /v2/threads/{id}/queue` | `harness_id`、`instruction`、`model?`、`reasoning_effort?`、`resume_session?`、`runtime_mode?` | 201 `QueuedTurn` |
| `PATCH /v2/threads/{id}/queue/{qid}` | `instruction?`、`harness_id?`、`model?`、`reasoning_effort?`、`runtime_mode?` | 200 `QueuedTurn` |
| `DELETE /v2/threads/{id}/queue/{qid}` | 空 | 200 `{"ok":true}` |
| `POST /v2/runs/{id}/cancel` | 空 | 202 `{"ok":true}` |
| `POST /v2/interactions/{id}/decide` | `run_id`、`decision`（`approved_once` / `approved_for_run` / `rejected` / `answered`）、`answer?` | 200 `{"ok":true}` |
| `POST /v2/threads/{id}/revisions` | 空，显式捕获不可变修订 | 201 `Revision` |
| `POST /v2/threads/{id}/sync-base` | 空，将 Worktree rebase 至本地目标分支最新提交 | 201 `Revision` |
| `POST /v2/checks` | `thread_id`、`check_name`、`revision_id?`、`expected_revision_digest?` | 202 `Check` |
| `POST /v2/decisions` | `thread_id`、`revision_id`、`expected_revision_digest`、`verdict`、`mode?`、`comment?`、`target_digest?` | 201 `Decision` |

新建线程并立即启动失败时，错误的 `details.created_thread_id` 指向已创建的线程，先打开它再重发消息，避免重复创建 Worktree。

<a id="delivery"></a>
## 交付与核验

`POST /v2/deliveries` 支持 `deliver` 与 `probe` 两种 `op`。Worktree 线程省略 `revision_id` 时自动捕获当前快照后交付：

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
2. `delta` 事件的 `seq` 在每个 Run 内递增。发现缺口或重连时用 `GET /v2/runs/{id}/output?cursor=<最后连续序号>` 补读运行中的任务。
3. Run 进入终态时，不带游标重读 `output`，以持久化窗口替换实时文本，确保不丢失尾帧。
4. [输出窗口](../../engine/internal/app/output.go)保留最近 256 KiB 有效 UTF-8 与运行中最近 1,024 帧边界。无游标或 `reset: true` 时替换窗口，否则追加。

## 错误处理

[错误响应](../../engine/internal/server/errors.go)包含 `code`、`message` 和可空 `details`。程序按 `code` 分支：400 检查输入，401 重新配对，403 核对来源/路径/CSRF，404 核对 ID，409 常见于 `THREAD_BUSY`、`WORKSPACE_DIRTY`、`STALE_REVISION`、`TARGET_MOVED`、`IDEMPOTENCY_KEY_CONFLICT`、`COMMAND_APPROVAL_REQUIRED`，413 为超限，422 常见于 `GIT_REQUIRED` 或不支持快照，429 表示 `RATE_LIMITED`，503 表示存储/运行器/需登录（`AUTH_REQUIRED`）/进程资源暂不可用。
