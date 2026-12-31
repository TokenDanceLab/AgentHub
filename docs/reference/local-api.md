# 本机 HTTP 与 SSE API

> 何时读：调用、改动或联调回环鉴权、配对、REST 端点、SSE 事件流或 Run 输出游标时读。

桌面和浏览器共用这套接口。以下路径相对当前引擎地址，JSON 字段使用蛇形命名。请求结构和返回字段可对照[路由](../../engine/internal/server/routes.go)、[输入与快照类型](../../engine/internal/domain/m1_ports.go)和[实体类型](../../engine/internal/domain/models.go)。

## 连接与配对

引擎只监听 `127.0.0.1:<port>`，默认动态分配端口。`Host` 必须与监听地址完全一致。提供 `Origin` 时只接受单个同源值或宿主明确允许的来源。可信跨源页面使用 Bearer，不能依赖浏览器 Cookie。详见[请求边界](../../engine/internal/server/server.go)与[配对处理](../../engine/internal/server/auth.go)。

| 请求 | 条件与结果 |
|---|---|
| `POST /v2/pair-code` | 仅限有效的 `Authorization: Bearer <token>`。空正文或 `{}`。201 返回 `code`、`url`、`expires_at`（UTC）。每分钟最多签发 32 个，已兑换的仍计数，超限返回 409。 |
| `GET /auth/callback?code=…` | 单个一次性码，1 分钟有效。兑换后设置 `ah_session`（HttpOnly、SameSite=Strict、Path=/），302 到 `/`。HEAD 不消耗码。 |
| `POST /v2/pair` | 同源 Origin，正文 `{"code":"…"}`。兑换同一种码并设置 Cookie，200 返回 `{"ok":true}`。 |

常规请求用本次引擎的 Bearer 或浏览器会话。浏览器用 Cookie 写入时须带同源 Origin 和单个 `X-AgentHub-CSRF: 1`。引擎重启后重新配对。不要记录登录 URL、凭据或含私有数据的响应。

GET 不带正文。POST 使用 `application/json`，最多 1 MiB，提交单个对象，拒绝未知字段和尾随内容。仅路径参数的动作接受空正文或 `{}`。正文若也提供路径中的 Work 或 Interaction ID，必须一致。

## 读取

| GET 路径 | 返回 200 的内容 |
|---|---|
| `/v2/snapshot` | `seq`、`repos`、`works`、可选的 `work_summaries`、`harnesses` 和 `check_templates`。追加 `?work_id=…` 获取 `selected`，未知 Work 返回 404。 |
| `/v2/harnesses` | `{"harnesses":[…]}`，列出[运行器配置](harnesses.md)。有配置不保证本机已安装。 |
| `/v2/revisions/{id}/diff` | 可传 `content_digest` 以核对身份，`work_id` 由修订归属确定。`files` 每页至多 32 项，按返回的 `next_cursor` 传 `cursor` 翻页。差异比较基线和冻结的工作树内容。单文件补丁上限 128 KiB，注意 `binary` 和 `truncated`。 |
| `/v2/runs/{id}/output` | 返回单个 Run 的输出窗口，支持 `cursor`。未知 Run 返回 404。游标语义见下文。 |
| `/v2/events` | `text/event-stream`。收到状态通知后重新读取快照。 |

`selected` 包含 `work`、`runs`、待决 `interactions`、`revisions` 和 `deliveries`。`checks` 及有效 `decisions` 属于最新修订。有修订时才提供 `review`，用 `revision_id` 关联，读取 `checks_passed`、`rerun_checks` 和可选的 `approved_mode`。`allowed_actions` 与 `blockers` 用于界面提示，写入时引擎重新验证。

## 启动、捕获和审阅

下表中 `?` 表示可省略的字段，实际 JSON 键不含问号。审阅请求共用 `work_id`、`revision_id` 和 `expected_revision_digest` 三项身份字段。最后一项直接取所审修订的完整 `content_digest`。

| POST 路径 | 输入 | 成功响应 |
|---|---|---|
| `/v2/harnesses/{id}/probe` | 空 | 200 ProbeResult，查看 `available` 和续接能力 |
| `/v2/repos` | `root_path`、`default_branch?`。必须是已授权的 Git 根目录 | 201 Repo，重复登记返回已有 Repo |
| `/v2/works` | `repo_id`、`title`、`goal?`、`target_branch?`、`start_run?`。立即运行时需 `harness_id` | 201 `{work, run}`，未启动时 `run` 为 null |
| `/v2/works/{id}/runs` | `harness_id`、`instruction`、`resume_session?` | 202 Run |
| `/v2/runs/{id}/cancel` | 空 | 202 `{"ok":true}`，等待快照确认资源释放 |
| `/v2/interactions/{id}/decide` | `run_id`、`decision`。权限请求接受 `approved_once`、`rejected`，T1 还可选 `approved_for_run` | 200 `{"ok":true}` |
| `/v2/works/{id}/revisions` | 空，捕获工作树 | 201 Revision，内容相同可沿用候选 |
| `/v2/works/{id}/sync-base` | 空，同步本地目标基线后捕获 | 201 Revision |
| `/v2/checks` | 三项身份字段、`check_name`（取自 `check_templates`） | 202 Check，等待检查终态 |
| `/v2/decisions` | 三项身份字段、`verdict`（`accept` 或 `reject`）、`mode?`、`comment?`、`target_digest?`。若传目标指纹须与目标及模式匹配 | 201 Decision |

新建 Work 后启动失败时，错误的 `details.created_work_id` 指向已创建的任务。先打开它，再单独启动 Run，避免重复创建工作树。

<a id="delivery"></a>
## 交付与核验

`POST /v2/deliveries` 要求显式 `op`。先按[交付条件](../architecture/delivery.md)核对当前批准。以下示例中的占位符取自快照和批准响应，幂等键由调用方为这一次交付生成并保存。

```json
{
  "op": "deliver",
  "work_id": "<work_id>",
  "revision_id": "<revision_id>",
  "expected_revision_digest": "<content_digest>",
  "mode": "branch",
  "decision_id": "<decision_id>",
  "idempotency_key": "<unique-request-id>"
}
```

- `deliver` 返回 202 Delivery。`mode` 默认 `branch`，可另给 `delivery_branch`。`local_apply` 需要对应模式的批准。省略幂等键时由引擎生成，响应丢失后客户端将无法用自选键匹配原请求。复用已登记的键时，引擎核对工作项、修订及内容指纹、决定、模式和分支模式下的新分支名。匹配时返回原记录，包括已失败的记录。冲突时返回 `409 IDEMPOTENCY_KEY_CONFLICT`。
- `{"op":"probe","delivery_id":"<delivery_id>"}` 返回 200 Delivery。只对 `committing`、`uncertain` 重新观察 Git，其他状态直接返回记录。
- 依据 `state` 判断结果。`committed` 的 `receipt_json` 是 JSON 字符串，解码后含 `commit_oid`、`tree_oid`、`target_ref`、`target_head_before`，分支模式另有 `delivery_branch` 与 `push_hint`。仅凭 HTTP 202 不能确认交付成功。

## SSE 与输出补读

[事件流](../../engine/internal/server/sse.go)先发送 `: connected`，默认每 15 秒发送 `: keepalive`。两者都是注释帧。业务帧以 `event: change` 或 `event: delta` 标识，`data` 是含 `kind`、`event_type` 和可选 `work_id`、`run_id` 的 JSON 对象。订阅队列满时可能丢帧，没有基于 `Last-Event-ID` 的历史回放。

建议客户端分别同步任务状态和 Agent 输出。

1. 建立订阅后读取快照，收到 `change` 或重连时刷新，丢弃属于旧选择的迟到响应。即使连接一直正常，最后一条 `change` 也可能丢失。持续展示任务状态的客户端应定期主动刷新快照。快照 `seq` 是持久事件水位，不能充当输出游标。
2. `delta` 事件的 `delta` 字段携带增量文本，`seq` 在每个 Run 内递增。按 `run_id` 保存最后连续显示的序号，丢弃重复帧。发现缺口或重连时，用 `GET /v2/runs/{id}/output?cursor=<最后连续序号>` 补读仍在运行的任务。没有游标时省略该参数。游标为非负十进制整数字符串，超前或格式错误返回 400。
3. 快照不含输出正文。发现 Run 进入终态时，即使序号一直连续，也应不带游标重读 `output`，以持久化窗口替换实时文本。这样能恢复丢失的最后一帧。忽略此后才到达的旧增量和补读响应。
4. [输出窗口](../../engine/internal/app/output.go)最多保留最近 256 KiB 有效 UTF-8 和运行中最近 1,024 帧的边界。无游标或 `reset: true` 时用 `content` 替换整个窗口，否则追加。边界被淘汰或终态需补读旧帧时会触发替换。用返回的 `next_cursor` 继续，无帧时可省略。
5. `truncated: true` 表示开头已被截去。`unavailable: true` 表示没有可用输出记录，常见于旧数据或异常中断。空输出也可以是正常结果。

## 错误处理

[错误响应](../../engine/internal/server/errors.go)包含 `code`、`message` 和可空的 `details`。程序按 `code` 分支。400 检查输入，401 重新配对，403 核对来源、授权路径及 CSRF，404 核对实体 ID。409 常见于 `WORK_BUSY`、`STALE_REVISION`、`CHECKS_REQUIRED`、`APPROVAL_REQUIRED` 或目标已移动，刷新快照后再决定操作。413 表示请求或快照超限，422 表示目标或内容不受支持，503 表示存储、运行器或进程资源不可用。未分类的内部错误返回 500。写请求结果不明时先核实已保存状态。
