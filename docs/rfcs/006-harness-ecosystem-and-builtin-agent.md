# RFC-006 · Harness 生态深化与内置 Agent 提案

> 何时读：评估内置 `tdagent` 运行器方案、通用 ACP/CLI 协议边界、或主流 Harness 深度适配判据时读；当前接入规范见 [harnesses.md](../reference/harnesses.md)。

- **状态**：Draft（讨论稿，未排期）
- **进展注记**：独立第一方产品仓 `TokenDanceLab/tokendance-code`（`tokendance acp`）现已作为官方第一方 ACP 运行器（`tokendance-code`）经标准进程隔离 ACP 缝隙接入，不导入其内部 Go 包；原有 `tdagent-acp`（`tdagent acp`）继续完整保留以兼容既有配置。
- **关联文档**：[运行器接入参考](../reference/harnesses.md) · [RFC-007 ADE 重塑](archive/007-project-thread-ade-model.md) · [RFC-002 历史背景](archive/002-harness-drivers-and-process-tree.md)

本提案讨论两个方向的后续演进：一是将可选的第一方 `tdagent`（基于 TokenDance Agent SDK）作为多进程内置运行器随单二进制分发，降低零配置上手门槛；二是确立多 Harness 接入的长期工程铁律与渐进深化判据。

## 1. 可选内置 `tdagent` 的设计原则

- **仓库归属与协议缝隙**：现阶段第一方 `tdagent` 留在 `agent-sdk-go/cmd/tdagent` 作为轻量参考 ACP Harness 随 SDK 共演化，暂不单开独立仓库；未来若因完整交互式 TUI、插件/MCP 生态与独立发行节奏拆出独立 `TokenDance Agent` 产品仓，AgentHub 仍沿同一 ACP 协议缝隙对接，不引入额外兼容层。
- **单二进制、多进程隔离**：宿主通过受信任的自身绝对路径拉起子命令（如 `agent acp`），继续复用 `engine/internal/proc` 进程树监督与 `engine/internal/harness/acp` 驱动，保证子进程崩溃或失控时可独立强杀而不影响宿主和其他 Thread。
- **不替代外部 Harness**：继续保留外部 `tdagent-acp` 与所有第三方 Harness（Claude Code、Codex、DeepSeek、Antigravity、Pi、OpenCode 等）；新增内置身份时与外部配置明确区分，禁止静默切换运行器或跨协议续接。
- **凭据与工具边界**：仅按需注入所选模型的环境变量，密钥不进参数、日志、工作树与会话快照；任何写文件或工具执行接入前均须走 `InteractionBroker` 审批与路径边界检查。

## 2. 多 Harness 接入的长期工程铁律

参考多运行器控制面（如 T3 Code）的跨驱动实测教训，AgentHub 的 Harness 层坚持以下边界：

- **通用 ACP 严格守规范，禁写第三方特判**：共享 `acp` 驱动面向所有通用 ACP 运行器严格遵循 ACP 规范——禁止在共享驱动中为非第一方 Agent 写 `agent_id` 分支、私有 RPC 或读取第三方 CLI 本地私有历史/凭据。上游偏离规范或缺失能力时，通过能力位优雅降级并推动上游修复。
- **能力与权限声明必须诚实**：只暴露运行器原生真正支持的能力（续接、交互审批、模型选择等）与 `RuntimeMode`；**绝不靠静默代答审批来伪造运行器原生不支持的权限模式**，不支持的存储档位显式降级到 `supervised`。编排层与 UI 只读能力位，禁止按运行器名字做业务分支。
- **App ID 为主、按实例隔离**：会话与运行历史始终以 AgentHub 自身 ID 为主索引，运行器原生会话 ID 仅作外部引用；同一驱动配置多个实例/账号时各自隔离状态与凭据，剥离未显式授权的环境密钥。
- **被动健康探针**：后台探测只检查可执行入口或无副作用握手，严禁在探针阶段拉起真实会话、启动 MCP 服务器、执行仓库钩子或触发交互登录流。

### 跨驱动已知陷阱清单（验收必测项）

1. **懒广播配置项**：部分运行器在会话打开或首轮执行后才广播可用模型/选项；未提供的历史选项应跳过而非直接报错。
2. **早取消（Early Stop）**：在运行器确认接收 prompt 前发取消可能被忽略或卡死会话，取消需配合进程树监督兜底。
3. **后台工作晚于主 Turn 结束**：子代理或后台工具回调可能在主输出结束后到达；每条终态路径（完成、取消、异常、进程退出）都必须结算所有挂起工具调用与待决交互。
4. **配额/限流错误独立分类**：模型限流或额度耗尽应识别为独立错误类别（附带重置时间，如有），避免混同通用运行失败。
5. **软链接工作区规范路径**：在带符号链接或不同盘符大小写的路径下，工作区规范路径须与运行器 `cwd` 保持一致。

## 3. 各 Harness 后续适配观察路线

当前所有内置运行器共用 `acp` 与 `cli` 两套通用驱动，模型发现与本地配置读取已收口至 `ProviderAdapter`，并支持经设置页即时注册 `custom_harnesses`（见[运行器接入参考](../reference/harnesses.md)）。以下为后续按真实日常使用反馈评估的深化方向（不预设排期）：

| Harness | 当前接入方式 | 后续观察方向 | 启用判据 |
|---|---|---|---|
| **TokenDance Code** | `tokendance acp`（官方第一方 ACP） | 沿标准进程隔离 ACP 缝隙演进，不导入内部 Go 包 | 独立仓发布节奏、权限与续接兼容达标 |
| **TokenDance Agent** | `tdagent acp`（外部 ACP，兼容保留） | 可选单二进制内置入口，复用 ACP | 跨平台体积、启动耗时与权限/续接兼容达标 |
| **Claude Code** | `claude-agent-acp`（ACP） | 保持 ACP 为主，必要时评估独立适配进程 | 出现 ACP 明确缺口且不引入 Go 制品对 Node 的硬依赖 |
| **Codex** | `codex-acp`（ACP） | 保留 ACP，按需评估原生 App Server 适配 | 实证在会话恢复、审批或事件保真度上有显著收益 |
| **DeepSeek Harness** | `dsh`（文本 CLI） | 保持 CLI，待上游支持 ACP 后补充 ACP Profile | 上游版本实测握手通过，文本模式不伪造交互审批 |
| **Antigravity** | `agy`（ACP） | 保持 ACP | 按实际发布版本持续核对启动参数、握手与续接 |
| **Pi** | `pi -p --mode json`（CLI） | 保留 JSON CLI，按需插拔交互式 RPC 驱动 | 验证多轮会话、取消与工具事件退出语义 |
| **OpenCode** | `opencode acp`（ACP） | 保持 ACP，按需评估原生服务 API | 出现可复现的模型选择、历史或事件缺口 |
