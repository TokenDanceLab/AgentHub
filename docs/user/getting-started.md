# 3 分钟上手 AgentHub

> 何时读：首次安装或打开 AgentHub，想快速打开目录、接上第一个 Agent 并发出第一条指令时读。

下面用最短路径启动 AgentHub、接入本机已有的 Agent，并在任意文件夹里完成第一轮任务。不需要预先配置 Git 仓库或云端账号。

## 1. 启动工作台

任选一种入口：

- **下载发行包**：前往 [GitHub Releases](https://github.com/TokenDanceLab/agenthub/releases) 下载对应平台压缩包并核对 `SHA256SUMS`。解压后 Windows 直接打开 `agenthub-desktop.exe`，Linux 运行 `./agenthub serve --allow "<目录路径>"`。
- **从源码启动**：按[开发快速上手](../developer-quickstart.md#workbench-demo)构建内嵌前端后，Windows 运行 `go run ./shell`，Linux/macOS 运行 `go run ./engine/cmd/agenthub serve --allow "<目录路径>"`。
- **先体验离线演示**：不操作本机目录时，在桌面端欢迎页或 `Ctrl+K` 命令面板点击 **Try offline demo**；浏览器模式在解压目录运行 `agenthub.exe demo`（Linux 为 `./agenthub demo`）。

## 2. 打开任意工作目录

点击左侧栏的 **Open folder**（或欢迎页入口）选择目录：

- **普通文件夹**（论文、文档、CSV/Excel、素材）：打开即可对话，右侧 **Files** 面板可预览目录内文件。
- **代码仓库或多仓父目录**：自动识别 Git 信息，显示实时 **Changes** 差异视图，可选择 `Local` 或独立 `Worktree` 运行。
- **Scratch 临时区**：不绑定磁盘目录，直接新建会话即可在受管临时目录里开始。

## 3. 接入并选择你的 Agent

引擎启动时不会启动任何运行器子进程。按需启用本机已安装的 Agent：

1. 打开 **Settings → Agents**，启用已安装的运行器（如 TokenDance Code、Claude Code、Codex、Antigravity、Pi、DeepSeek Harness），或点击 **Add custom agent** 添加自定义 ACP / CLI Agent。
2. 回到对话输入框，选择 Agent、模型与思考强度。对应 CLI 尚未登录时，工作台会提示终端登录命令（例如 `claude login`、`codex login`）。

## 4. 发送指令与查看结果

1. 在输入框描述目标，例如：

   ```text
   阅读 README 和 docs/README.md，列出过时的链接并给出修改建议。
   ```

   输入 `@` 可模糊引用工作区文件，输入 `/` 可打开命令菜单（`/files`、`/diff`、`/checks`、`/new`、`/settings`、`/agents`、`/stop`）。
2. 发送后，工具调用与推理过程收拢进可滚动的工作日志。Agent 运行期间仍可继续输入，下一条追问会进入队列。
3. 打开右上角检查器，在 **Files**（Git 项目还有 **Changes**）中查看修改结果与文档、PDF、表格、图片产物。需要审批的操作会显示在输入框上方的权限卡中。

## 5. 脚本与外部集成

命令行 `agenthub run`、`thread` 子命令、退出码，以及把内置 MCP 注册到外部 Agent 的命令见[本机 HTTP 与 SSE API](../reference/local-api.md#cli)。

## 下一步

- 启用内置 Agent、收藏模型与调整自主权限：[接入 Agent 与 Bot](agents-and-bots.md)
- 多目录、`@file`、附件与文件预览：[工作区与文件预览](workspaces-and-files.md)
- Git Worktree、检查与分支交付：[Git 工作树与交付](git-and-delivery.md)
- 编写 `SKILL.md` 与配置 MCP Server：[Skills、MCP 与会话记录](skills-and-mcp.md)
