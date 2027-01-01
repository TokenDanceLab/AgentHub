# 接入 Agent 与 Bot

> 何时读：需要启用内置 Agent、选择模型与思考强度、添加自定义 ACP/CLI Bot、配置权限护栏或使用运行中排队续聊时读。

AgentHub 把所有 Agent 与 Bot 统一接到同一个对话与权限模型下。底层协议与配置文件规格见[Harness Profile 与 ACP 参考](../reference/harnesses.md)。

## 启用内置运行器

打开 **Settings → Agents**，列表会展示本机 `PATH` 中检测到的运行器。点击开关即可启用或隐藏：

| 运行器 | 协议 | 默认命令 | 常见登录方式 |
|---|---|---|---|
| Claude Code (`claude-acp`) | ACP | `claude-agent-acp` | `claude login` |
| Codex (`codex-acp`) | ACP | `codex-acp` | `codex login` |
| Antigravity (`agy`) | ACP | `agy acp` | `agy acp --login` |
| OpenCode (`opencode-acp`) | ACP | `opencode acp` | 随本地配置 |
| TokenDance Agent (`tdagent-acp`) | ACP | `tdagent acp` | 环境变量 `AGENT_BASE_URL` / `AGENT_API_KEY` |
| Pi (`pi`) | CLI | `pi -p --mode json {{prompt}}` | 本地 `~/.pi/agent/models.json` |

选择某个运行器后，点击单条刷新（或在输入框切换该运行器）会按需探测可用模型与思考强度，并结合本机已有配置显示规范模型名与厂商图标。

## 添加自定义 Agent / Bot

任意支持 ACP 或命令行参数的工具都可以直接接入，无需修改源码或重启应用：

1. 进入 **Settings → Agents**，点击 **Add custom agent**。
2. 填写唯一 ID、显示名、协议（`ACP` 或 `CLI`）、可执行程序路径与参数列表。
3. 如需透传密钥环境变量，在 `Auth env keys` 中只填写变量名（例如 `OPENAI_API_KEY`），真实密钥仍由本机运行环境提供，不写入数据库或日志。
4. 保存后即刻热生效，可直接在对话输入框的模型选择器中使用。

团队共享或多机复用配置时，也可以在启动时传入 `--harnesses <harnesses.json>`。

## 权限护栏（`RuntimeMode`）

每条会话都在输入框底部独立设定自主度，随时可调：

| 模式 | 只读操作 | 工作区内写入与测试 | 高风险 / 越界操作 | 澄清提问 |
|---|---|---|---|---|
| **Supervised** | 自动放行 | 询问确认（可本轮放行） | 每次询问 | 询问 |
| **Auto-edit**（默认） | 自动放行 | 自动放行 | 每次询问 | 询问 |
| **Full access** | 自动放行 | 自动放行 | 自动放行（仍拦截越界路径） | 询问 |

当运行器触发待确认操作时，审批卡片会固定停靠在输入框上方，给出明确的操作目标与决定按钮（**Approve once** / **Approve for run** / **Reject**）。对 T1 命令类请求，卡片额外提供 **Always allow in project**，记住该精确命令供同项目后续复用；点击 **Deny with feedback…** 可在拒绝时填写说明，非空说明会写入线程队列，待当前轮次正常结束后作为后续消息派发给 Agent。

## 排队追问与会话续接

- **运行中排队**：Agent 正在执行时输入框不锁定。直接输入并提交，消息进入当前会话的持久化队列，待本轮正常结束后自动依次派发；你随时可以编辑或取消尚未派发的队列项。若本轮因取消、失败或重启中断，队列会保留等待你确认。
- **会话续接（Resume / Fresh）**：支持续接的 ACP 运行器默认复用该会话上下文；需要清空上下文重新开始时，在输入框底部切换为 **Fresh** 即可。
- **历史回溯**：在空输入框按 `↑` / `↓` 可快速调出本会话发过的历史指令。
