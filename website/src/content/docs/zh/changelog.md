---
title: 更新日志
description: 本页记录公开官网、文档系统和 AgentHub 产品线的高层开发节点。具体实现提交、tag 和验证证据仍以 AgentHub 仓库的 release notes 与 roadmap 为准。
category: project
order: 5
updated: 2026-06-18
keywords:
  - AgentHub changelog
  - release notes version history
  - AgentHub project
  - open source

relatedDocs:
  - roadmap
ogImage: og.png
---

# 更新日志

本页记录公开官网、文档系统和 AgentHub 产品线的高层开发节点。具体实现提交、tag 和验证证据仍以 AgentHub 仓库的 release notes 与 roadmap 为准。

## 2026 年 6 月

### 文档系统刷新

- 2026-06-09：新增使用 Cookbook 文档，覆盖本地只读审查、可审查 diff、runtime adapter 对比、失败 run 排查、团队任务准备、飞书/Lark 任务准备、docs 发布和证据模板，并同步 docs 导航、metadata、搜索、sitemap、`llms.txt`、README inventory 和测试。
- 2026-06-09：新增身份与登录文档，说明 TokenDance ID 跳转、callback/return path、浏览器状态、Hub 授权边界、登录 UI 规则和故障分流，并同步 docs 导航、metadata、搜索、sitemap、`llms.txt`、README inventory 和测试。
- 2026-06-09：补充当前证据表、标准 run-scoped event 词汇、飞书/Lark 应用设置清单、公开产品部署状态、adapter 示例警示，以及系统支持、端口冲突、本地优先数据处理、issue 反馈等 FAQ。
- 2026-06-09：继续补齐 Quickstart、Feishu/Lark、API 与事件、排障指南、产品状态、路线图、设计系统、FAQ 和对比分析；新增 mock run 预期输出、Feishu/Lark 公开安全 payload、API 稳定性矩阵、错误码排障表、能力边界矩阵和文档设计规则，并同步 docs 侧栏、TOC、metadata、搜索索引和 `llms.txt`。
- 2026-06-09：继续深化系统架构、API 与事件、配置和部署页，补充职责/数据归属矩阵、运行模式、授权矩阵、分页/幂等指导、feature flag 口径、发布证据模板和文档完整性门禁。
- 2026-06-09：深化文档首页、产品状态、路线图、安全边界、对比分析、FAQ 和适配器契约页，补充读者路径、证据字段、动作级授权、公开安全凭据示例、adapter 稳定性边界、旧部署排查和 IM payload 边界。
- 2026-06-09：清理公开 SEO surface，为嵌入式 Desktop demo 和 OIDC callback 标记 noindex，补充 About 本地化 metadata，并脱敏 demo 用户和链接数据。
- 2026-06-09：新增 Web 工作台和 Run 生命周期页面，并同步中文路由、metadata、侧栏、TOC、搜索索引、sitemap、README inventory 和 `llms.txt`。
- 2026-06-09：新增数据与隐私和贡献指南页面，并同步中文路由、metadata、侧栏、TOC、搜索索引、sitemap、README inventory 和 `llms.txt`。
- 2026-06-09：新增安装与本地环境、Desktop UI 参考、Agent Profile、团队协作和 FAQ 页面，并同步中文路由、metadata、侧栏、TOC、搜索索引、sitemap、README inventory 和 `llms.txt`。
- 2026-06-09：新增产品状态、术语表、设计系统和部署页面，并同步中文路由、侧栏、TOC、搜索索引、sitemap 和 `llms.txt`。
- 2026-06-09：新增 Desktop 使用手册、Hub 与 Edge、运维 Runbook，并同步中文路由、侧栏、TOC、搜索索引、sitemap 和 `llms.txt`。
- 2026-06-09：新增工作流文档，覆盖本地运行、可审查 diff、团队协作、远程路由、飞书/Lark 任务、adapter 开发、发布证据和状态词。
- 2026-06-09：扩展快速上手，补充 mock-first Local Edge 校验、真实 runtime 切换、第一次运行证据和 Hub/Web 接入顺序。
- 2026-06-09：重写系统架构主线，将 Desktop、Local Edge、Hub Server、Web、TokenDance ID 和 Integration Gateway 的职责分开，移除旧版 IM-first 拓扑。
- 2026-06-09：扩展配置页，补充 runtime profile 示例、环境变量归属和 secret 发布边界。
- 2026-06-09：扩展 API 与事件，补充 Hub/Edge 请求示例、WebSocket 连接示例、event envelope、错误码、安全边界和 schema 来源。
- 2026-06-09：扩展排障和发布检查，补充 health check、端口检查、静态导出检查和 TokenDance 根治理命令。
- 将公开文档扩展为核心概念、产品状态、术语表、工作流、安装与本地环境、Desktop 使用手册、Desktop UI 参考、快速上手、配置、系统架构、Hub 与 Edge、Web 工作台、Agent Profile、团队协作、Run 生命周期、适配器、API 与事件、飞书/Lark 集成、设计系统、安全边界、数据与隐私、运维 Runbook、部署、排障指南、FAQ、发布检查、贡献指南、路线图、对比分析和更新日志。
- 重建 docs 搜索索引，让搜索结果对齐当前 Hub / Edge / Desktop / Web 边界，不再使用旧版 IM-only 文案。
- 增加明确的交付状态说明，把可预览链路和仍在开发的功能分开。
- 移除公开文档页的外部编辑入口。
- 为 MDX 文档启用 GFM 表格渲染。
- 同步更新 `llms.txt` 和 `sitemap.xml`。

### 官网与设计系统对齐

- 持续围绕 TokenDance Blue、浅色优先玻璃质感、紧凑导航和 Desktop-style mock preview 打磨 AgentHub Home。
- 登录入口保持为 TokenDance ID 跳转，不再作为本地密码登录页。

## 2026 年 5 月

### 产品开发记录

AgentHub 产品线持续推进以下方向：

- Desktop + Local Edge 本地预览链路。
- Hub/Edge 分层，分别承载身份会话、设备、路由、执行、artifact 和审计。
- 面向 Claude Code、Codex、OpenCode 和自定义引擎的 runtime adapter 方向。
- Web 工作台作为 Hub-backed 协作界面预览。
- 飞书/Lark 作为协作入口，生产事件入口和账号绑定仍在开发中。

具体实现提交、tag 和验证证据请以 AgentHub 仓库 release notes 与 roadmap 为准。
