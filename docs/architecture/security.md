# 安全模型与信任边界

> 何时读：评审本机鉴权、来源校验、权限分级、密钥隔离、路径越界或内置 MCP 边界时读；总体架构见[运行架构](../architecture.md)，术语见[核心术语表](../concepts/glossary.md)。

引擎接受已鉴权的本机请求。内置 MCP 不提供审批和交付工具。运行器与检查以当前操作系统用户身份执行。

AgentHub 是运行在本机用户会话内的单用户引擎，不是多租户服务，也不提供操作系统级沙箱。本机操作系统账户是最终权限边界；引擎在此基础上做回环鉴权、来源校验、权限分级、密钥隔离与路径校验。浏览器页面、WebView、仓库内文件（`agenthub.json`、`SKILL.md` 与工作区内容）与运行器子进程都按不可信输入处理。

## 1. 威胁模型

| 资产 | 威胁来源 | 防护目标 |
|---|---|---|
| 授权目录之外的本机文件 | 恶意页面、越权路径、符号链接 | 文件读写、预览与原生打开收敛在已授权根目录的规范路径内 |
| 本机凭据与运行器环境变量 | 子进程、输出流、数据库与日志泄漏 | 密钥不写入数据库、快照、事件与审批展示；输出流脱敏 |
| 写操作与 Git 交付的完整性 | 跨站请求、Agent 自批、陈旧内容 | 写请求校验来源与 CSRF；审批与交付只接受本机鉴权入口发起的调用，并绑定精确指纹 |
| 引擎进程与回环端口 | 本机其他进程、DNS 重绑定 | 仅监听回环地址；校验 `Host` 与 `Origin`；Bearer 每次启动轮换 |

## 2. 本机入口与鉴权

[server.go](../../engine/internal/server/server.go) 与 [auth.go](../../engine/internal/server/auth.go) 负责回环入口的鉴权与来源校验：

| 边界 | 机制 | 失败结果 |
|---|---|---|
| 回环与 `Host` | 仅监听 `127.0.0.1:<port>`，`Host` 必须与监听地址逐字一致 | `403 HOST_DENIED` |
| 来源校验 | 单个 `Origin` 必须为同源或宿主显式允许的可信跨源；可信跨源仅用 Bearer，不依赖 Cookie | `403 ORIGIN_DENIED` |
| 配对与 Bearer | Bearer 令牌每次启动重新生成并常量时间比对；一次性配对码 1 分钟有效、每分钟最多签发 32 个；`HEAD` 不消耗配对码 | `401 UNAUTHORIZED` / `403 FORBIDDEN` / `409` |
| 浏览器会话 | `ah_session` Cookie（`HttpOnly`、`SameSite=Strict`、`Path=/`、30 天）携带过期时间、绑定 `environment_id` 的环境标签与 HMAC-SHA256 签名；密钥为 `<data_dir>/session.key` 中 32 字节随机值（`0600`，原子独占创建，长度不符拒绝启动）；更换 `environment_id`、删除或轮换密钥后旧 Cookie 失效 | `401 UNAUTHORIZED` |
| 写请求 CSRF | Cookie 发起的 `POST` / `PATCH` / `DELETE` 必须同时带同源 `Origin` 与单个 `X-AgentHub-CSRF: 1` | `403 CSRF_REQUIRED` |
| 输入与响应加固 | JSON 正文上限 1 MiB、附件上传 16 MiB；拒绝未知字段与尾随内容；响应统一 `Cache-Control: no-store`、`Referrer-Policy: no-referrer`，页面带严格 CSP（`frame-ancestors 'none'`） | `413` / `400` |
| 桌面宿主来源 | [HostService](../../shell/host.go) 仅信任无用户信息、主机为 `localhost` 的 `mygo` 页面；窗口拦截离开该来源的导航；外链仅接受无内嵌凭据的 HTTPS URL | 拒绝并返回 `untrusted desktop caller` |

## 3. 执行权限：T0 / T1 / T2 与 RuntimeMode

[分类器](../../engine/internal/harness/classify.go)按工作区范围与动作参数把每次运行器权限请求归入三档，再由线程的 `RuntimeMode` 决定放行或交由用户确认。澄清提问在任何模式下都显示给用户：

| `RuntimeMode` | T0 只读 | T1 工作区内写入 / 测试 | T2 高风险、越界或未知 |
|---|---|---|---|
| `supervised` | 自动放行 | 询问（可本轮放权） | 单次询问 |
| `auto_edit`（默认） | 自动放行 | 自动放行 | 单次询问 |
| `full_access` | 自动放行 | 自动放行 | 自动放行（路径越界仍拒绝） |

- 权限请求 5 分钟过期；取消、过期、已结束或重启恢复后的待决项不可再被决定（重启对账统一标为 `rejected_on_recovery`）。
- `remember_for_project` 仅适用于带精确命令哈希的 T1 命令请求，按 `(project_id, sha256(command))` 存库，任一参数变化即重新询问。
- 仓库内 `agenthub.json` 的检查命令与 `worktree_setup` 在首次执行前必须由用户按精确命令原文批准；Agent 不能批准命令，低于 `full_access` 的模式不会自动触发仓库 setup 脚本（见[工作区与 Git 交付](delivery.md)）。
- CLI 运行器以非交互方式运行，不会产生 ACP 权限请求，因此上表只适用于支持交互权限的 ACP 运行器；CLI 运行器的文件访问范围由运行模式和操作系统用户权限决定。

## 4. 审批与交付边界

- 审批（`POST /api/v1/interactions/{id}/decide`）、项目命令批准、修订决定与 Git 交付只接受经本机鉴权页面或 Bearer 发起的调用。内置 MCP 工具清单不包含审批、交付、命令批准或设置写入。
- [内置 MCP 工具](../../engine/internal/mcp/tools.go)仅提供 `get_thread_status`、`get_revision_diff`、`stage_revision`、`run_check`，只绑定单个 Thread。
- 检查、决定与交付绑定 `AHG1` 内容指纹与 `AHT1` 目标指纹，内容变动即 `409 STALE_REVISION`；交付中断后只允许只读 `probe` 核验，不重放写命令。

## 5. 密钥与进程环境隔离

- **进程环境白名单**：[SanitizeEnv](../../engine/internal/proc/env.go) 只保留系统变量与当前 Profile 的 `auth_env_keys`，拒绝 `AGENTHUB_*`、`AWS_*`、`GCP_*`、`SESSION_*` 前缀及 `SSH_AUTH_SOCK`、`GIT_ASKPASS`、`GOOGLE_APPLICATION_CREDENTIALS`、`COOKIE`；检查进程传入空的授权键集合，不继承运行器凭据。
- **输出脱敏**：[OutputFilter](../../engine/internal/proc/env.go) 以传给该子进程的精确环境值为词表，遮盖流式输出、结构化运行项、命令列表、路径与错误信息；运行器回显的会话引用一旦命中脱敏词表即丢弃该绑定。纯文本增量流、思考流与结构化 `message` / `reasoning` 流共享同一份脱敏词表并各自独立维护跨帧待定状态，插入的 `usage`、`plan` 与带摘要的工具事件不会提前释放未决前缀，直至 Run 结束再统一刷新。
- **不出现在持久化数据中**：密钥值不写入 SQLite、快照、事件、审批展示、运行项或导出文本；[探测缓存](../../engine/internal/harness/cache.go)只保存模型、思考强度、版本与时间等非密元数据。
- **出向 MCP 配置**：只允许 `${ENV_NAME}` 变量引用。启动会话时从宿主环境物化，并登记进该 Run 的 `OutputFilter` 脱敏词表；变量缺失或为空时整台 server 跳过并记录脱敏提示；判断会话陈旧只用非密指纹。校验规则与错误码见[本机 HTTP 与 SSE API](../reference/local-api.md#mcp-config)。
- **Skills**：`SKILL.md` 只作为不可信文本进入上下文，不执行其中的命令。数据目录与用户目录的 Skill 默认启用；仓库内 `.agents/skills` 与 `.claude/skills` 默认禁用，需要用户在项目范围内按内容哈希显式批准（见 [Skills、MCP 与会话记录](../user/skills-and-mcp.md)）。
- **第一方运行器解析**：[ResolveProfileCommand](../../engine/internal/harness/registry.go) 对受限 Profile（`tokendance-code` 与 `dsh`）拒绝位于进程工作目录或本轮工作区内的 `PATH` 条目（含经符号链接指入的条目）以及任何相对路径；`~/.tokendance/bin` 与 AgentHub 同目录 sidecar 只作为 `PATH` 之后的兜底，且只对第一方适配器生效。打开的项目无法用同名程序冒充 `tokendance` 或 `dsh`。
- **官方安装包下载**：[InstallTokenDanceCode](../../engine/internal/harness/install.go) 只在用户显式点击「下载并安装」时由 `POST /api/v1/harnesses/{id}/install` 触发，不自动检查更新、不后台升级。下载客户端是引擎中唯一跟随重定向的客户端，仅允许 HTTPS 且跳转目标限定为 GitHub 发布主机（最多 5 跳）；先按同 Release 的 `checksums.txt` 校验 SHA-256 与长度，通过后才替换 `~/.tokendance/bin` 下的可执行文件，失败保留旧版本。错误信息只含主机名和固定文案，不回显带签名的重定向地址。
- **配置发现子进程**：`tokendance config show --json` 以与运行轮次相同的净化环境和 5 秒超时在中性临时目录执行，stdout 上限 64 KiB；只解析四个白名单字符串字段并校验取值，超时、非零退出或非法输出一律视为无发现，不透传原始输出；输出永不含密钥。详见[运行器 Profile](../reference/harnesses.md)。

## 6. 文件系统与宿主越界防护

| 边界 | 机制 | 代码 |
|---|---|---|
| 工作区文件读写与预览 | 路径经 `NormalizedRealPath` / `ResolveWithin` 做绝对化、`EvalSymlinks` 与祖先解析，越界即拒绝；预览与原始字节流带 `X-Content-Type-Options: nosniff` 与 `Content-Security-Policy: sandbox` | [pathguard](../../pkg/pathguard/path.go)、[workspace](../../engine/internal/workspace/service.go) |
| HTML 交互预览 | 仅对 `.html` / `.htm` 且显式 `preview=html` 下发 `sandbox allow-scripts`，运行于无同源权限的 opaque origin | [routes.go](../../engine/internal/server/routes.go) |
| 附件隔离 | 上传附件存入 `<data_dir>/attachments/<scope_id>/`，剥离穿越字符，不写入用户项目目录；运行轮次以只读 T0 授予 | [attachments.go](../../engine/internal/workspace/attachments.go) |
| 仓库命令与 setup 钩子 | `agenthub.json` 经 `os.OpenRoot` 读取；`worktree_setup` 由引号感知拆分器解析为 argv 直接交进程监督器，不经 shell；拒绝空命令、未闭合引号、超限与 shell 元字符；未批准或已变更的命令不执行 | [worktree_setup.go](../../engine/internal/app/worktree_setup.go) |
| 桌面原生打开 | `OpenDirectory` / `OpenFile` / `OpenTerminal` 校验受信来源后，以 `EvalSymlinks` 规范路径确认目标为已授权根目录内已存在的常规文件或目录，再以参数数组直接拉起系统程序，不经过 shell；`OpenDataDir` 仅打开受管数据目录 | [host.go](../../shell/host.go)、[escape.go](../../shell/escape.go) |
| 工作目录写串行 | 同一物理目录通过 `runs_writer_lock` 强制至多一个未静默写 Run；进程树退出确认前持锁不释放（`draining`） | [storage.md](storage.md) |

## 7. 已知限制

- 运行器与检查以当前操作系统用户身份执行，可以读取该用户可访问的文件；环境变量筛选与路径校验不是操作系统沙箱。
- 输出脱敏按传给子进程的精确环境值匹配，无法识别经过编码、拆分或改写的密钥片段。
- 内置 MCP 工具只有查询、Diff、暂存与运行检查四项，不含审批、交付或设置修改。
- `full_access` 会自动批准 T2 高风险请求；需要逐次确认时请使用 `auto_edit` 或 `supervised`。
- ACP 探测会执行 `initialize` 并尝试打开临时会话以发现模型，不启动 MCP Server，也不发起真实工具调用。

跨会话委派、远端来源围栏（`mode_ceiling`、`linkOrigin`）与协作 MCP 令牌属于 RFC-008 / RFC-005 的后续阶段，尚未成为当前实现，设计边界见 [RFC-008](../rfcs/008-session-primitives-open-skills-dual-mcp.md)。

## 8. 漏洞报告与验证

- 漏洞报告请按 [SECURITY.md](../../SECURITY.md) 私下提交，不要开公开 Issue；附受影响组件、最小复现与建议缓解。
- 鉴权、CSRF、路径边界、宿主来源、前端分层与引擎依赖方向等检查的执行位置见[验证映射](../governance/verifier-map.md)。
