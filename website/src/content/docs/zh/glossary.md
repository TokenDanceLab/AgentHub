---
title: 术语表
description: 阅读 AgentHub 文档、issue 和发布记录时使用本术语表。目标是让产品、runtime、身份和部署术语保持精确。
category: getting-started
order: 6
updated: 2026-10-23
keywords:
  - AgentHub glossary terms
  - AgentHub technical vocabulary
  - AgentHub documentation
  - 聊天式工作台
  - AI agent platform

relatedDocs:
  - concepts
  - architecture
ogImage: og.png
---

# 术语表

阅读 AgentHub 文档、issue 和发布记录时使用本术语表。目标是让产品、runtime、身份和部署术语保持精确。

## 产品面

| 术语 | 含义 |
|---|---|
| AgentHub Desktop | 本地工作台，用来发起、审查和批准本地 workspace 内的 Agent run |
| AgentHub Web | Hub-backed 协作界面，面向 project、session、review、device 和 audit |
| Hub Server | 产品协作边界，负责身份 session、项目成员、路由策略和审计 |
| Edge Server | 执行边界，负责 workspace 策略、runtime adapter、run lifecycle、diff、artifact 和 preview |
| Local Edge | 运行在用户本地文件系统和 CLI runtime 附近的 Edge Server |
| Remote/Cloud Edge | 未来 Edge target，尚未通用可用；需要设备身份、授权、relay/provisioning 和审计证据 |

## Runtime 术语

| 术语 | 含义 |
|---|---|
| Agent Profile | 面向用户的配置，描述 agent 角色、能力、runtime 绑定和策略 |
| Runtime Adapter | 执行集成，用来启动和观察 Claude Code、Codex、OpenCode 或自定义 runtime |
| Run | 某个 task 在 workspace 和 runtime profile 下的一次执行尝试 |
| Event | Edge、Hub、adapter 或集成入口发出的归一化消息 |
| Artifact | run 捕获的输出，例如文件 preview、diff、terminal 摘录或生成报告 |
| Approval | 写入、shell、网络、apply、commit 或 publish 前的用户或策略决策 |

## 身份与凭据

| 术语 | 含义 |
|---|---|
| TokenDance Account | TokenDance 产品族共享身份提供方 |
| OIDC | 产品通过 TokenDance Account 完成认证的 OpenID Connect 流程 |
| Product session | TokenDance Account 认证后由 AgentHub Hub Server 签发的产品 session |
| TokenDance API key | TokenDance Gateway 的模型 API 凭据，不是浏览器登录 token |
| Provider key | 上游模型 provider 凭据，必须保存在服务端或本地 secret store |
| Feishu/Lark binding | 飞书/Lark tenant/user context 与 TokenDance Account 身份的映射 |

## 集成术语

| 术语 | 含义 |
|---|---|
| Integration Gateway | 飞书/Lark webhook、card、H5/workbench 和队列的服务端边界 |
| `card.action.trigger` | 飞书/Lark 卡片回调，需要快速响应，并把耗时任务异步入队 |
| Hub-backed Web | 通过 Hub 读写的 Web 界面，不直接访问 Local Edge |
| Device routing | Hub 把 task 映射到授权 Edge target 的决策 |

## 发布术语

| 术语 | 含义 |
|---|---|
| Static export | 构建生成的静态文件输出，用于公开站点 |
| Release worktree | 登记为构建、打包、部署来源的 clean repo-local worktree |
| Cache-busting smoke | 使用版本 query 的线上 URL 检查，避开浏览器或边缘缓存 |
| Discovery files | `robots.txt`、`sitemap.xml` 和 `llms.txt` |
| Visual QA | 桌面/移动、主题、语言、mock、文档和溢出的截图与交互检查 |

## 相关页面

- [产品状态](/zh/docs/product-status)
- [系统架构](/zh/docs/architecture)
- [Hub 与 Edge](/zh/docs/hub-edge)
- [安全边界](/zh/docs/security)
