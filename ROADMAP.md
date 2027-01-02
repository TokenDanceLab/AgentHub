# AgentHub Roadmap

> 从单机多 Agent 工作台，到流畅的跨线程协作与跨设备续接。

[Architecture](docs/architecture.md) · [Design proposals](docs/rfcs/README.md) · [Issues](https://github.com/TokenDanceLab/agenthub/issues)

## Now · Multi-Agent Workbench

目标：用一个工作台高效驱动本机编码智能体，让上下文在 Agent 与线程之间自然流动。

- **多 Agent 并行编排**：在同一工作台里运行 Claude Code、Codex、Antigravity、Pi、DeepSeek Harness、TokenDance Code（标准 ACP 接入）与自定义 ACP / CLI Agent，跨项目与任意文件夹并行推进任务。
- **无感切换与上下文流动**：输入区直接切换 Agent 无感续接（Handoff）、任意回答一键分叉（Fork）与带回原线程（Merge-back）、`@ / $ #` 四符号引用与一键「发送到线程…」、运行中原子排队、跨线程持久历史全文检索，以及按线程增量刷新与 SSE `since`/`reset` 补读。
- **轻量委派与协作 MCP**：`/delegate` 派发子任务（共享目录或独立 Worktree）、主线程内联查看与回收结果，多路委派结果汇总与完成后自动唤醒，并提供 6 工具协作 MCP（`agenthub mcp --collab`）供 Agent 同源协作。
- **Skills、MCP 与原生桌面体验**：复用 `SKILL.md` 与外部 MCP 服务，实时 Diff、文件与富文档预览，以及 MyGo 原生高 DPI 桌面体验与跨平台打包。

## Next · v0.1.0 稳定基线

目标：把本地工作台与 `TokenDance Code` 的联调磨到日常重度可用，再进入跨设备方向。

- **真实双二进制回归与体感收口**：`agenthub` 引擎驱动真实 `tokendance acp` 的端到端回归（多轮流式、审批同意与拒绝、运行中取消、重启恢复、Diff 交付）常态化，失败回合恢复与长输出提示等边角修净。
- **跨平台桌面打包与发布闭环**：macOS / Linux 原生桌面壳验收与自动安装器发布。

## Later · Cross-Device & Multi-Environment ([RFC-005](docs/rfcs/005-remote-access-and-evolution.md))

目标：从任意设备接入自己的工作环境，并逐步支持团队协作。

- **多设备续接**：在手机、平板或第二台电脑上跟进线程、查看输出并回复审批。
- **本地与远程环境切换**：在个人电脑、远程开发机和云沙箱之间切换，线程、设置与权限互不混用。
- **可选的团队协作**：设备配对与撤销、端到端加密中继，以及可选的共享频道与多人 `@Agent` 协作。
