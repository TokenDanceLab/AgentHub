# 本机 HTTP 与 SSE API

> 何时读：调用、改动或联调回环鉴权、配对、REST 端点、实时 Diff、SSE 事件流、Run 输出游标或 CLI 子命令时读。

桌面端和浏览器共用这套接口。以下路径相对当前引擎地址，JSON 字段使用蛇形命名。请求结构和返回字段可对照[路由](../../engine/internal/server/routes.go)、[服务与输入端口](../../engine/internal/domain/ports_service.go)和[实体类型](../../engine/internal/domain/models.go)。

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
| `GET /api/v1/snapshot` | 返回 `seq`、`environment`、`projects`、`threads`、`thread_summaries`、`harnesses`、`harness_installed`（无子进程的可执行文件解析检查，含 `tokendance-code` 的官方安装目录与 sidecar）、`harness_status`（按需探测缓存）、`harness_commands`（按运行器 ID 存放的内存级 ACP 斜杠命令，见[输出项与运行器命令](#run-items)）和 `check_templates`。追加 `?thread_id=…` 获取 `selected`，未知线程返回 404。 |
| `GET /api/v1/search` | 跨未归档线程全文检索线程标题、Run 指令与已持久化的 `run_items` 消息，返回 `{"matches":[…]}`。参数 `q` 为 2–120 个 Unicode 字符（不足 2 字符直接返回空 `matches`）；可选 `project_id` 限定项目；可选 `limit`（默认 20，上限 50；非正数或非法值返回 400 `INVALID_REQUEST`）。结果按线程去重，命中片段经环境敏感词过滤器脱敏。 |
| `GET /api/v1/threads/{id}` | 返回单个线程的 `ThreadDetail`：`thread`、`active_session_ref`（可选，取该线程各 Run 中最近一个非空 `harness_session_ref`，无则省略）、`runs`、`queue?`、`review?`、`interactions`、`revisions`、`checks`、`decisions`、`deliveries`、`allowed_actions`、`blockers`。不返回全量快照；未知线程返回 404。 |
| `GET /api/v1/skills?project_id=…` | 返回 `{"skills":[…]}`，每项为 `SkillSummary`：`name`、`description`、`source`（`data` / `user` / `project`）、`path`、`content_hash`、`user_invocable`、`disabled`、`disabled_by?`（`environment` / `project` / `both`）、`approval_required`、`approved`。带 `project_id` 时合并环境级与项目级 `disabled_skills` 并额外扫描项目根；省略时只扫描数据目录与用户目录且仅应用环境级禁用；无结果为 `[]`；未知项目返回 404。发现顺序与批准规则见[Skills、MCP 与会话记录](../user/skills-and-mcp.md)和[Skill 发现与解析规则](#skill-discovery)。 |
| `GET /api/v1/threads/{id}/export` | 导出线程记录。`format` 省略默认 `md`，支持 `md` / `markdown` / `json`，其它值返回 400 `INVALID_REQUEST`；成功 200 返回正文，`Content-Type` 为 `text/markdown; charset=utf-8` 或 `application/json; charset=utf-8`，固定带 `X-Content-Type-Options: nosniff` 与 `Cache-Control: no-store`；追加 `&download=1` 时附加 `Content-Disposition: attachment; filename="agenthub-<slug>-<id8>.<ext>"`（文件名已清洗）。JSON 顶层为 `schema`（固定 `"agenthub.thread_export.v1"`）、`exported_at`、`thread`、`active_session_ref?` 与 `runs[]`（`run_id`、`attempt`、`kind`（`agent` / `check`）、`harness_id`、`model?`、`reasoning_effort?`、`state`、`instruction`、`created_at`、`started_at?`、`finished_at?`、`error_code?`、`error_message?`、`output_unavailable?`、`truncated?`、`items[]`）。导出只读取已落盘的已脱敏输出、Run 元数据与指令原文；不包含审批载荷与附件。尚未落盘的运行中输出或缺少输出记录的 Run 标记 `output_unavailable: true`（Markdown 显示 `_Output unavailable._`）。每个 Run 不输出 `runtime_mode`，因为引擎未持久化历史运行时的模式；`thread.runtime_mode` 是线程当前设置。未知线程返回 404。 |
| `PATCH /api/v1/environment/settings` | 部分更新本机默认设置（`default_env_mode`、`worktree_root`、`branch_prefix`、`default_runtime_mode`、`enabled_harnesses`、`custom_harnesses`、`mcp_servers`、`disabled_skills`），热重载自定义运行器，200 返回 `EnvironmentMeta`。省略的字段保留当前值；`mcp_servers` 与 `disabled_skills` 省略时保留原值、显式传 `[]` 清空。以当前已存设置为基准合并，读取当前设置失败时直接返回错误，不会用默认值覆盖。写入前校验 MCP 配置，`disabled_skills` 小写化、去空白并去重。 |
| `GET /api/v1/harnesses` | `{"harnesses":[…]}`，列出[运行器配置](harnesses.md)。 |
| `GET /api/v1/threads/{id}/transcript` | 按轮次分页读取线程完整持久历史（`?limit=20&before_attempt=0`，`limit` 上限 100），200 返回 `ThreadTranscript`（`total_runs`、`has_more`、`oldest_attempt`、`turns[]` 含各轮 `run` 与稳定排序的 `items`）。 |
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
| `GET /api/v1/events` | `text/event-stream`。支持 `?since=<seq>` 或 `Last-Event-ID` 补读遗漏事件；`change` 与 `reset` 帧附带 `id: <seq>`，超出回放窗口或游标超前时下发 `event: reset`。 |

## 项目、线程与执行

下表中 `?` 表示可省略字段。

| 请求 | 输入 | 成功响应 |
|---|---|---|
| `POST /api/v1/harnesses/{id}/probe` | 空 | 200 `ProbeResult`（含 `auth_required`、`models`、`current_model`、`thought_levels`、`current_thought_level`，以及 ACP 探测的 `mcp_stdio`、`mcp_http`、`mcp_sse`） |
| `POST /api/v1/harnesses/{id}/install` | 空。仅 `tokendance-code` 支持，其他 ID 返回 400 `INVALID_REQUEST`。显式触发一次官方安装包下载并校验安装到 `~/.tokendance/bin`，成功后广播 `harness.installed` | 200 `HarnessInstallResult`（`available`、`installed`、`version?`、`path?`、`reason?`）；无官方包时 `available:false` 且不报错，下载或校验失败返回 503 `HARNESS_UNAVAILABLE` |
| `POST /api/v1/projects` | `workspace_root`、`name?`、`settings?`（含 `mcp_servers?`、`disabled_skills?`、`approved_skills?`，MCP 与禁用列表的校验与规范化同环境设置）。任意已授权目录 | 201 `Project`（重复路径返回已有项目） |
| `PATCH /api/v1/projects/{id}` | `name?`、`pinned?`、`state?`、`settings?`（含 `default_env_mode?`、`worktree_root?`、`branch_prefix?`、`default_runtime_mode?`、`default_branch?`、`ignore_repositories?`、`mcp_servers?`、`disabled_skills?`、`approved_skills?`；省略的字段保留项目原值，`[]` 清空数组字段，`approved_skills` 传 `{}` 清空映射） | 200 `Project` |
| `DELETE /api/v1/projects/{id}` | 空 | 200 `{"ok":true}`（软归档，不删磁盘文件） |
| `POST /api/v1/projects/{id}/git-init` | 空，将普通文件夹初始化为 Git 仓库 | 200 `Project` |
| `POST /api/v1/projects/{id}/approve-command` | `command_parts`（推荐，字符串数组，与 `agenthub.json` 逐项 argv 一致）或 `command` / `command_text`（单字符串兼容），批准 `agenthub.json` 中的检查或 setup 命令 | 200 `Project` |
| `POST /api/v1/threads` | `project_id?`（空则自动使用 Scratch）、`title?`、`goal?`、`env_mode?`、`runtime_mode?`、`model?`、`reasoning_effort?`、`target_branch?`、`start_run?`、`harness_id?`、`instruction?` | 201 `{thread, run}` |
| `PATCH /api/v1/threads/{id}` | `title?`、`state?`、`runtime_mode?`、`model?`、`reasoning_effort?` | 200 `Thread` |
| `DELETE /api/v1/threads/{id}` | 可选 `?force=true`。脏 Worktree 默认返回 `409 WORKSPACE_DIRTY` | 200 `{"ok":true}` |
| `POST /api/v1/threads/{id}/runs` | `harness_id`、`instruction`、`model?`、`reasoning_effort?`、`resume_session?`（同一运行器优先原生续接；换运行器或分叉线程首轮自动注入有界脱敏 `<session_handoff>` / `<forked_context>`；传 `false` 清空上下文）、`runtime_mode?`、`context_refs?`（同项目线程/轮次引用，单轮最多注入 4 条有界脱敏上下文，跨项目返回 403）、`discard_unfinished_turn?`（布尔；放弃上一轮被中断且效果不确定的工具调用后继续，仅在运行器声明该能力且用户明确选择时使用） | 202 `Run` |
| `POST /api/v1/threads/{id}/fork` | `after_run_id?`（默认最新终态 Agent 轮次，在途返回 409）、`title?`、`env_mode?`、`target_branch?`、`model?`、`reasoning_effort?`、`runtime_mode?`；仅记录谱系不复制历史 Run | 201 `{"thread": Thread}` |
| `POST /api/v1/threads/{id}/merge-back` | `target_thread_id?`（默认 `parent_thread_id`，跨项目返回 403）、`run_id?`；提炼源线程精简脱敏结论返回可预填至目标线程的 `ContextRef` | 200 `MergeBackResult` |
| `POST /api/v1/threads/{id}/delegate` | `task`、`title?`、`harness_id?`、`model?`、`reasoning_effort?`、`isolation?`（`shared` / `worktree`）、`target_branch?`、`runtime_mode?`（只缩不扩，越权 403；深度 ≤ 2、活跃子任务 ≤ 8；子运行零父历史隔离）、`auto_wakeup?`（布尔，默认 `false`；为 `true` 时在该父线程挂载一次性自动唤醒，待全部已武装子任务收敛后仅触发一次，经 `SendToThread` 的 `auto` 模式回传汇总，并在父线程广播 `thread.delegation_settled`） | 201 `{"thread": Thread, "run": Run}` |
| `GET /api/v1/threads/{id}/children` | 空，列出直接委派子线程的 `work_state`（`working`/`waiting_interaction`/`result_available`/`failed`/`cancelled`/`idle`）、脱敏摘要与触碰文件 | 200 `{"children": DelegationSummary[]}` |
| `POST /api/v1/threads/{id}/children/rollup` | `child_thread_ids?`（缺省汇总该线程全部直接委派子线程）、`auto_deliver?`（`draft` / `queue` / `auto`，默认 `draft`） | 200 `{"parent_thread_id", "included_count", "pending_count", "summary", "context_refs", "delivery?", "run?", "queued?"}`；`summary` 经脱敏且有界（≤ 4,000 runes），`context_refs` 最多收录 4 条已完成子线程引用（`ContextRef`）；`draft` 仅返回汇总与引用、不启动或入队父线程轮次，`queue` / `auto` 沿用 `SendToThread` 投递语义，成功后返回 `delivery`（`started` / `queued`）及对应 `run?` / `queued?` |
| `POST /api/v1/threads/{id}/send` | `instruction`、`mode?`（`auto` 空闲直启/繁忙入队，或 `queue`）、`harness_id?`、`model?`、`reasoning_effort?`、`runtime_mode?`（只缩不扩）、`resume_session?`、`context_refs?` | 201 `SendToThreadResult` |
| `POST /api/v1/threads/{id}/cancel-tree` | 空，取消当前线程及全部活跃委派后代线程的在途 Run | 200 `{"cancelled_runs": number}` |
| `POST /api/v1/threads/{id}/queue` | `harness_id`、`instruction`、`model?`、`reasoning_effort?`、`resume_session?`、`runtime_mode?`、`context_refs?`（入队校验并随队列持久化至派发） | 201 `QueuedTurn` |
| `PATCH /api/v1/threads/{id}/queue/{qid}` | `instruction?`、`harness_id?`、`model?`、`reasoning_effort?`、`runtime_mode?`、`context_refs?`（省略保留、`[]` 清空、非空按同项目校验替换） | 200 `QueuedTurn` |
| `DELETE /api/v1/threads/{id}/queue/{qid}` | 空 | 200 `{"ok":true}` |
| `POST /api/v1/threads/{id}/queue/{qid}/dispatch` | 空，原子地移除排队项并启动运行 | 201 `Run`（线程忙碌 409 且保留原队列位置，排队项不存在 404） |
| `POST /api/v1/runs/{id}/cancel` | 空 | 202 `{"ok":true}` |
| `POST /api/v1/interactions/{id}/decide` | `run_id`、`decision`（`approved_once` / `approved_for_run` / `rejected` / `answered`）、`answer?`、`comment?`、`remember_for_project?` | 200 `{"ok":true}` |
| `POST /api/v1/threads/{id}/revisions` | 空，显式捕获不可变修订 | 201 `Revision` |
| `POST /api/v1/threads/{id}/sync-base` | 空，将 Worktree rebase 至本地目标分支最新提交 | 201 `Revision` |
| `POST /api/v1/checks` | `thread_id`、`check_name`、`revision_id?`、`expected_revision_digest?` | 202 `Check` |
| `POST /api/v1/decisions` | `thread_id`、`revision_id`、`expected_revision_digest`、`verdict`、`mode?`、`comment?`、`target_digest?` | 201 `Decision` |

新建线程并立即启动失败时，错误的 `details.created_thread_id` 指向已创建的线程，先打开它再重发消息，避免重复创建 Worktree。

<a id="skill-discovery"></a>
### Skill 发现与解析规则

- **发现根与优先级**：`<data_dir>/skills`（`data`）> `~/.agents/skills`（`user`）> `<workspace_root>/.agents/skills` 与 `<workspace_root>/.claude/skills`（`project`）。同名 Skill 以高优先级根为准，低优先级条目被遮蔽。
- **项目批准**：`source: "project"` 的 Skill 默认 `approval_required: true`、`approved: false`，不会进入 `$skill` 有效集合，也不遮挡其他来源的同名 Skill。批准记录保存在项目设置 `approved_skills` 映射中，键为小写 Skill 名称、值为 `SKILL.md` 的 `content_hash`（SHA-256，小写十六进制），例如 `{"approved_skills": {"release-notes": "<sha256>"}}`；内容变化后 `content_hash` 改变，旧批准失效。批准可通过 **Settings → Skills & MCP** 或 `PATCH /api/v1/projects/{id}` 的 `settings.approved_skills` 完成；撤销项目批准通过 `PATCH /api/v1/projects/{id}`（传 `{}` 清空或删去对应键）完成，`content_hash` 可从 `GET /api/v1/skills?project_id=<id>` 获取。
- **禁用来源**：`disabled` 为环境级与项目级 `disabled_skills` 的并集（小写化、去空白、去重）；`disabled_by` 标明禁用来源：`environment`、`project` 或 `both`。禁用只做减法，项目级不能重新启用环境级禁用项。
- **frontmatter 规则**：文件必须以 YAML frontmatter 开头；`name` 匹配 `^[a-z][a-z0-9-]{0,63}$` 且与目录名一致；`description` 必填且不超过 1,024 个字符；可选 `user-invocable: false`（也接受 `user_invocable` 或 `userInvocationOnly`）把它排除出 `$skill` 调用集合；`license`、`compatibility`、`metadata` 等其他键被忽略。支持受限 YAML 子集：普通或带引号标量、`|` / `>` 块标量与缩进续行。
- **上限与越界**：单个 `SKILL.md` 最多读取 64 KiB，每个发现根最多处理 200 个目录项。经符号链接或 `..` 逃出发现根的条目、非法 frontmatter、缺必填字段或名称与目录不符的条目会被跳过，不影响其他 Skill。
- **`$skill` 解析**：统一正则 `(?:^|\s)\$([a-z][a-z0-9-]{0,63})(?=\s|$|[,.;:!?])`。`$5`、`$10k`、`$100.00`、`$HOME`、`$UPPER`、`$under_score` 保持普通文本；按首次出现顺序去重，只在当前有效集合内解析。未知、已禁用、未批准或 `user-invocable: false` 的 token 保留为普通文本，不报错。
- **注入与预算**：未声明 `native_skills` 的 Profile 由引擎把命中 Skill 的正文拼成 `<agenthub-skills>` … `</agenthub-skills>` 上下文块，加到本轮指令之前；按 4 字节/token 估算，单技能上限 4,000 token、整轮上限 12,000 token，超出时按 Markdown 标题边界截断并标注 `[skill truncated to fit prompt budget]`，放不下的 Skill 以省略数量提示。注入块只进入本轮执行，不写入事件或输出。声明 `native_skills` 的 Profile 原样接收 `$skill` token，由运行器自行加载。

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

- 凭据字段（`env`、`headers` 与 `url`）只接受 `${ENV}` 引用，不接受明文凭据。含字面密钥或占位符越界的配置返回 422 `mcp_config_secret_literal`（例如 `Authorization: Bearer sk-…`、不含 `${ENV}` 的鉴权头、URL 内嵌凭据、敏感查询参数字面值、非法或未闭合占位符、`from` 不是 `env` 的引用）；`args` 仅做数量、长度与 NUL 校验，请勿将凭据写入 `args`。结构性错误返回 422 `mcp_config_invalid`（名称非法/保留、未知传输、缺少必填字段或混用互斥字段、URL 非绝对 `http(s)`、参数/头部数量或长度越界、控制字符等）。错误消息不会回显配置值。
- 环境设置与项目设置按 `name` 合并：项目同名定义整体替换环境定义；两层 `mcp_servers` 与 `disabled_skills` 在 PATCH 中省略保持原值、`[]` 清空。
- 保存时校验通过不代表本轮一定注入：Run 启动时缺失或为空的 `${ENV}` 变量会使整台 server 被跳过并产生 `notice`（`mcp_server_skipped_missing_env`），不会由保存接口返回 422。其他跳过提示包括 `mcp_server_skipped_invalid_config`、`mcp_server_skipped_invalid_env` 与 `mcp_transport_unsupported`，只报 server 名与原因。完整行为与能力矩阵见[Skills、MCP 与会话记录](../user/skills-and-mcp.md)。

<a id="worktree-setup"></a>
### `worktree_setup` 命令规则

`agenthub.json` 中的 `worktree_setup` 在已获批准后，于新 Worktree 线程的首个 Agent 轮次前执行一次：

- 由引号感知拆分器解析为 argv 直接交进程监督器，不经过 shell。
- 拒绝空命令、未闭合引号、超过 4,096 字节或 64 个参数，以及 `\0`、`\r`、`\n`、`|`、`&`、`;`、`<`、`>`、`$`、反引号与括号等 shell 元字符。
- 最长运行 5 分钟；过程与结果以 `notice` 运行项显示。同一线程成功后不再重复；非法或失败时在 Agent 启动前以 `WORKTREE_SETUP_FAILED` 结束该 Run，并在错误信息中附带退出码/信号/超时与尾部输出。

### 交互决定语义

- `comment` 仅在 `decision` 为 `rejected` 时生效。去除首尾空白后非空时写入决定载荷的 `comment`，并在落盘决定前向该线程队列追加一条以该 `comment` 为指令的后续轮次：沿用该 Run 的 `harness_id`、`model`、`reasoning_effort` 与线程当前 `runtime_mode`，仅当该 Run 绑定了可续接会话时设置 `resume_session`。决定失败会回滚已入队的队列项；空白 `comment` 不写入载荷也不排队。
- `remember_for_project: true` 只能配合 `approved_once` 或 `approved_for_run`，且仅适用于 T1 命令类权限请求（`scope_key` 以 `command:` 开头并带非空精确命令哈希）。决定成功后把该命令的精确哈希与文本写入项目的 `project_command_approvals`；同一项目后续遇到哈希完全一致的命令自动放行且不再生成交互，任一参数变化都会重新询问。与 `rejected` 组合或用于非 T1 请求返回 400 `INVALID_REQUEST`。`answer` 仅用于 `answered`。

<a id="run-items"></a>
### 输出项与运行器命令

`GET /api/v1/runs/{id}/output` 与 `delta` 事件中的 `items` 除 `reasoning`、`tool`、`message` 外，还包含以下结构化类型（均经输出脱敏，不混入 `content` 文本）：

- `plan`：`item_id` 为 `plan`（带 ACP 计划 ID 时为 `plan:<id>`），`plan_entries` 列出 `content`、`priority?`、`status`；同一 ID 的后续更新原地覆盖，最多保留 64 项，每项正文截断至 2,048 字符，空计划忽略。
- `usage`：`item_id` 为 `usage`，`usage` 给出最新上下文窗口 `used` / `size` 及可选 `cost_amount` / `cost_currency`（货币代码截断至 8 字符，负值归零，全零报告忽略）；后续用量报告原地覆盖。
- `notice`：引擎生成的提示项，`item_id` 为 `notice:<n>`，正文在 `text`，用于 Worktree 初始化进度、MCP 跳过原因与 Skills 提示等。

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

[事件流](../../engine/internal/server/sse.go)先发送 `: connected`，默认每 15 秒发送 `: keepalive`。业务帧以 `event: change`、`event: delta` 或 `event: reset` 标识，`data` 为含 `kind`、`event_type` 和可选 `seq`、`thread_id`、`run_id`、`summary` 的 JSON 对象。`change` 与 `reset` 帧在 `seq > 0` 时附带 `id: <seq>`（供浏览器 `EventSource` 自动记录 `Last-Event-ID`）；`delta` 帧不写 `id:`，其 `seq` 仅在单个 Run 内递增。带 `auto_wakeup: true` 委派的全部已武装子任务收敛且自动唤醒完成投递后，引擎在父线程广播 `change` 事件 `thread.delegation_settled`（`thread_id` 为父线程 ID），客户端收到后刷新父线程的委派条与详情。

- **游标回放与 `reset`**：连接时优先读取查询参数 `?since=<seq>`（非负十进制整数，非法或负值在写出 SSE 响应头前返回 400 `INVALID_REQUEST`），否则回退读取请求头 `Last-Event-ID`（格式非法时忽略并视为 `0`）。当 `since > 0` 时，服务端先建立实时订阅再查询持久事件表，按 `seq` 升序回放遗漏的 `change` 事件并对重叠的实时 `change` 去重；最多回放 200 条。若 `since` 高于当前最新持久 `seq`（例如数据库重建）或遗漏事件超过 200 条，服务端下发 `event: reset`（`seq` 为当前最新持久序号，`summary` 为 `"cursor_ahead"` 或 `"replay_window_exceeded"`），随后继续推送新事件。

1. 建立订阅后读取快照，收到 `change` 或 `reset` 后刷新受影响状态（`reset` 或 `events.overflow` 需回退全量读取 `/api/v1/snapshot`），丢弃旧选择的迟到响应。快照 `seq` 是持久事件水位，不能充当输出游标。
2. `delta` 事件的 `seq` 在每个 Run 内递增。发现缺口或重连时用 `GET /api/v1/runs/{id}/output?cursor=<最后连续序号>` 补读运行中的任务。
3. Run 进入终态时，不带游标重读 `output`，以持久化窗口替换实时文本，确保不丢失尾帧。
4. [输出窗口](../../engine/internal/app/output.go)保留最近 256 KiB 有效 UTF-8 与运行中最近 1,024 帧边界。无游标或 `reset: true` 时替换窗口，否则追加。

<a id="cli"></a>
## CLI 子命令

桌面壳或 `agenthub serve --data-dir <dir> --allow <folder>` 启动后会在数据目录写入 `runtime.json`，同一数据目录上的 `agenthub` 子命令（默认 `--data-dir`，可显式指定）即可脚本化驱动主循环。`agenthub mcp --thread <id> --collab` 启动面向线程协作的精简 6 工具 stdio MCP 服务（`list_agents`、`delegate_task`、`task_status`、`task_cancel`、`thread_read`、`thread_send`，不含审批、交付或设置写权限）。`agenthub run <dir>` 登记的目录必须在引擎授权范围内：启动时用 `--allow <folder>` 放行（可重复多次），或先在 AgentHub Desktop 中打开过一次该目录，否则引擎返回 `PATH_DENIED`。

| 命令 | 用途 |
|---|---|
| `agenthub run <dir> "<prompt>"` 或 `run --project <id> "<prompt>"` | 登记目录（或复用已有项目）并启动新线程；支持 `--harness`、`--model`、`--effort`、`--title`、`--env-mode`、`--runtime-mode`、`--wait`、`--json`。未指定 `--harness` 时取首个已安装运行器。 |
| `agenthub thread list [--json]` | 按 `ID` / `STATE` / `PROJECT` / `TITLE` / `UPDATED` 列出线程；`--json` 返回原始快照。 |
| `agenthub thread show <id> [--json]` | 查看线程摘要、最新 Run、待处理交互与变更文件数；`--json` 输出完整 `ThreadDetail`。 |
| `agenthub thread send <id> "<message>" [--wait]` | 启动续聊；线程正忙（`THREAD_BUSY`）时自动入队。默认沿用最近一次 Agent 运行器。 |
| `agenthub thread cancel <id>` | 取消该线程当前活动的 Agent Run。 |
| `agenthub thread approve <interaction-id> --run <run-id> [--allow\|--allow-run\|--deny]` | 处理挂起的权限交互；`--allow-run` 仅用于 T1，`--comment <text>` 随决定发送（`--deny` 时作为转向反馈入队），`--answer <text>` 作为 `answer` 字段透传（供澄清应答使用），`--remember-project` 仅配合批准记住这条精确 T1 命令。 |

`--wait` 持续输出助手文本，并按最终状态返回退出码：`0` 表示 Run 完成，`1` 表示失败/取消/中断或调用错误，`2` 表示 Run 停在 `waiting_interaction`（stderr 会列出交互 ID 与 `thread approve` 命令）或命令行用法错误。追加 `--json` 时输出 `{thread_id, run_id, state, output, error_code?, error_message?, interactions?}`。

外部 Agent 可通过受限 stdio MCP 读写同一线程的审阅面：`agenthub mcp --thread <thread-id> [--data-dir <dir>]` 只暴露 `get_thread_status`、`get_revision_diff`、`stage_revision`、`run_check` 四个工具，不提供审批、权限裁决或交付。把这台服务器注册到外部 Agent（未装入 `PATH` 时把 `agenthub` 换成可执行文件绝对路径）：

```bash
claude mcp add agenthub -- agenthub mcp --thread <thread-id> --data-dir <dir>
codex mcp add agenthub -- agenthub mcp --thread <thread-id> --data-dir <dir>
```

## 错误处理

[错误响应](../../engine/internal/server/errors.go)包含 `code`、`message` 和可空 `details`。程序按 `code` 分支：400 检查输入，401 重新配对，403 核对来源/路径/CSRF，404 核对 ID，409 常见于 `THREAD_BUSY`、`WORKSPACE_DIRTY`、`STALE_REVISION`、`TARGET_MOVED`、`IDEMPOTENCY_KEY_CONFLICT`、`INTERACTION_CLOSED`、`COMMAND_APPROVAL_REQUIRED`，413 为超限，422 常见于 `GIT_REQUIRED`、不支持快照、`mcp_config_invalid`、`mcp_config_secret_literal`，429 表示 `RATE_LIMITED`，503 表示存储/运行器/需登录（`AUTH_REQUIRED`）/进程资源暂不可用。导出接口的 `format` 非 `md` / `markdown` / `json` 时返回 400 `INVALID_REQUEST`。Run 异步失败时以 `error_code` 记录原因，例如 `WORKTREE_SETUP_FAILED`（未批准的 `worktree_setup` 不会执行，已批准命令失败或非法时在首个 Agent 轮次前终止并可在修复后重试）、`HARNESS_UNFINISHED_TURN`（上一轮被中断且留有效果不确定的工具调用，需用户确认放弃后重试）。
