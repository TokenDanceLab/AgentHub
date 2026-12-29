---
title: 贡献指南
description: AgentHub 迭代很快，所以贡献不仅要看代码质量，也要守住产品边界。本页说明如何选择工作、提交什么证据，以及如何避免把开发中的产品想法写成公开上线承诺。
category: project
order: 1
updated: 2026-10-23
keywords:
  - AgentHub contributing guide
  - open source contribution workflow
  - AgentHub project
  - open source

relatedDocs:
  - roadmap
  - design-system
ogImage: og.png
---

# 贡献指南

AgentHub 迭代很快，所以贡献不仅要看代码质量，也要守住产品边界。本页说明如何选择工作、提交什么证据，以及如何避免把开发中的产品想法写成公开上线承诺。

## 选择工作流

| 工作流 | 适合的第一步 | 先读 |
|---|---|---|
| Docs 和公开站点 | 修正过期口径、补路由证据、完善截图、更新 `llms.txt` | 产品状态、发布检查、部署 |
| Desktop UI | 调整布局、状态、图标、主题/语言行为、视觉 QA | Desktop 使用手册、Desktop UI 参考、设计系统 |
| Runtime adapter | 规范 event、失败态、approval gate、artifact metadata | Agent Profile、Run 生命周期、适配器契约 |
| Hub/Web | 完善 Hub-backed review surface、session state、project routing、audit view | Hub 与 Edge、Web 工作台、团队协作 |
| 飞书/Lark | 卡片、事件入口、异步队列、TokenDance Account 绑定 | 飞书/Lark 集成、安全边界 |
| 安全/隐私 | 清理 secret 漂移、澄清凭据、脱敏证据 | 安全边界、数据与隐私 |

如果功能跨多个产品，先查 TokenDance workspace 治理文档，再开大范围改动。产品页面要和跨仓库设计、身份、i18n、公开入口规则保持一致。

## 本地开发循环

AgentHub Home：

```powershell
pnpm install
corepack pnpm --filter @tokendance-site/hub exec astro check
corepack pnpm --filter @tokendance-site/hub test
corepack pnpm --filter @tokendance-site/hub lint
corepack pnpm check:release-ready
```

AgentHub 产品仓库按该仓库 README 和 AGENTS 指令执行。测试真实 Claude Code、Codex 或 OpenCode runtime 前，先用 mock runtime 跑通。

## 文档改动

每个新增 docs route 都需要：

- 英文和中文 Markdown 页面，slug 保持一致。
- 在 sidebar 配置中注册导航。
- 添加页面 metadata 和 TOC 条目。
- 在搜索索引中添加搜索正文。
- 确认动态 sitemap 路由覆盖双语 URL，`lastmod` 来自 docs frontmatter。
- 在生成的 `llms.txt` 路由源中添加链接和当前状态说明。
- 更新 README route inventory 和 changelog。
- 重要公开承诺页面需要测试或 visual QA route 覆盖。

实现尚未通用可用时，使用"开发中"、"可预览"或"契约成型"。不要把 roadmap 工作改写成已完成产品行为。

## UI 改动

UI 工作遵守共享 TokenDance 设计契约：

- 主品牌色使用 TokenDance Blue `var(--td-plum)`。
- 保持 light-first、紧凑、工具型界面。
- 避免旧紫色渐变、无关彩色条、过重 hover 阴影和死黑 footer。
- 通用 UI 用 lucide 图标；AI/runtime 品牌图标优先用 LobeHub icons。
- 校验 Desktop mock 的主题、语言、hover、selected state 和 reduced-motion 行为。
- 可见 UI 改动通过 `corepack pnpm visual:qa` 或
  `corepack pnpm check:release-ready` 留存桌面和移动截图。

## Runtime 和 API 改动

Runtime 和 API 工作应保持 event 与 approval 语义：

- 发送可版本化 event，包含稳定 id 且不含 secret。
- Artifact 和 diff 使用相对路径。
- 区分 runtime unavailable、permission denied、timeout、schema validation、approval rejection 和 target offline。
- Web 保持 Hub-backed，不能直接访问 Local Edge 或本地文件。
- 区分 TokenDance Account session、TokenDance API key 和 provider credential。

## PR 证据

提交最小但完整的证据：

| 改动 | 证据 |
|---|---|
| Docs route | scoped Hub test/build 输出、渲染路由、sitemap/llms 检查 |
| 公开 UI | scoped Hub lint/test/build 输出、visual QA artifact、桌面/移动截图 |
| Runtime adapter | focused unit/integration 输出、脱敏 event sample、失败态证据 |
| Hub/Web | auth/session 证据、route permission 证据、degraded-state 证据 |
| 飞书/Lark | challenge/signature 处理、3 秒卡片响应、异步队列证据、绑定失败 UX |

## Review Checklist

请求 review 前：

- 改动文件对应一个清晰工作流。
- 产品状态口径保守，并与产品状态页一致。
- 公开文档不含私有路径、secret、provider key、原始日志或真实用户数据。
- zh/en 公开承诺语义一致。
- 新路由进入 navigation、search、sitemap、`llms.txt` 和 README inventory。
- 视觉改动有 `corepack pnpm visual:qa` 或 `corepack pnpm check:release-ready` artifact 路径。
- 开发中能力如实标注。

## 相关页面

- [产品状态](/zh/docs/product-status)
- [设计系统](/zh/docs/design-system)
- [数据与隐私](/zh/docs/data-privacy)
- [发布检查](/zh/docs/release-checklist)
- [更新日志](/zh/docs/changelog)
