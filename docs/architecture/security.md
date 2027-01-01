# 安全模型与信任边界

> 何时读：评审鉴权、来源校验、权限分级、密钥隔离、路径越界或 MCP / 子会话协作边界时读；本文件是 AgentHub 安全与信任边界的唯一权威入口，总体架构见[运行架构](../architecture.md)，术语见[核心术语表](../concepts/glossary.md)。

AgentHub 是运行在本机操作系统用户会话内的单用户引擎，不是多租户服务。安全设计从一条边界出发：**本机操作系统账户是最终权限边界，引擎在边界之内只做最小授权、显式同意与只缩不扩**。浏览器页面、WebView、仓库内文件（`agenthub.json`、`SKILL.md`、工作区内容）与运行器子进程均视为不可信输入；运行器与检查仍以当前系统用户身份执行，环境筛选与路径校验不是操作系统沙箱。

## 1. 威胁模型

| 资产 | 威胁来源 | 防护目标 |
|---|---|---|
| 授权目录之外的本机文件 | 恶意页面、越权路径、符号链接 | 任何读写与原生打开都收敛在已授权根目录的规范路径内 |
| 本机凭据与运行器环境变量 | 子进程、输出流、数据库与日志泄漏 | 密钥不进库、不进快照与事件、不进审批展示，输出流脱敏 |
| 写操作与 Git 交付的完整性 | 跨站请求、Agent 自批、陈旧内容 | 写请求带来源与 CSRF 校验；审批与交付只能由人类发起并绑定精确指纹 |
| 权限边界与来源印记 | 子会话、委派链、跨环境请求 | 权限只缩不扩；agent 无法扩大自身或子会话的权限 |
| 引擎进程与回环端口 | 本机其他进程、DNS 重绑定 | 仅监听回环；严格校验 `Host` 与来源；Bearer 每次启动轮换 |

## 2. 本机入口与本机鉴权

[server.go](../../engine/internal/server/server.go) 与 [auth.go](../../engine/internal/server/auth.go) 是回环边界的唯一入口：

| 边界 | 机制 | 失败结果 |
|---|---|---|
| 回环与 `Host` | 仅监听 `127.0.0.1:<port>`，`Host` 必须与监听地址逐字一致 | `403 HOST_DENIED` |
| 来源校验 | 单个 `Origin` 必须为同源或宿主显式允许的可信跨源；可信跨源仅用 Bearer，不依赖 Cookie | `403 ORIGIN_DENIED` |
| 配对与 Bearer | Bearer 令牌每次启动重新生成并常量时间比对；一次性配对码 1 分钟有效、每分钟最多签发 32 个；`HEAD` 不消耗配对码 | `401 UNAUTHORIZED` / `403 FORBIDDEN` / `409` |
| 浏览器会话 | `ah_session` Cookie（`HttpOnly`、`SameSite=Strict`、`Path=/`、30 天）携带过期时间、绑定 `environment_id` 的环境标签与 HMAC-SHA256 签名；密钥为 `<data_dir>/session.key` 中 32 字节随机值（`0600`、原子独占创建，长度不符拒绝启动）；更换 `environment_id`、删除或轮换密钥即令旧 Cookie 全部失效 | `401 UNAUTHORIZED` |
| 写请求 CSRF | Cookie 发起的 `POST` / `PATCH` / `DELETE` 必须同时带同源 `Origin` 与单个 `X-AgentHub-CSRF: 1` | `403 CSRF_REQUIRED` |
| 输入与响应加固 | JSON 正文上限 1 MiB、附件上传 16 MiB，拒绝未知字段与尾随内容；响应统一 `Cache-Control: no-store`、`Referrer-Policy: no-referrer`，页面带严格 CSP（`frame-ancestors 'none'`） | `413` / `400` |
| 桌面宿主来源 | [HostService](../../shell/host.go) 仅信任无用户信息、主机为 `localhost` 的 `mygo` 页面；窗口拦截离开该来源的导航；外链仅接受无内嵌凭据的 HTTPS URL | 拒绝并返回 `untrusted desktop caller` |

## 3. 执行权限：T0 / T1 / T2 与 RuntimeMode

[分类器](../../engine/internal/harness/classify.go)按工作区范围与动作参数把每次运行器权限请求归入三档，再由线程的 `RuntimeMode` 决定放行或交由人类确认。澄清提问在任何模式下都直达用户：

| `RuntimeMode` | T0 只读 | T1 工作区内写入 / 测试 | T2 高风险、越界或未知 |
|---|---|---|---|
| `supervised` | 自动放行 | 询问（可本轮放权） | 单次询问 |
| `auto_edit`（默认） | 自动放行 | 自动放行 | 单次询问 |
| `full_access` | 自动放行 | 自动放行 | 自动放行（路径越界仍拒绝） |

- 权限请求 5 分钟过期；取消、过期、已结束或重启恢复后的待决项不可再被决定（重启对账统一标为 `rejected_on_recovery`）。
- `remember_for_project` 仅适用于带精确命令哈希的 T1 命令请求，按 `(project_id, sha256(command))` 存库，任一参数变化即重新询问。
- 仓库内 `agenthub.json` 的检查命令与 `worktree_setup` 在首次执行前必须由人类按精确命令原文批准；Agent 永远不能批准命令，低于 `full_access` 的代理不得自动触发仓库 setup 脚本（见[工作区与 Git 交付](delivery.md)）。

## 4. 人类独占的审批与交付

- **唯一决策者是人类**：审批（`POST /api/v1/interactions/{id}/decide`）、项目命令批准、修订决定与 Git 交付只接受经本机鉴权页面或 Bearer 发起的调用。任何 MCP 工具清单与子会话工具清单都不包含审批、交付、命令批准或设置写入。
- **MCP 只读与暂存**：[内置 MCP 工具](../../engine/internal/mcp/tools.go)仅提供 `get_thread_status`、`get_revision_diff`、`stage_revision`、`run_check`，只绑定单个 Thread，不提供交付能力。
- **子会话审批上浮**：RFC-008 协作模型下，子会话的审批请求以父会话徽标上浮并等待人类决定，MCP 与子代理永不代批；子任务完成只回传摘要，不改变父上下文或权限。
- **指纹绑定**：检查、决定与交付绑定 `AHG1` 内容指纹与 `AHT1` 目标指纹，内容变动即 `409 STALE_REVISION`；交付中断后只允许只读 `probe` 核验，不重放写命令。

## 5. 密钥与进程环境隔离

- **进程环境白名单**：[SanitizeEnv](../../engine/internal/proc/env.go) 只保留系统变量与当前 Profile 的 `auth_env_keys`，拒绝 `AGENTHUB_*`、`AWS_*`、`GCP_*`、`SESSION_*` 前缀及 `SSH_AUTH_SOCK`、`GIT_ASKPASS`、`GOOGLE_APPLICATION_CREDENTIALS`、`COOKIE`；检查进程传入空的授权键集合，不继承运行器凭据。
- **输出脱敏**：[OutputFilter](../../engine/internal/proc/env.go) 以传给该子进程的精确环境值为词表，对输出流、结构化运行项、命令列表、路径与错误信息统一遮盖；运行器回显的会话引用一旦命中脱敏词表即丢弃该绑定。
- **零持久化**：密钥与凭据不写入 SQLite、快照、事件、审批展示、运行项或导出文本；[探测缓存](../../engine/internal/harness/cache.go)只保存模型、思考强度、版本与时间等非密元数据；诊断与错误消息不得携带原始环境值。
- **出向 MCP 引用边界（RFC-008 契约）**：MCP 配置只允许 `${ENV_NAME}` 变量引用，校验器拒绝明文密钥与未引用占位符的鉴权头；启动会话时从宿主环境物化并同步登记进该 Run 的 `OutputFilter`，变量缺失则整台 server 跳过并记录脱敏提示；判断会话陈旧只用非密指纹，不比较或持久化密钥值。
- **协作 MCP 最小作用域（RFC-008 契约）**：内向协作 MCP 每 Run 发放独立 256-bit 随机令牌，随 Run 终止销毁；绝不复用引擎 Bearer、`session.key` 或跨 Run 有效凭据（详见 [RFC-008](../rfcs/008-session-primitives-open-skills-dual-mcp.md)）。

## 6. 文件系统与宿主越界防护

| 边界 | 机制 | 代码 |
|---|---|---|
| 工作区文件读写与预览 | 所有路径先经 `NormalizedRealPath` / `ResolveWithin` 做绝对化、`EvalSymlinks` 规范路径与祖先解析，越界即拒绝；预览与原始字节流统一 `X-Content-Type-Options: nosniff` 与 `Content-Security-Policy: sandbox` | [pathguard](../../pkg/pathguard/path.go)、[workspace](../../engine/internal/workspace/service.go) |
| HTML 交互预览 | 仅对 `.html` / `.htm` 且显式 `preview=html` 下发 `sandbox allow-scripts`，运行于无同源权限的 opaque origin，禁止访问同源 Cookie 与父页面 | [routes.go](../../engine/internal/server/routes.go) |
| 附件隔离 | 上传附件存入 `<data_dir>/attachments/<scope_id>/`，剥离穿越字符，绝不写入用户项目目录；运行轮次以只读 T0 授予 | [attachments.go](../../engine/internal/workspace/attachments.go) |
| 仓库命令与 setup 钩子 | `agenthub.json` 经 `os.OpenRoot` 读取；`worktree_setup` 由引号感知拆分器解析为 argv 直接交进程监督器，不经 shell；拒绝空命令、未闭合引号、超 4,096 字节 / 64 参数及 `\0`、`\r`、`\n`、`|`、`&`、`;`、`<`、`>`、`$`、反引号与括号等元字符；未批准或已变更的命令永不执行 | [worktree_setup.go](../../engine/internal/app/worktree_setup.go) |
| 桌面原生打开 | `OpenDirectory` / `OpenFile` / `OpenTerminal` 校验受信来源后，以 `EvalSymlinks` 规范路径确认目标为已授权根目录内已存在的常规文件或目录，再以参数数组直接拉起系统程序，不经过 shell；`OpenDataDir` 仅打开受管数据目录 | [host.go](../../shell/host.go)、[escape.go](../../shell/escape.go) |
| 工作目录写串行 | 同一物理目录通过 `runs_writer_lock` 强制至多一个未静默写 Run；进程树退出确认前持锁不释放（`draining`） | [storage.md](storage.md) |

## 7. 只缩不扩的权限与来源隔离

以下契约自 Stage 2–6 与 RFC-008 起生效；现行单机实现已保留同名字段与校验位置，落地时不得放宽：

- **权限上限 `mode_ceiling`**：每个由 agent、委派、Fork 或外部来源创建的线程都携带 `mode_ceiling`；子会话有效权限恒为 `min(parent.runtime_mode, parent.mode_ceiling, requested)`，越权请求返回 `runtime_mode_escalation_denied`。agent 不能修改 `mode_ceiling`，只能收窄自身权限或技能开关。
- **来源印记 `linkOrigin`**：来自外部环境链接、群聊 `@Agent` 或跨环境委派的请求携带不可变来源印记；低于 `full_access` 的跨来源任务禁止修改项目设置、禁止触发仓库 setup/layout 脚本，幂等键按调用方命名空间隔离（[RFC-005](../rfcs/005-remote-access-and-evolution.md)）。
- **云端凭据不入本机会话**：Relay 与云身份令牌永不作为本机 Engine 登录会话；配对与委派只能收窄作用域，长生命周期凭据不进 URL，连接建立后每个写接口独立校验作用域。
- **委托边界**：委派深度上限、无环检查与级联取消由引擎强制而非提示词约束（规则见 [RFC-008](../rfcs/008-session-primitives-open-skills-dual-mcp.md)）。

## 8. 漏洞报告与安全门禁

- **漏洞报告**：不要开公开 Issue，按根目录 [SECURITY.md](../../SECURITY.md) 走私密 GitHub Security Advisory 或邮件报告，附受影响组件、最小复现与建议缓解。
- **必跑门禁**：密钥扫描 `scripts/verify/check-secrets.sh`、Go 静态安全 `scripts/verify/verify-gosec-gates.sh`、依赖漏洞 `scripts/verify/verify-vulnerability-gates.sh` 均在 CI 中 fail-closed 执行。
- **行为守卫**：鉴权、CSRF 与配对由 `engine/internal/server/auth_test.go` 覆盖；路径规范化与祖先解析由 `pkg/pathguard/path_test.go` 覆盖；桌面宿主来源与原生打开白名单由 `shell/host_test.go` 覆盖；前端分层与零越界由 `ui/test/boundaries.test.ts` 覆盖；引擎依赖方向由 `engine/internal/architecture/architecture_test.go` 覆盖。
- 各项门禁对应的 CI 工作流与执行位置见[验证映射](../governance/verifier-map.md)。
