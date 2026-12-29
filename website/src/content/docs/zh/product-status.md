---
title: 产品状态
description: AgentHub 公开状态地图，区分已上线的官网/文档、可本地预览的产品链路，以及仍在开发中的能力。
category: getting-started
order: 2
updated: 2026-10-23
keywords:
  - AgentHub capability status
  - AgentHub development progress tracker
  - AgentHub documentation
  - 聊天式工作台
  - AI agent platform

relatedDocs:
  - overview
  - roadmap
ogImage: og.png
---

# 产品状态

AgentHub 是自用的多智能体协作项目。产品网站、运行中的应用和本地开发预览分别提供不同能力。

## 当前入口

| 界面 | 当前范围 |
|---|---|
| [产品网站](https://hub.tokendancelab.com/) | 产品介绍、双语文档与安装指南；不保存网站认证会话 |
| AgentHub 托管应用 | 已下线；本地开发环境见[安装指南](/zh/docs/installation) |
| [源码与发行版](https://github.com/TokenDanceLab/AgentHub) | 源码、发行产物与具体版本的变更 |
| Desktop 界面示意稿 | 使用合成数据的交互示例，独立于运行中的应用 |

原托管 Web 应用下线前曾验证 Account 登录和私聊路径。这项结果不覆盖所有 Edge、打包 Desktop 或 Mobile 流程。当前会话与退出限制见[身份与登录](/zh/docs/identity-login)。

## 开发中的界面与集成

| 组件 | 范围 |
|---|---|
| Desktop + Local Edge | 本地执行与审查；使用所选版本的安装指南和检查项 |
| Runtime adapter | 对接受支持的 Agent CLI，兼容范围见 adapter contract |
| Mobile | 开发和 fixture 验证面，尚未证明与 Desktop 完整对等 |
| 飞书/Lark | 规划中的协作集成，与 Account 登录分别管理 |
| Remote/Cloud Edge | 受控远程执行的设计与开发，不提供任意 workspace 访问 |
| 第三方 Adapter SDK | 尚未公布通用稳定市场或兼容 SLA |

本地文件访问需要被授权的 Edge 和 workspace policy。Account 身份、Hub 权限、模型 API key 分别管理。

## 选择使用路径

使用运行中的应用进行 Hub 会话。本地 Agent 执行从[安装](/zh/docs/installation)和[快速开始](/zh/docs/quickstart)进入，再验证所选 runtime 与 workspace。规划见[路线图](/zh/docs/roadmap)，访问边界见[安全说明](/zh/docs/security)。

界面示意稿或一次 Web 登录成功，不代表运行保障、数据留存承诺或跨平台流程已经全部验证。
