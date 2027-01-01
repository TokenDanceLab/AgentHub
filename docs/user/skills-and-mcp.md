# Skills、MCP 与会话记录

> 何时读：编写或调用 `SKILL.md`、批准或禁用 Skill、配置出向 MCP Server、复制 Thread ID / Session ID 或导出线程记录时读；字段与错误码见[本机 HTTP 与 SSE API](../reference/local-api.md)，运行器能力位见 [Harness Profile 与 ACP 接入](../reference/harnesses.md)。

## 写一个 Skill 并用 `$name` 调用

Skill 是包含 `SKILL.md` 的目录。在 `<data_dir>/skills/release-notes/SKILL.md` 放入：

```markdown
---
name: release-notes
description: 汇总本轮变更并生成发布说明草稿
---

# 发布说明

按仓库约定整理变更清单与升级说明。
```

发送任务时用 `$` 点名：

```text
用 $release-notes 汇总当前分支相对 master 的变更。
```

- `$` 必须位于行首或空白之后，后接小写字母开头的名称；`$5`、`$100.00`、`$HOME`、`$UPPER` 等保持普通文本。
- 未知、已禁用、未获批准的 Skill 或 `user-invocable: false` 的 Skill 不会被注入，原文保留为普通文本，不报错。
- 技能正文只作为不可信任务指引进入上下文，不执行其中的命令；正文里要求的操作仍按权限分级处理。

不声明 `native_skills` 的运行器（内置运行器的默认路径）由引擎把命中的 Skill 正文拼成带 `<agenthub-skills>` 边界的上下文块，加到本轮指令前，并受单技能 4,000 token、整轮 12,000 token 预算限制。声明 `native_skills` 的自定义 Profile 会把 `$skill` token 原样交给运行器，由运行器自行发现和加载；当前实现不会在发送前剥离已禁用的原生 Skill token。frontmatter 解析细则、发现根上限与截断规则见[本机 HTTP 与 SSE API](../reference/local-api.md#skill-discovery)。

## 来源、优先级与批准

AgentHub 只读扫描以下发现根，按优先级从高到低排列：

| 优先级 | 发现根 | `source` | 默认状态 |
|---|---|---|---|
| 1 | `<data_dir>/skills/<name>/SKILL.md` | `data` | 启用（环境安装目录） |
| 2 | `~/.agents/skills/<name>/SKILL.md` | `user` | 启用（当前系统用户） |
| 3 | `<workspace_root>/.agents/skills/<name>/SKILL.md` | `project` | 仓库内容，默认禁用，需项目内批准 |
| 4 | `<workspace_root>/.claude/skills/<name>/SKILL.md` | `project` | 仓库内容，默认禁用，需项目内批准 |

- 同名 Skill 以高优先级根为准，低优先级条目被遮蔽。
- 数据目录与用户目录的 Skill 由你本机安装，默认可用。
- 仓库内的 `.agents/skills` 与 `.claude/skills` 来自仓库内容。打开项目时它们会出现在列表中，但默认不可调用，也不会遮挡你已安装的同名 Skill。
- 在 **Settings → Skills & MCP** 中点击批准某个仓库 Skill 后，项目设置的 `approved_skills` 写入一条 `{ "skill-name": "<content_hash>" }` 记录（`content_hash` 为 `SKILL.md` 的 SHA-256，也可从 `GET /api/v1/skills?project_id=<id>` 读取）。内容变化后哈希不再匹配，需要重新批准。
- 单个 `SKILL.md` 最多读取 64 KiB，每个发现根最多处理 200 个目录项；frontmatter 非法、缺少必填字段、名称与目录不符、超限或经符号链接越出发现根的条目会被跳过，不影响其他 Skill。

## 禁用 Skill

禁用只做减法：环境级与项目级 `disabled_skills` 的并集对对应范围生效，项目级不能重新启用环境级已禁用的 Skill。

- 环境级 `disabled_skills` 对所有项目生效；项目级 `disabled_skills` 只影响该项目。
- 禁用不会删除磁盘上的 Skill；`GET /api/v1/skills?project_id=<id>` 仍会列出它，并带有 `disabled`、`disabled_by`（`environment` / `project` / `both`）、`approval_required`、`approved` 与 `content_hash`。
- 可通过 **Settings → Skills & MCP** 或设置接口维护：环境级用 `PATCH /api/v1/environment/settings`，项目级用 `PATCH /api/v1/projects/{id}` 的 `settings`（新建项目时在 `POST /api/v1/projects` 的 `settings` 中传入）。`disabled_skills` 省略时保留原值，显式传 `[]` 清空：

```json
{
  "disabled_skills": ["release-notes", "dangerous-deploy"]
}
```

## 配置出向 MCP Server

在 **Settings → Skills & MCP** 添加服务，或者通过设置接口写入：环境级使用 `PATCH /api/v1/environment/settings` 的 `mcp_servers`，项目级使用 `POST /api/v1/projects` 或 `PATCH /api/v1/projects/{id}` 的 `settings.mcp_servers`。

示例：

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

- 配置里只写 `${ENV}` 变量引用，不写明文密钥；stdio 服务以当前系统用户身份运行，请只配置可信服务。HTTP 服务还需要运行器支持。
- 环境与项目配置按 `name` 合并：项目同名定义整体替换环境定义（可用 `enabled: false` 关闭环境级 server）；省略的数组字段保持原值，`[]` 清空。
- 解析出的变量值只在单次 Run 启动时从宿主环境读取，不落库、不进快照，并加入该 Run 的输出脱敏词表。
- 变量缺失或为空时，该 server 在本轮被跳过，并在会话中显示 `notice`（如 `MCP server "github" skipped: environment variable GITHUB_TOKEN is not set.`）。
- 运行器不支持对应传输时同样跳过并提示。内置 ACP 运行器默认注入 `stdio`，`http` 需 Profile 与对端同时声明支持；内置 CLI 运行器不注入 MCP。完整能力矩阵、校验规则与错误码见[本机 HTTP 与 SSE API](../reference/local-api.md#mcp-config)。

ACP 探测在 `initialize` 握手后会尝试打开一个临时探测会话以发现模型与思考强度，不启动任何 MCP Server，也不发起真实工具调用。探测得到的 `mcp_stdio`、`mcp_http`、`mcp_sse` 只是对端能力位，实际注入还受 Profile 约束。

<a id="skills-and-export"></a>
## 复制 ID 与导出会话记录

打开右侧 **Overview** 标签页：

- **Thread ID**（中文界面「会话 ID」）是 AgentHub 的持久线程身份，旁有复制按钮；API 路径中的 `{id}` 就是它。
- **Session ID**（中文界面「运行会话 ID」）是运行器原生的会话引用，对应 `ThreadDetail.active_session_ref`，取该线程各 Run 中最近一个非空 `harness_session_ref`；没有可续接会话的线程不显示该行。它会随运行器变化或失效，不能替代 Thread ID。
- 点击 **Export Markdown**（「导出 Markdown」）下载当前线程的 Markdown 记录。

导出只读取已落盘的输出、每个 Run 的元数据与指令原文；不包含审批载荷、附件或运行器私有历史。纯文本尾窗按最近 256 KiB 保留，结构化运行项按引擎当前保留的项导出（完整历史与结构化字节上限规划见 RFC-008）。尚未落盘的运行中输出或缺少输出记录的 Run 会标记 `output_unavailable: true`，而不是伪装成空输出。

需要 JSON 或由脚本调用本机 API 时：

- `GET /api/v1/threads/{id}/export?format=md`（省略 `format` 时的默认值，也接受 `markdown`）或 `format=json`；追加 `&download=1` 会附加 `Content-Disposition` 附件下载头。
- JSON 顶层包含 `schema: "agenthub.thread_export.v1"`、`exported_at`、`thread`、可选 `active_session_ref` 与按顺序展开的 `runs[]`。每个 Run 带 `run_id`、`attempt`、`kind`（`agent` 或 `check`）、`harness_id`、`model?`、`reasoning_effort?`、`state`、`instruction`、时间戳、`error_code?`、`error_message?`、`output_unavailable?`、`truncated?` 与 `items[]`。Markdown 按 Run 展开 `Message`、`Reasoning`、`Notice`、`Tool`、`Plan`、`Usage` 小节；输出不可用时显示 `_Output unavailable._`。引擎未持久化每个 Run 启动时的 `runtime_mode`，因此导出不为 Run 输出该字段，`thread.runtime_mode` 表示线程当前设置。
- 某轮输出窗口已不可用时，该轮 `output_unavailable` 为 `true`、`items` 为空；输出因尾窗被截断时会以 `truncated`（Markdown 中为提示行）标注。未知线程返回 404，`format` 非 `md` / `markdown` / `json` 返回 400 `INVALID_REQUEST`。字段定义见[本机 HTTP 与 SSE API](../reference/local-api.md#skills-and-export)。
