---
title: 身份与登录
description: AgentHub 的历史身份集成与应用会话边界；托管应用已下线。
category: getting-started
order: 12
updated: 2026-10-23
keywords:
  - AgentHub identity login
  - TokenDance Account OIDC authentication
  - AgentHub documentation
  - 聊天式工作台
  - AI agent platform

relatedDocs:
  - configuration
  - security
ogImage: og.png
---

# 身份与登录

AgentHub 的托管应用已下线。下文描述此前验证过的 TokenDance Account 身份集成，并不表示仍有可用的托管登录入口。Hub Server 作为 confidential OIDC 依赖方，在服务端交换授权码，将验证后的 issuer 与 subject 映射到 AgentHub 本地用户。

## 登录

1. 打开独立配置的 AgentHub 应用实例。
2. 在应用中选择 TokenDance Account 登录。
3. 使用 Account 当前提供的方式完成验证，返回 AgentHub。
4. Hub 签发自己的会话，并检查产品权限。

产品网站提供文档与安装指南，不发起 OIDC、不接收授权码、不存储 access/refresh token，也不与应用共享会话。网站保留的登录和注册 URL 说明下线状态并链接至本地安装文档。已退役的 TokenDance ID issuer 不再用于登录。

Account 注册遵循邀请策略。第三方登录按钮只在 Account 已启用并配置对应 provider 时显示，设计文档中的 provider 名称不代表该方式已经开放。

## 会话与退出

Account 身份验证与 AgentHub 会话分别管理。Account token 留在 Hub Server，不作为模型 API key。当前 Web 客户端把 Hub 自己的 refresh token 保存在标签页级浏览器存储中，并提供内存 fallback；它不是 HttpOnly cookie BFF。

在 AgentHub 退出会撤销 Hub 会话。本集成尚未实现 RP-initiated Account logout 和 Account back-channel logout，因此 Account 侧退出或停用不能被当作已有 Hub 会话已立即全部失效。

## 权限

Hub 管理会话、项目、团队和产品动作的访问权限。本地执行还需要被授权的 Edge target、workspace policy 和必要审批。完成登录不会授予任意文件或进程访问权限。

飞书/Lark 属于独立的协作集成。规划中的账号映射与事件处理不会使飞书成为另一个身份权威。

## 排障

- 登录未完成时，从应用重新发起，不使用收藏的 callback URL。
- Account 拒绝注册时，检查邀请与当前开放的登录方式。
- 应用返回权限错误时，检查 Hub 会话以及该动作所需的权限。
- issue 和截图不携带授权码、会话 token、provider 原始响应或 client secret。

相关说明：[安全边界](/zh/docs/security)、[数据与隐私](/zh/docs/data-privacy)、公开的 [Account 接入指南](https://account.tokendancelab.com/developers)。
