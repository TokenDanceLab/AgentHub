# AgentHub Roadmap

> 从单机多 Agent 工作台，到流畅的跨线程协作与跨设备续接。

[Architecture](docs/architecture.md) · [Design proposals](docs/rfcs/README.md) · [Issues](https://github.com/TokenDanceLab/agenthub/issues)

## Now · Multi-Agent Workbench

目标：用一个工作台高效驱动本机编码智能体，覆盖日常开发的完整闭环。

- **多 Agent 并行编排**：在同一工作台里运行 Claude Code、Codex、OpenCode、Antigravity、Pi、TokenDance Agent 与自定义 ACP / CLI Agent，跨项目与任意文件夹并行推进任务。
- **快速上下文与 Agent 切换**：每条线程独立选择 Agent、模型、思考强度与自主权限，切换上下文不丢现场，运行中也能把后续指令排入队列。
- **Skills 与 MCP**：复用 `SKILL.md` 技能，接入外部 MCP 服务，让不同 Agent 共享同一套工作流与工具。
- **流畅的审阅与交付**：实时 Diff、文件与富文档预览、Git worktree 隔离与受控分支交付。
- **原生桌面体验**：MyGo 原生桌面宿主打包，与浏览器工作台保持一致。

## Next · Fluid Context & Cross-Thread Collaboration ([RFC-008](docs/rfcs/008-session-primitives-open-skills-dual-mcp.md))

目标：让上下文在 Agent 与会话之间自由流动，多个线程协同完成同一件事。

- **会话 Handoff**：线程中途切换 Agent 时携带已有上下文，长会话可以平滑迁移到另一个模型。
- **线程 Fork**：从任意历史节点分叉探索不同方案，不影响原线程。
- **完整持久历史**：重启后保留完整对话与运行记录，支持全局搜索与导出。
- **跨线程委派与通信**：线程之间异步委派任务并回传结果，并行 Agent 可以分工协作、清晰交接。

## Later · Cross-Device & Multi-Environment ([RFC-005](docs/rfcs/005-remote-access-and-evolution.md))

目标：从任意设备接入自己的工作环境，并逐步支持团队协作。

- **多设备续接**：在手机、平板或第二台电脑上跟进线程、查看输出并回复审批。
- **本地与远程环境切换**：在个人电脑、远程开发机和云沙箱之间切换，线程、设置与权限互不混用。
- **可选的团队协作**：设备配对与撤销、端到端加密中继，以及可选的共享频道与多人 `@Agent` 协作。
