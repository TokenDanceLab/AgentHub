# AgentHub Web (`app/web/`)

`app/web/` 是 AgentHub 浏览器端工作台，负责登录后的团队 IM、项目视图、远程查看/审批、Agent/Profile 展示和 Web 预览；实际代码执行由配对的 `daemon/` 完成。

## Boundary

```text
Web UI -> AgentHub Server (server/) -> Device Relay -> AgentHub Daemon (daemon/) -> Runtime Adapter
```

- Web 不直接启动 Codex/OpenCode/Claude Code，也不直连本机 Daemon。
- Web 只通过 Server session、REST/WS 与设备路由访问执行能力；无会话时展示 OIDC 登录页。
- 默认 CSP 的 `img-src` 仅放行 `'self' data: blob:`；若自托管部署使用独立外部头像域，可在部署层 `nginx.conf` 中按精确 origin 追加。
- Web 使用同源 HttpOnly browser session（`__Host-agenthub_session`）与 `X-Hub-CSRF`，不把 session token 存进 `sessionStorage`。
- OIDC Provider 只由 `server/` 在服务端对接；Web 不持有上游 OIDC token，登录成功后只使用服务端会话。
- 认证状态机共享自 `../shared/src/api/auth/`；`src/api/hubAuth.ts` 只注入 Web Port（`/auth/account/callback` 回调路由与浏览器跳转）。

## Source Map

| Area | Owner |
|---|---|
| App entry | `src/main.tsx` -> `src/App.tsx`（挂载 `@agenthub/workbench` 的 `AgentHubWorkbench`） |
| Platform adapter / workbench 数据映射 | `src/platform/`（`webPlatform.ts`、`useWebWorkbenchModel.ts`、`webWorkbenchProjects.ts` 等） |
| Hub client / queries | `src/api/`（`hubClient.ts`、`hubAuth.ts`、各 `*Queries.ts`） |
| Auth/UI components | `src/components/`（`AuthPage`、`StartConversationModal` 等） |
| State/hooks | `src/stores/`, `src/hooks/` |
| i18n | `src/i18n/`, `src/i18n/README.md` |
| Shared UI/workbench/chat | `../shared/src/ui/`, `../workbench/src/`, `../shared/src/chatview/` |

Shared components must come from `app/shared/`; do not copy Desktop/shared UI locally in Web.

## Current Routes

Web 没有 react-router 路由表：`App.tsx` 只渲染 `AgentHubWorkbench`，页面/分区切换由工作台内部状态驱动（`../workbench/src/WorkbenchRoutes.tsx`：chats、agents、contacts、devices、docs、projects、settings、tasks、usage 等视图）。新增页面放进 workbench shell，不恢复独立页面原型。

## Local Preview

```bash
corepack pnpm --dir app/web install --ignore-scripts
corepack pnpm --dir app/web dev --host 127.0.0.1
```

`vite.config.ts` owns strict port `5174`. Desktop Vite uses `5173`.

## Verification

```bash
corepack pnpm --dir app/web typecheck
corepack pnpm --dir app/web build
corepack pnpm --dir app/web test:e2e:stubbed-hub
corepack pnpm --dir app lint
```

## Links

- Root README: [../../README.md](../../README.md)
- API contract: [../../api/README.md](../../api/README.md)
- Architecture: [../../docs/architecture.md](../../docs/architecture.md)
- Shared package: [../shared/README.md](../shared/README.md)
