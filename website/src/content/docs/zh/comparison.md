---
title: AgentHub 与其他方案对比
description: 本页说明 AgentHub 与相邻工具的产品方向差异，不表示表中所有 AgentHub 能力都已经生产可用。
category: project
order: 4
updated: 2026-10-23
keywords:
  - AgentHub vs alternatives
  - AI agent platform comparison
  - AgentHub project
  - open source

relatedDocs:
  - roadmap
  - concepts
ogImage: og.png
---

# AgentHub 与其他方案对比

本页说明 AgentHub 与相邻工具的产品方向差异，不表示表中所有 AgentHub 能力都已经生产可用。

> [!NOTE]
> AgentHub Desktop、Web、Hub Server 和 Edge Server 正在活跃开发。飞书/Lark 生产集成、Remote/Cloud Edge、完整 Web + Hub + Edge 路由仍在开发中。

## AgentHub 与其他方案对比

| 能力 | AgentHub 方向 | LibreChat | OpenCode | Claude Code | Codex CLI |
|---|---|---|---|---|---|
| 主要界面 | Desktop/Web 工作台，面向 IM 协作扩展 | Chat UI | 终端 | 终端 | 终端 |
| 多 Agent 工作流 | Profile、runtime adapter、编排和审查流 | Subagent / assistant | 单 CLI 流程 | 单 CLI 流程 | 任务树 / CLI 流程 |
| Diff 审查 | 工作台 diff 与审批 UX | Artifact | 终端/文件 | 终端/文件 | 终端/文件 |
| 本地执行 | Desktop + Local Edge | 服务端聊天应用 | 本地 CLI | 本地 CLI | 本地 CLI |
| 团队可见性 | Hub、审计、IM event 正在开发 | 聊天历史 | 本地日志/文件 | 本地日志/文件 | rollout/session 日志 |
| Runtime 模型 | Claude Code、Codex、OpenCode、自定义 adapter 方向 | 模型/provider plugin | 内置 runtime | Claude 专用 CLI | OpenAI CLI |
| 自托管方向 | Hub + Edge 分层 | Docker/server | CLI | CLI | CLI |
| 公开 SDK 状态 | Adapter 契约成型，公开包未稳定 | App/plugin 生态 | CLI/tool hooks | SDK beta / CLI 集成 | 配置和 CLI 集成 |

AgentHub 是围绕现有 agent runtime 构建的协调层，不替代这些 runtime 本身。设计重点是共享工作台状态、可见审批、标准化事件，以及先支持本地执行、再扩展团队协作的 Hub/Edge 边界。

这个对比关注产品形态，不做功能打分。CLI 更适合快速个人任务，聊天 UI 更适合通用对话；当工作需要围绕多个 agent runtime 建立状态、审查、路由和审计时，AgentHub 才有意义。

## 选择指南

| 你的需求 | 更合适的方向 | 原因 |
|---|---|---|
| 单人临时修一个文件 | 直接使用 Claude Code、Codex 或 OpenCode CLI | 启动快，状态只属于本地终端 |
| 长期维护多个 Agent runtime | AgentHub Desktop + adapter contract | 需要统一 profile、事件、审批、diff 和失败态 |
| 团队想看任务进度和审查结果 | AgentHub Hub/Web 方向 | 需要 session、project、device、audit 和 shared review |
| 只是想要通用聊天或知识库对话 | LibreChat 或其他聊天 UI | 聊天 UI 更适合 provider/model 聚合和通用问答 |
| 需要从飞书/Lark 创建任务 | AgentHub integration 方向，但当前仍开发中 | IM 入口需要账号绑定、卡片 action、异步队列和 Hub task |

## AgentHub 不打算取代什么

- 不取代 Claude Code、Codex、OpenCode 等 runtime。AgentHub 通过 adapter 使用它们。
- 不取代 TokenDance Gateway。模型 API key、provider routing、quota 和 billing 仍属于 Gateway。
- 不取代 TokenDance Account。身份、第三方登录和账号绑定仍由 TokenDance Account 负责。
- 不取代 GitHub PR 审查。AgentHub 可以整理 diff、artifact 和建议，但最终代码审查仍应进入项目的正常 PR 流程。

## 对比时的证据要求

公开页面如果说 AgentHub 在某个维度更适合团队协作，需要能给出对应证据：

| 维度 | 需要证据 |
|---|---|
| Desktop 工作台 | 当前 Desktop 截图、主题/语言联动、mock 与真实 UI 对齐 |
| Runtime adapter | 事件样例、错误码、真实 CLI 的 smoke 或 conformance 证据 |
| Hub/Web 协作 | Hub session、device routing、Web review 状态、audit 截图 |
| 飞书/Lark | webhook/card callback、queue、binding、失败态证据 |
| Remote/Cloud Edge | device proof、workspace allowlist、target authorization、relay/provisioning |

## 什么时候使用 AgentHub

适合 AgentHub 的场景：

- 需要贴近本机文件系统和 runtime 进程的 Desktop 工作台。
- 需要 Hub-backed Web 界面承载协作、审查、设备路由和审计。
- 希望把多个 runtime adapter 放在同一套产品语义里。
- 未来希望让飞书/Lark 创建任务、展示进度并收集审批。

如果只需要一个私人的终端会话，直接使用原 CLI 更简单。

不要把 AgentHub 当成 provider 账号、第三方登录或模型凭据的来源。TokenDance Account 负责身份，TokenDance Gateway 负责模型 API key，本地 runtime CLI 仍保留自己的认证配置。
