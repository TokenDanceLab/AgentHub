# Skills、MCP 与会话记录

> 何时读：在工作区放置或调用 `SKILL.md`、禁用 Skill、配置出向 MCP Server、或在 Overview 复制 Thread ID / Session ID 与导出线程记录时读；协议字段见[本机 HTTP 与 SSE API](../reference/local-api.md)，运行器能力位见 [Harness Profile 与 ACP 接入](../reference/harnesses.md)。

AgentHub 通过开放 `SKILL.md` 目录把可复用的任务指引带进对话，通过 `${ENV}` 引用的出向 MCP 配置把外部工具接入运行器会话，并把每条线程的指令与输出脱敏后完整保存在本机，供随时导出。这三者都不会放宽权限：Skill 只是不可信上下文，MCP 配置不携带明文密钥，导出只读取已落盘的脱敏内容。

## 放置与发现 Skill

AgentHub 只读扫描以下发现根，按优先级从高到低排列：

| 优先级 | 发现根 | `source` | 典型用途 |
|---|---|---|---|
| 1 | `<workspace_root>/.agents/skills/<name>/SKILL.md` | `project` | 项目内公开约定 |
| 2 | `<workspace_root>/.claude/skills/<name>/SKILL.md` | `project` | 项目内 Claude 约定 |
| 3 | `<data_dir>/skills/<name>/SKILL.md` | `data` | 本机数据目录 |
| 4 | `~/.agents/skills/<name>/SKILL.md` | `user` | 当前系统用户 |

- 同名 Skill 以先出现的根为准，低优先级条目被遮蔽并记入扫描诊断，不进入有效列表。
- 每个 Skill 是包含 `SKILL.md` 的目录。文件必须以下图样式的 YAML frontmatter 开头：`name` 为小写 slug（`^[a-z][a-z0-9-]{0,63}$`）且必须与目录名一致，`description` 必填且不超过 1,024 个字符；可选 `user-invocable: false`（也接受 `user_invocable` 或 `userInvocationOnly`）把它从 `$skill` 调用集合中排除。`license`、`compatibility`、`metadata` 等其它键会被忽略。frontmatter 支持受限 YAML 子集：普通或带引号标量、`|` / `>` 块标量与缩进续行。
- 单个 `SKILL.md` 最多读取 64 KiB，每个发现根最多处理 200 个目录项。frontmatter 非法、缺少必填字段、名称与目录不符、超过上限或经符号链接越出发现根的条目会被跳过并记录诊断，不影响其它 Skill。
- Skill 文件只读加载，永不执行其中的命令或脚本，也不会新增工具或提升权限；正文始终按不可信任务指引对待。

```markdown
---
name: release-notes
description: 汇总本轮变更并生成发布说明草稿
---

# 发布说明

按仓库约定整理变更清单与升级说明。
```

## 用 `$skill` 调用

在发给 Agent 的指令中用 `$<name>` 显式点名技能，解析规则与输入框一致：

- `$` 必须位于行首或空白之后，后接小写字母开头的名称（`[a-z0-9-]`，最长 64 字符），并以结尾、空白或 `, . ; : ! ?` 结束。
- 货币与变量片段不会被误判：`$5`、`$10k`、`$100.00`、`$HOME`、`$UPPER`、`$under_score` 都保持普通文本；`$go-test`、`$release-notes` 正常识别。
- 按首次出现顺序去重解析，只在当前有效集合内查找。未知、已禁用或 `user-invocable: false` 的 token 不生效，原文保留为普通文本，不报错。

实际生效方式取决于运行器 Profile 的 `native_skills` 能力位：

- **未声明 `native_skills`（当前内置运行器的默认路径）**：引擎把命中的未禁用技能正文拼成一段明确标注为不可信参考材料、且不能改变权限/审批/工具/运行模式的上下文块，包裹在 `<agenthub-skills>` … `</agenthub-skills>` 中，加到本轮指令之前。预算按 4 字节/token 估算：单技能上限 4,000 token，整轮上限 12,000 token；超出时优先按 Markdown 标题边界截断并标注 `[skill truncated to fit prompt budget]`，放不下的技能以省略数量提示。注入块只进入本轮执行，不额外写入事件或输出；正文里要求的任何命令仍按 T0 / T1 / T2 规则审批。
- **声明 `native_skills` 的自定义 Profile**：引擎不注入也不改写指令，`$skill` token 原样交给运行器，由运行器自行发现和加载。

## 禁用 Skill（只减不加）

有效禁用集合是**环境级**与**项目级** `disabled_skills` 的并集（写入时小写化、去空白并去重），只做减法，任何更窄范围都不能重新启用：

- 环境级 `disabled_skills` 对所有项目生效；
- 项目级 `disabled_skills` 只影响该项目，并叠加在环境级之上。

在工作台 **Settings → Skills & MCP** 中可直接开关环境级 Skill 与配置 `${ENV}` 出向 MCP Server；也可以通过设置接口同时维护环境级与项目级覆盖：环境级用 `PATCH /api/v1/environment/settings`，项目级用 `PATCH /api/v1/projects/{id}` 的 `settings`（新建项目时在 `POST /api/v1/projects` 的 `settings` 中传入）。`disabled_skills` 省略时保留原值，显式传 `[]` 清空：

```json
{
  "disabled_skills": ["release-notes", "dangerous-deploy"]
}
```

- 禁用不会删除磁盘上的 Skill；`GET /api/v1/skills?project_id=<id>` 仍会列出它并标记 `"disabled": true`，但 `$skill` 调用直接忽略它。
- 省略 `project_id` 时只扫描数据目录与用户目录，且只应用环境级禁用。列表字段与错误码见[本机 HTTP 与 SSE API](../reference/local-api.md#skills-and-export)。

## 配置出向 MCP Server

引擎只会把**已配置且本轮可解析**的外部 MCP Server 注入声明了 MCP 能力的运行器会话，不按运行器名字分支，也不通过提示词伪装 MCP。配置位于两处：

- 环境级：`PATCH /api/v1/environment/settings` 的 `mcp_servers` 数组；
- 项目级：`POST /api/v1/projects` 或 `PATCH /api/v1/projects/{id}` 的 `settings.mcp_servers` 数组。

两层按 `name` 合并：项目级同名定义**整体替换**环境级定义（包括用 `enabled: false` 关闭环境级 server）；未提供字段保持原值，`[]` 清空。`name` 必须匹配 `^[a-z][a-z0-9_-]*$` 且不超过 48 字符；`agenthub`、`agenthub-collab`、`agenthub_collab` 为保留名。支持 `stdio` 与 `http` 两种传输：

```json
[
  {
    "name": "github",
    "transport": "stdio",
    "command": "npx",
    "args": ["-y", "@modelcontextprotocol/server-github"],
    "env": [{ "name": "GITHUB_TOKEN", "from": "env" }]
  },
  {
    "name": "internal-docs",
    "transport": "http",
    "url": "https://mcp.example.com/mcp",
    "headers": [
      { "name": "Authorization", "from": "env", "template": "Bearer ${DOCS_API_TOKEN}" }
    ]
  }
]
```

### 只允许 `${ENV}` 引用

- 持久化配置里不得出现明文密钥。stdio 的 `env` 只能写成 `{"name":"VAR","from":"env"}`；HTTP 的 `headers` 必须 `from: "env"` 且 `template` 至少包含一个 `${ENV_NAME}`；URL 也可以使用 `${ENV_NAME}`，但 `https://user:pass@host` 这类内嵌凭据会被拒绝。
- 占位符变量名必须匹配 `^[A-Z_][A-Z0-9_]*$`，未闭合的 `${` 会被拒绝。鉴权类头（`Authorization`、`Proxy-Authorization`、`Cookie`、`X-API-Key` 以及 `*_TOKEN`、`*_KEY`、`*_SECRET`、`*_PASSWORD` 等）或名称中含 `token`/`secret`/`password` 的键不得混入字面凭据片段；`Bearer ${DOCS_API_TOKEN}` 中的 `Bearer` 前缀是允许的。敏感查询参数（如 `token`、`api_key`）必须引用 `${ENV}`，不能写字面值。
- 含明文凭据或非法占位符引用的配置返回 422 `mcp_config_secret_literal`；名称非法或保留、传输未知、stdio 缺少 `command` 或混用 `url`/`headers`、HTTP 缺少绝对 `http(s)` URL 或混用 `command`/`args`/`env`、参数/头部数量、长度或控制字符越界等结构性错误返回 422 `mcp_config_invalid`。错误消息只描述非法字段，不回显配置值。
- 解析出的真实值只在单次 Run 启动时从宿主环境物化，不落库、不进快照；同时登记进该 Run 的输出脱敏词表，输出流、运行项与错误信息中的相同值会显示为 `[REDACTED]`。

### 缺失变量与运行时降级

- 物化时任一 `${ENV}` 引用的变量缺失或为空：**整台 server 被跳过**，不会发送残缺配置。本轮输出出现 `notice` 运行项，代码为 `mcp_server_skipped_missing_env`，内容只包含 server 名与变量名，例如 `MCP server "github" skipped: environment variable GITHUB_TOKEN is not set.`。
- 若已存配置在加载时校验失败、解析后的 URL 不合法或头部值含控制字符，分别以 `mcp_server_skipped_invalid_config`、`mcp_server_skipped_invalid_env` 跳过并产生 `notice`。
- 运行器不支持对应传输时同样跳过并提示：应用层过滤记为 `mcp_transport_unsupported`，ACP 驱动在协商后对不支持的 HTTP 或未知传输发出跳过诊断。所有提示都只报 server 名与原因，不泄露变量值。

### 能力矩阵

| 运行器 | MCP `stdio` | MCP `http` | Skills 注入 |
|---|---|---|---|
| 内置 ACP（`codex-acp`、`claude-acp`、`opencode-acp`、`agy`、`tdagent-acp`） | 默认注入（Profile `mcp_stdio: true`） | 默认关闭；需 Profile 显式 `mcp_http: true`，且对端 `initialize` 声明 `mcpCapabilities.http` | 引擎有界提示注入（`native_skills: false`） |
| 自定义 ACP | 开启（`mcp_stdio: true`） | 需 Profile `mcp_http: true` 且对端声明支持 | `capabilities.native_skills: true` 时透传 `$skill` |
| 内置 CLI（`pi`）与自定义 CLI | 不注入（CLI Profile 强制关闭 MCP 位） | 不注入 | 引擎有界提示注入；自定义 CLI 可声明 `native_skills: true` |

- ACP 驱动在 `session/new`、`session/load`、`session/resume` 三条路径都携带按本次 Run 物化并过滤的 `mcpServers`；HTTP 只有在 Profile 与对端同时声明支持时才注入。
- 探测只做 ACP `initialize` 握手并记录 `ProbeResult` 的非密能力位（`mcp_stdio`、`mcp_http`、`mcp_sse`），不会拉起任何 MCP Server 或触发真实工具调用。`mcp_http` 仅代表对端能力，实际注入仍受 Profile 的 `mcp_http` 位约束。
- `command` 指向的 stdio MCP Server 仍以当前系统用户权限运行，请只配置可信服务。

<a id="skills-and-export"></a>
## 复制 ID 与导出会话记录

打开右侧 **Overview** 标签页：

- **Thread ID**（中文界面「会话 ID」）是 AgentHub 的持久线程身份，旁有复制按钮；API 路径中的 `{id}` 就是它。
- **Session ID**（中文界面「运行会话 ID」）是运行器原生的会话引用，对应 `ThreadDetail.active_session_ref`（该线程各 Run 中最近一个非空 `harness_session_ref`）；没有可续接会话的线程不显示该行。它会随运行器变化或失效，不能替代 Thread ID。
- 点击 **Export Markdown**（「导出 Markdown」）下载当前线程的 Markdown 记录。导出只读取已脱敏落盘的指令、Run 元数据与结构化输出项，不包含审批载荷、附件或运行器私有历史。

需要 JSON 或由脚本调用本机 API 时：

- `GET /api/v1/threads/{id}/export?format=md`（省略 `format` 时的默认值，也接受 `markdown`）或 `format=json`；追加 `&download=1` 会附加 `Content-Disposition` 附件下载头。
- JSON 顶层包含 `schema: "agenthub.thread_export.v1"`、`exported_at`、`thread`、可选 `active_session_ref` 与按顺序展开的 `runs[]`（含每轮的 `instruction` 与 `items[]`）；Markdown 按 Turn 展开 `Message`、`Reasoning`、`Notice`、`Tool`、`Plan`、`Usage` 小节。
- 某轮输出窗口已不可用时该轮列表为空；输出因尾窗被截断时会以 `truncated`（Markdown 中为提示行）标注。未知线程返回 404，`format` 非 `md` / `markdown` / `json` 返回 400 `INVALID_REQUEST`。字段定义见[本机 HTTP 与 SSE API](../reference/local-api.md#skills-and-export)，安全边界见[安全模型与信任边界](../architecture/security.md)。
