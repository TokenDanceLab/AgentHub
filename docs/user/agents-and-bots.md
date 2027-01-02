# 接入 Agent 与 Bot

> 何时读：需要启用内置 Agent、选择模型与思考强度、添加自定义 ACP/CLI Agent、设定自主权限或使用运行中排队续聊时读。

以 Claude Code 为例，完整流程是：打开 **Settings → Agents**，启用 `Claude Code (claude-acp)` → 回到对话输入框选择该 Agent 和模型 → 发送任务。需要确认权限时，卡片会出现在输入框上方。

## 启用内置运行器

**Settings → Agents** 会列出本机 `PATH` 中检测到的运行器。点击开关即可启用或隐藏：

| 运行器 | 协议 | 默认命令 | 常见登录方式 |
|---|---|---|---|
| Claude Code (`claude-acp`) | ACP | `claude-agent-acp` | `claude login` |
| Codex (`codex-acp`) | ACP | `codex-acp` | `codex login` |
| Antigravity (`agy`) | ACP | `agy acp` | `agy acp --login` |
| OpenCode (`opencode-acp`) | ACP | `opencode acp` | 随本地配置 |
| TokenDance Code (`tokendance-code`) | ACP | `tokendance acp` | 环境变量 `TOKENDANCE_BASE_URL` / `TOKENDANCE_API_KEY` |
| Pi (`pi`) | CLI | `pi -p --mode json {{prompt}}` | 本地 `~/.pi/agent/models.json`，或由启动环境提供 `ANTHROPIC_API_KEY` 等 provider 环境变量 |
| DeepSeek Harness (`dsh`) | ACP | `dsh --profile acp` | 登录 DeepSeek Harness，或配置 `~/.dsh/settings.yaml` |

选择某个运行器后，点击单条刷新（或在输入框切换该运行器）会按需探测可用模型与思考强度，并结合本机已有配置显示模型名与厂商图标。CLI 运行器的探测只检查可执行文件与本地配置，不启动交互式会话。

运行器和检查以当前操作系统用户身份执行，请只启用可信程序。配置文件格式与能力位见 [Harness Profile 与 ACP 接入](../reference/harnesses.md)。

## 添加自定义 Agent

支持 ACP 或命令行参数的工具都可以接入，无需修改源码或重启应用：

1. 进入 **Settings → Agents**，点击 **Add custom agent**。
2. 填写唯一 ID、显示名、协议（`ACP` 或 `CLI`）、可执行程序路径与参数列表。例如 ACP 工具填写 `npx` 与对应的 ACP 参数。
3. 如需透传密钥环境变量，在 `Auth env keys` 中只填变量名（例如 `OPENAI_API_KEY`）；变量值由本机运行环境提供，不写入数据库或日志。
4. 保存后立即生效，可在输入框的模型选择器中使用。

团队共享或多机复用配置时，也可以在启动时传入 `--harnesses <harnesses.json>`。

## 自主权限（`RuntimeMode`）

每条会话在输入框底部独立设定自主度，随时可调。

以下权限分级适用于支持 ACP 交互权限请求的运行器（Claude Code、Codex、Antigravity 等 ACP 运行器）。CLI 运行器（如 `pi` 或自定义 CLI）以非交互方式运行，不会弹出逐次审批卡片，其文件访问范围由运行模式和操作系统用户权限决定。

| 模式 | 只读操作 | 工作区内写入与测试 | 高风险 / 越界操作 | 澄清提问 |
|---|---|---|---|---|
| **Supervised** | 自动放行 | 询问确认（可本轮放行） | 每次询问 | 询问 |
| **Auto-edit**（默认） | 自动放行 | 自动放行 | 每次询问 | 询问 |
| **Full access** | 自动放行 | 自动放行 | 自动放行（越界路径仍拒绝） | 询问 |

运行器触发待确认操作时，审批卡片固定停靠在输入框上方，给出操作目标与决定按钮（**Approve once** / **Approve for run** / **Reject**）。对 T1 命令类请求，卡片额外提供 **Always allow in project**，记住该精确命令供同项目后续复用；点击 **Deny with feedback…** 可在拒绝时填写说明，非空说明会写入线程队列，待当前轮次正常结束后作为后续消息派发给 Agent。

## 排队追问与会话续接

- **运行中排队**：Agent 执行时输入框保持可用。提交的消息进入当前会话的持久化队列，本轮正常结束后按顺序自动派发；你可以编辑或取消尚未派发的队列项。本轮因取消、失败或重启中断时，队列保留等待你确认。
- **会话续接（Resume / Fresh）**：支持续接的 ACP 运行器默认复用该会话上下文；需要清空上下文重新开始时，在输入框底部切换为 **Fresh**。
- **历史回溯**：在空输入框按 `↑` / `↓` 调出本会话发过的历史指令。
