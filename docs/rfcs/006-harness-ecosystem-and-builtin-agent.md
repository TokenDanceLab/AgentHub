# RFC-006 · Harness 生态深化与内置 Agent 提案

> 何时读：评估内置 `tdagent` 运行器方案或主流 Harness 深度适配判据时读；当前接入规范见 [harnesses.md](../reference/harnesses.md)。

- **状态**：Draft（讨论稿，未排期）
- **关联文档**：[运行器接入参考](../reference/harnesses.md) · [RFC-002 历史背景](002-harness-drivers-and-process-tree.md)

本提案讨论两个方向的后续演进：一是将可选的第一方 `tdagent`（基于 TokenDance Agent SDK）作为多进程内置运行器随单二进制分发，降低零配置上手门槛；二是按实测缺口渐进评估各主流 Harness 的深度适配。

## 1. 可选内置 `tdagent` 的设计原则

- **仓库归属与协议缝隙**：现阶段第一方 `tdagent` 留在 `agent-sdk-go/cmd/tdagent` 作为轻量参考 ACP Harness 随 SDK 共演化，暂不单开独立仓库；未来若因完整交互式 TUI、插件/MCP 生态与独立发行节奏拆出独立 `TokenDance Agent` 产品仓，AgentHub 仍沿同一 ACP 协议缝隙对接，不引入额外兼容层。
- **单二进制、多进程隔离**：宿主通过受信任的自身绝对路径拉起子命令（如 `agent acp`），继续复用 `engine/internal/proc` 进程树监督与 `engine/internal/harness/acp` 驱动，保证子进程崩溃或失控时可独立强杀而不影响宿主和其他 Work。
- **不替代外部 Harness**：继续保留外部 `tdagent-acp` 与所有第三方 Harness（Codex、Claude Code、OpenCode、Antigravity、Pi、DeepSeek Harness 等）；新增内置身份时与外部配置明确区分，禁止静默切换运行器或跨协议续接。
- **凭据与工具边界**：仅按需注入所选模型的环境变量，密钥不进参数、日志、工作树与会话快照；任何写文件或工具执行接入前均须走 `InteractionBroker` 审批与路径边界检查。

## 2. 各 Harness 后续适配观察路线

当前所有内置运行器共用 `acp` 与 `cli` 两套通用驱动。以下为后续按真实日常使用反馈评估的深化方向（不预设排期）：

| Harness | 当前接入方式 | 后续观察方向 | 启用判据 |
|---|---|---|---|
| **TokenDance Agent** | `tdagent acp`（外部 ACP） | 可选单二进制内置入口，复用 ACP | 跨平台体积、启动耗时与权限/续接兼容达标 |
| **Codex** | `codex-acp`（ACP） | 保留 ACP，按需评估原生 App Server 适配 | 实证在会话恢复、审批或事件保真度上有显著收益 |
| **Claude Code** | `claude-agent-acp`（ACP） | 保持 ACP 为主，必要时评估独立适配进程 | 出现 ACP 明确缺口且不引入 Go 制品对 Node 的硬依赖 |
| **OpenCode** | `opencode acp`（ACP） | 保持 ACP，按需评估原生服务 API | 出现可复现的模型选择、历史或事件缺口 |
| **Antigravity** | `agy`（ACP） | 保持 ACP | 按实际发布版本持续核对启动参数、握手与续接 |
| **Pi** | `pi -p --mode json`（CLI） | 保留 JSON CLI，按需插拔交互式 RPC 驱动 | 验证多轮会话、取消与工具事件退出语义 |
| **DeepSeek Harness** | `dsh`（文本 CLI） | 保持 CLI，待上游支持 ACP 后补充 ACP Profile | 上游版本实测握手通过，文本模式不伪造交互审批 |
