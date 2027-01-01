# 3 分钟上手 AgentHub

> 何时读：首次安装或打开 AgentHub，想快速打开目录、接上第一个 Agent 并发出第一条指令时读。

本指南带你用最短路径启动 AgentHub、接入已有 Agent，并在任意文件夹中完成第一轮任务。不需要预先配置 Git 仓库或云端账号。

## 1. 启动工作台

按你的使用方式任选一种启动入口：

- **下载发行包**：前往 [GitHub Releases](https://github.com/TokenDanceLab/agenthub/releases) 下载对应平台压缩包并核对 `SHA256SUMS`。解压后 Windows 直接打开 `agenthub-desktop.exe`，Linux 运行 `./agenthub serve --allow "<目录路径>"`。
- **从源码启动**：按[开发快速上手](../developer-quickstart.md#workbench-demo)构建内嵌前端后，Windows 运行 `go run ./shell`，Linux/macOS 运行 `go run ./engine/cmd/agenthub serve --allow "<目录路径>"`。
- **先体验离线演示**：不想动本机目录时，可在桌面端欢迎页或 `Ctrl+K` 命令面板点击 **Try offline demo**（已发布的 `v0.1.0-rc.1` 压缩包请运行包内 `Desktop Demo.cmd` 或 `./agenthub demo`）。

## 2. 打开任意工作目录

点击左侧栏的 **Open folder**（或欢迎页入口），选择任意目录即可开始：

- **普通文件夹**（写文档、整理论文、分析 CSV/Excel、策划或创作素材）：打开即可直接对话，右侧 **Files** 面板可随时预览目录内的文件。
- **代码仓库或包含多个子仓的父目录**：打开后自动识别 Git 信息，解锁实时 **Changes** 差异视图与独立 Worktree 并行能力。
- **临时草稿（Scratch）**：只想快速聊个想法，无需选目录，直接点新建会话即可在受管临时区启动。

## 3. 接入并选择你的 Agent

AgentHub 不会在启动时私自拉起后台进程。按需启用你本机已安装的 Agent：

1. 点击左下角 **Agents** 或设置图标，打开 **Settings → Agents**。
2. 勾选已安装的运行器（如 Claude Code、Codex、Antigravity、Pi、TokenDance Agent），或点击 **Add custom agent** 添加任意自定义 ACP / CLI Bot。
3. 回到对话底部的输入框，选择 Agent、模型与思考强度。如果对应 CLI 尚未登录，工作台会提示对应的终端登录命令（例如 `claude login`、`codex login`）。

## 4. 发送指令与查看产物

1. 在输入框直接描述目标；输入 `@` 可模糊引用工作区内的文件，输入 `/` 可调用快捷命令（如 `/files`、`/changes`、`/settings`）。
2. 发送后，工具调用与推理过程自动收纳进可滚动的工作日志，避免刷屏。Agent 执行期间你仍可继续输入，把下一条追问加入队列。
3. 点击右上角检查器按钮打开 **Files**（或 Git 项目的 **Changes**），直接查看修改结果与文档/PDF/表格/图片产物。

## 下一步

- 配置自定义 Bot、收藏模型与调整自主权限：[接入 Agent 与 Bot](agents-and-bots.md)
- 了解多目录管理、Scratch 与文件预览能力：[工作区与文件预览](workspaces-and-files.md)
- 使用 Git Worktree 并行开发、运行检查与一键交付分支：[Git 工作树与交付](git-and-delivery.md)
