# Harness Profile 与 ACP 接入

> 何时读：新增或修改运行器 Profile、CLI/ACP 协议握手、会话续接或 `RuntimeMode`（T0/T1/T2 权限分级）时读。

AgentHub 用 Profile 描述如何启动本机运行器，用驱动处理协议。每轮在对应 Thread 的工作目录（`local` 原地目录或独立 `worktree`）内执行。运行器负责模型调用和会话内容，引擎负责进程、交互决定、Diff 与交付。运行器和检查仍使用本机用户权限，请只运行可信程序。

## 选择或覆盖配置

桌面宿主和 `agenthub serve` 启动时读取 `--harnesses <file>`。不指定时使用[内置配置](../../engine/internal/harness/profiles.go)。程序需要另行安装。指定的配置文件必须是可读的普通文件，读取或解析失败时启动终止。

| ID | 默认入口 | 驱动 |
|---|---|---|
| `tokendance-code` | `tokendance acp` | ACP（官方第一方 TokenDance Code） |
| `codex-acp` | `codex-acp` | ACP |
| `claude-acp` | `claude-agent-acp` | ACP |
| `opencode-acp` | `opencode acp` | ACP |
| `agy` | `agy acp` | ACP |
| `pi` | `pi -p --mode json {{prompt}}` | CLI，stream-json |
| `dsh` | `dsh --profile acp` | ACP（DeepSeek Harness） |

`tokendance-code` 是官方第一方 **TokenDance Code** 运行器（入口 `tokendance acp`），优先使用 `TOKENDANCE_BASE_URL`、`TOKENDANCE_MODEL`、`TOKENDANCE_API_KEY`，未配置时回退到 `AGENT_*` 环境变量；`TOKENDANCE_HOME`、`TOKENDANCE_REASONING_EFFORT`、`AGENT_REASONING_EFFORT` 同样原样透传。TokenDance Code 是配置的唯一解释者：AgentHub 不解析它的 `config.toml`，只在探测时调用只读离线的 `tokendance config show --json` 获取有效配置。早期的 `tdagent`（`agent-sdk-go` 仓库自带的参考 ACP 运行器）已不再内置，仍需要的用户可以通过自定义 ACP Agent 接入。

`dsh` 是 **DeepSeek Harness** 桌面应用自带的 CLI，以原生 ACP 模式运行（`dsh --profile acp`）。它只声明 `DSH_HOME` 为基础变量以外唯一透传的认证相关键；密钥与 provider 由 `~/.dsh/settings.yaml`（或 `DSH_HOME` 下同名文件）管理，参考官方文档以环境变量方式引用（如 `MAGPIE_GATEWAY_KEY`）的凭据由用户在启动 AgentHub 前自行导出，AgentHub 不把任意环境变量转发给它。Windows 上 `dsh` 是一个 `ELECTRON_RUN_AS_NODE=1` 的 `.cmd` 启动脚本；引擎识别这一标准形态后直接启动应用可执行文件并注入适配器声明的 `ELECTRON_RUN_AS_NODE=1`（系统变量，不参与脱敏）。每次 ACP 探测都通过临时 `--patch` 把 `session-persistence-jsonl` 根目录重定向到临时目录并禁用投影缓存，探测结束后删除，不向用户真实的 `~/.dsh/sessions` 追加记录。模型与思考档位来自 `session/new` 返回的 `configOptions`（`model` 与 `reasoning_effort`）。

自定义或实验性 CLI/ACP 运行器可通过两种方式注册：启动参数 `--harnesses <file>`，或通过设置页 / `PATCH /api/v1/environment/settings` 写入 `custom_harnesses` 即时热生效（无需重启引擎，且不可覆盖内置 ID）。

配置文件接受 JSON 数组或 `{"profiles":[…]}`。按顺序合并同 ID 的配置，省略的字段通常沿用已有值，数组整体替换，`[]` 清空该字段。顶层空列表保留内置项。单个 Profile 的未知字段会报错。下面的配置把内置 `tokendance-code` 切到离线模式，并清空它的认证变量列表。安装与运行见[快速上手](../developer-quickstart.md#试用-tokendance-code)。

```json
[
  {
    "id": "tokendance-code",
    "args": ["acp", "--offline"],
    "auth_env_keys": []
  }
]
```

上述规则适用于 `tokendance-code`。显式指定 `executable` 时清除默认认证键，同时指定 `protocol` 时按新的自定义配置读取。覆盖可执行文件前应核对合并后的参数和授权。

| 字段 | 约定 |
|---|---|
| `id`、`display_name` | 非空 ID 标识运行器和续接范围。新 ID 的显示名默认取 ID。 |
| `protocol`、`executable`、`args` | 合并后协议和程序名必填，内置驱动有 `acp` 和 `cli`。`args` 是字符串数组，逐项传递给程序。 |
| `prompt_mode`、`output_format` | ACP 可都填 `acp`。CLI 默认 `arg`、`text`，也支持 `stdin`、`stream-json`。 |
| `auth_env_keys` | 允许传入该进程的环境变量名称列表。只写名称，凭据由启动环境提供。 |
| `config_paths` | 字符串数组形式的配置元数据。需要传给程序的配置路径应按其参数格式写入 `args`。 |
| `capabilities` | 布尔字段 `streaming`、`interactive_permissions`、`session_resume`、`discard_unfinished_turn`、`mcp_stdio`、`mcp_http`、`native_skills`、`session_fork`、`steer`（JSON 字段同名，false 省略）。新 ACP 配置默认允许协商续接并开启 `mcp_stdio`；CLI 强制关闭交互授权、会话续接与全部 MCP 能力，经设置接口创建的自定义 CLI 固定为 `streaming` 加可配置的 `native_skills`。内置 ACP Profile 声明 `mcp_stdio: true`、`mcp_http: false`、`native_skills: false`；`session_fork` 与 `steer` 目前只是预留能力位，驱动尚未消费。`discard_unfinished_turn` 只在内置 TokenDance Code Profile 上为 `true`，驱动仅在用户明确放弃未完成轮次时消费。 |

[命令解析](../../engine/internal/harness/registry.go)在切换工作目录前确定可执行文件。对 `tokendance-code`，解析顺序为：显式绝对路径 → `PATH` → 官方安装目录 `~/.tokendance/bin` → 与 AgentHub 可执行文件同目录的 sidecar（macOS `.app` 取 `.app` 外层）；后两者只对第一方适配器生效，且只接受裸命令名。`PATH` 查找拒绝位于进程工作目录或本轮工作区内的条目（含经符号链接指入的条目），相对路径一律不接受，所以打开的项目无法用同名程序冒充 `tokendance`。其他内置与自定义运行器仍按 `PATH` 查找；`dsh` 同属受约束的第一方入口，只按 `PATH` 查找并拒绝位于进程工作目录或本轮工作区内的条目。Windows 支持原生程序、可识别的标准 npm Node 启动脚本，以及 Electron 应用自带的 `ELECTRON_RUN_AS_NODE=1` Node 启动脚本（直接启动应用可执行文件并把 `--expose-internals` 与入口脚本作为前缀参数；`.asar` 内的脚本以包含它的归档文件存在性校验）。CLI 的 `arg` 模式替换参数中的 `{{prompt}}`，未设置占位符时追加一个参数。`stdin` 模式从标准输入传入指令。`stream-json` 逐行解析，最后一次助手终态可以在进程正常退出时仍指示请求失败。

[子进程环境](../../engine/internal/proc/env.go)从系统基础变量与授权键重建，检查不继承运行器授权键。输出流和保存的尾部会遮盖传入的非系统变量值。运行器仍可能读取用户目录的本地配置，不能把环境筛选当作沙箱。

## 按需探测、模型发现与续接

引擎启动时不主动拉起任何运行器子进程。`GET /api/v1/snapshot` 仅做无进程派生的可执行文件解析检查（`harness_installed`，对 `tokendance-code` 使用与运行时相同的显式路径 → `PATH` → `~/.tokendance/bin` → sidecar 顺序），并即时从本地配置文件（如 `~/.codex/config.toml`、`~/.claude/settings.json`、`~/.config/opencode/opencode.json`、`~/.pi/agent/models.json`）与数据目录磁盘缓存 `harness-probe-cache.json` 回填 `harness_status`（只保存模型、思考强度、版本、探测时间等非密目录字段），配合 `environment.settings.enabled_harnesses` 让用户按需接入和启用运行器。

查看或选中单个已安装运行器时，前端自动对它调用一次 `POST /api/v1/harnesses/{id}/probe`：在 Agents 面板打开或切换当前查看的运行器时按单个运行器触发，在模型选择器中点选某个运行器时同理，从不批量探测未查看的兄弟运行器；面板中的「检查 / 重新检查」可随时手动重探。引擎经 [ProviderAdapter](../../engine/internal/harness/provider.go) 汇总本地配置回退与进程发现，并统一归一化为驼峰模型显示名与厂商标识（`vendor`），缓存至内存、持久化到 `harness-probe-cache.json` 且随快照返回（`harness_status`）。命中本地配置或磁盘缓存的条目会标出「已从本地配置加载」或「已缓存 · {age}」，无需先等待子进程：

- **CLI 探测**：只解析可执行文件；对 `pi` 由 [内置适配器](../../engine/internal/harness/providers_builtin.go) 读取本地 `~/.pi/agent/settings.json` / `models.json` 并列出其中的 provider 模型（`provider/id` 形式）与思考强度等级（`off` / `minimal` / `low` / `medium` / `high` / `xhigh` / `max`），运行轮次时通过 `--model` 与 `--thinking` 透传；`pi` 的 Profile 授权透传其文档列出的各家 provider 环境变量（如 `ANTHROPIC_API_KEY`、`OPENAI_API_KEY`、`DEEPSEEK_API_KEY`、`OPENROUTER_API_KEY` 等），凭据也可以写在 `~/.pi/agent/models.json` 中由 Pi 自行读取。
- **ACP 探测与模型发现**：在临时目录启动单次进程（带该 Profile 显式声明的 `auth_env_keys`），执行 `initialize` 协商能力，并尝试打开临时会话（若返回 JSON-RPC `-32000` 且对端声明 `authMethods`，尝试非交互 `authenticate` 后重试一次）以解析 `configOptions` 中的模型列表（`category="model"`）与思考强度（`category="thought_level"` / `"thinking"`）；若对端声明 `sessionCapabilities.close`，随即关闭临时会话释放资源。若仍需登录，`available` 为 `true` 且 `auth_required` 为 `true`，提示用户先在终端完成对应登录（如 `claude login`、`codex login`、`agy acp --login`）。
- **第一方运行器配置发现**：探测结束后，对实现配置发现的适配器（目前是 `tokendance-code`）再以同一净化环境和 5 秒超时、在中性临时目录执行 `tokendance config show --json`，只读取扁平对象中的 `model`、`protocol`、`reasoning_effort`、`profile` 四个字符串字段并严格校验取值；实时会话已公布的值优先，未公布的字段才用发现结果补齐。Profile 参数里的 `--profile <name>` 与 `--config <path>` 选择器会转发给 `config show`，使发现结果与运行器实际使用的配置层一致。超时、非零退出、超过 64 KiB 或非法 JSON 一律视为无发现，不保留、不展示原始输出。`config show` 不读工作目录、不联网、不写文件、不需要密钥。该子命令只在探测时运行；启动回填和 `harness_installed` 都不派生进程。

## 官方安装包一键安装

`tokendance-code` 未安装时，**Settings → Agents** 提供「下载并安装」入口（`POST /api/v1/harnesses/{id}/install`），仅在用户点击时执行一次，不自动检查更新、不在后台升级，也不把任何运行器嵌入 `agenthub` 可执行文件。流程：查询 TokenDance Code 最新 GitHub Release → 校验发布标签与当前平台包名 → 从 Release 资产元数据读取本平台包的文件长度，并下载 `checksums.txt`（GNU `sha256sum` 格式）取出该包的 SHA-256 → 下载平台包并核对长度与 SHA-256 → 只取压缩包根目录的 `tokendance` / `tokendance.exe` → 写入 `~/.tokendance/bin/tokendance`（Windows 为 `tokendance.exe`）。

- 下载只走 HTTPS，客户端只跟随指向 `github.com`、`api.github.com`、`objects.githubusercontent.com`、`release-assets.githubusercontent.com` 的跳转（最多 5 跳），不把带签名的重定向地址写进状态或错误信息。
- 先写入同目录临时文件，校验通过后才原子替换；任一步失败都保留已安装的旧版本，临时文件被删除。
- 该目录与 TokenDance Code 的 `install.sh` / `install.ps1` 默认安装位置相同，目录按 `0700` 创建；终端与工作台共用同一个二进制，不依赖 `TOKENDANCE_HOME`。
- 尚未发布官方安装包、当前平台无对应包或下载校验失败时，设置页如实提示原因并保留[源码安装命令](#选择或覆盖配置)作为入口。安装成功后重新读取快照并触发一次探测。

[ACP 驱动](../../engine/internal/harness/acp/driver.go)通过标准输入输出通信（Windows 下后台子进程均使用 `CREATE_NO_WINDOW`，不弹出控制台黑框），每轮通过 `initialize` 重新握手，双方协议版本必须匹配。新会话使用 `session/new`（必要时执行 `authenticate`）。若线程或本次 Run 指定了 `model` 或 `reasoning_effort` 且与会话当前值不同，驱动在发送 `session/prompt` 之前调用 `session/set_config_option` 下发配置。设置 `resume_session: true` 时引擎仅查看同一 Thread、同一运行器的最近一轮 Agent 记录。最近一轮没有可续接的引用时，不能回退到更早的会话。

运行器以 JSON-RPC `-32003`（`data.kind` 为 `unfinished_turn`）拒绝 `session/prompt` 时，本轮以 `HARNESS_UNFINISHED_TURN` 失败，文案只列出通过格式校验的未完成工具名，不透传对端的自由文本。用户确认放弃后，下一次 `session/prompt` 附带 `_meta["tokendancelab.com/discardUnfinishedTurn"] = true`（仅当 Profile 声明 `discard_unfinished_turn`）。

| 本次协商结果 | `session_resume_method` | 续接行为 |
|---|---|---|
| 配置允许，且对端声明 `sessionCapabilities.resume` | `resume` | 优先 `session/resume`，沿用工作台历史 |
| 配置允许，仅声明 `loadSession` | `load` | 等待 `session/load` 完成，丢弃历史消息和工具回放，拒绝回放阶段的权限请求 |
| 配置禁用或均未声明 | 省略 | 不能续接，需用户主动新建会话 |

创建续接运行时先保留已确认的引用。会话绑定成功后，引擎先保存可恢复引用，再发送 `session/prompt`。绑定失败直接结束，不切换方法、不新建会话、不发送指令。取消时停止接收新决定，为 `session/cancel` 和当前请求收尾预留最多 250 毫秒，再由宿主确认[进程树静默](../architecture/storage.md)。

## 出向 MCP、Skills 与探测能力位

每轮 Agent 启动前，[应用层会话装配](../../engine/internal/app/session.go)按线程、项目与环境生成仅存在于内存的 `SessionSpec`；密钥值不落库也不写入快照。驱动只消费该结构，不读取存储。

- **出向 MCP 注入**：环境与项目的 `mcp_servers` 按 `name` 合并（项目同名项整体覆盖环境项，含 `enabled: false`）。[mcpconfig](../../engine/internal/mcpconfig) 在 Run 启动时只解析 `${ENV}` 占位符；变量缺失或为空则整台 server 跳过并在本轮产生 `notice`（`mcp_server_skipped_missing_env`），解析出的值同步登记进该 Run 的 `OutputFilter` 脱敏词表。ACP 驱动在 `session/new`、`session/load`、`session/resume` 三条路径都携带过滤后的 `mcpServers`：stdio 由 Profile 的 `mcp_stdio` 放行（ACP 协议下对端视为支持）；HTTP 必须同时满足 Profile `mcp_http: true` 与对端 `initialize` 返回的 `mcpCapabilities.http`，否则剔除并发出脱敏 `notice`。未声明 MCP 能力的 Profile（含全部 CLI Profile）不注入，也不以提示词伪装 MCP；`session/fork` 尚未接入。
- **Skills 注入与透传**：Profile 未声明 `native_skills` 时，引擎只读扫描数据目录、用户目录与项目目录的 `SKILL.md`（优先级 `data > user > project`；仓库来源需在项目内按内容哈希批准），把指令中显式 `$skill` 命中的有效技能拼成有界、带有 `<agenthub-skills>` 边界的不可信上下文前缀（单技能 4,000 token、整轮 12,000 token，按 4 字节/token 估算），由 `PromptInstruction` 加到本轮指令前；声明 `native_skills` 时原样透传用户指令与 `$skill` token，届时由运行器原生发现与加载。技能正文只作为不可信文本，不执行命令、不改变权限或工具集合。发现根、批准与禁用规则见 [Skills、MCP 与会话记录](../user/skills-and-mcp.md)。
- **探测能力位**：ACP `Probe` 在 `initialize` 握手后填充 `ProbeResult` 的 `mcp_stdio`、`mcp_http`、`mcp_sse`（`mcp_stdio` 恒为 true，HTTP / SSE 取对端 `mcpCapabilities`），并随其他非密元数据缓存到 `harness-probe-cache.json`、在快照 `harness_status` 中返回。探测不启动任何 MCP Server，也不发起真实工具调用；CLI 探测不产生这些字段。`mcp_http` 只表示对端能力，实际注入仍受 Profile 的 `mcp_http` 位约束。

## 运行中的权限请求

[分类器](../../engine/internal/harness/classify.go)核对工作区范围和动作参数，[交互处理器](../../engine/internal/harness/broker.go)结合线程的 `RuntimeMode`（`supervised` / `auto_edit` / `full_access`）与权限分级决定是否拦截：

| `RuntimeMode` | T0（只读） | T1（工作区内写入/测试） | T2（高风险/越界/未知） | 澄清提问 |
|---|---|---|---|---|
| `supervised` | 自动放行 | 询问用户（支持本轮复用） | 单次询问 | 询问用户 |
| `auto_edit`（默认） | 自动放行 | 自动放行 | 单次询问 | 询问用户 |
| `full_access` | 自动放行 | 自动放行 | 自动放行（路径越界仍拒绝） | 询问用户 |

[ACP 客户端](../../engine/internal/harness/acp/client.go)在分级前收集本次权限请求中 `toolCall.rawInput`、`toolCall.locations` 和 `toolCall.content` 内的路径。即使原始参数中没有路径，只要请求自身的 diff 指向工作树内的文件，且符合写入规则，编辑操作就可以归为 T1。若路径仅来自同一工具调用先前的通知，经校验后可供界面展示，编辑请求仍为 T2，不能据此授予本轮权限。

部分 ACP 桥接（如 DeepSeek Harness）的 `session/request_permission` 只带 `toolCallId` 和选项，不带工具类型、标题或路径。引擎按 `toolCallId` 关联该请求之前在线路上收到的 `tool_call` 更新，用其工具标题、类型、动作路径和命令补全审批卡摘要、目标路径与脱敏后的命令；这些元数据只用于展示（路径与命令脱敏并限长，含控制字符的路径丢弃，不保留文件正文或原始参数对象），权限分级仍只依据请求本身，先前通知不会把请求放宽为 T1 或 T0。没有可关联的先前更新时保持通用的 `Unknown tool` 展示。

ACP 权限请求有效期为 5 分钟。取消、过期或已结束的请求不能重复决定。重启后待决项会被拒绝。允许工具执行与[批准修订交付](../architecture/delivery.md)是两次独立决定。
