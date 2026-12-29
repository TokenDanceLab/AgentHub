# AgentHub Desktop

最后更新：2026-10-19

`app/desktop/` 是 AgentHub Desktop（MyGo 纯 Go 桌面壳 + React renderer）的入口，负责本地工作台、Hub 登录、多端 IM、设置、Agent/Profile 管理、Diff/Preview/Approval 和 Local Edge 可见状态。

## Boundary

```text
Desktop UI -> Local Edge Server -> Agent Runtime adapter -> Claude Code / Codex / OpenCode
```

- Desktop renderer 不直接启动 Agent CLI；执行由 Local Edge 和 MyGo host typed API（`src/host/desktopHost.ts` → `desktop-shell/internal/host/`）承担。
- 本地执行不依赖 Hub 登录；Hub 登录用于云端 IM、多端同步、远程查看/审批、设备路由和中继。
- Hub 认证状态机（OIDC PKCE、token 生命周期、refresh fallback、logout 清理）共享自 `../shared/src/api/auth/`；`src/api/hubAuth.ts` 只注入 Desktop Port（OS credential store、本地 loopback callback server、系统浏览器跳转）。
- Desktop/Web 共享工作台、chat、transcript、composer、inspector 和 design contract；不要复制 shared UI。
- Vite renderer 证据不等于 packaged Desktop。sidecar、sqlite、icon、installer、WebView2 等打包结论必须走 packaged-release 或 approved-real 证据。

## Source Map

| Area | Owner |
|---|---|
| Desktop shell | `src/AppShell.tsx` -> `src/App.tsx`（挂载 `@agenthub/workbench` 的 `AgentHubWorkbench`） |
| Platform adapter / diagnostics | `src/components/`, `src/api/` |
| Views and slots | 视图由共享工作台 `../workbench/src/`（`WorkbenchRoutes.tsx` 各 route view）承担；本包无 `src/views/` |
| State/hooks | `src/stores/`, `src/hooks/` |
| Native host bridge | `src/host/desktopHost.ts` → 仓库根 `desktop-shell/`（Go + MyGo shell） |
| Shared UI/workbench/chat | `../shared/src/ui/`, `../workbench/src/`, `../shared/src/chatview/` |

## Local Preview

Start Local Edge when testing online local execution:

```bash
go run ./edge-server/cmd/agenthub-edge --addr 127.0.0.1:3210 --agent-default claude-acp --dev
```

Start Desktop renderer:

```bash
corepack pnpm --dir app/desktop install --ignore-scripts
corepack pnpm --dir app/desktop dev
```

`vite.config.ts` owns strict port `5173`.

## Desktop Shell (MyGo)

```bash
# Go shell unit tests + build (pure Go, CGO_ENABLED=0)
cd desktop-shell && CGO_ENABLED=0 go test ./... -count=1
cd desktop-shell && CGO_ENABLED=0 go build ./cmd/agenthub-desktop

# Renderer + shell together:
# 1. start Vite dev server in app/desktop (port 5173)
# 2. build the renderer, copy app/desktop/dist into desktop-shell/internal/frontend/dist
# 3. point the shell at the dev server with AGENTHUB_DESKTOP_DEV_URL=http://127.0.0.1:5173
#    or run the binary that embeds the built dist/.
```

`pnpm build` only builds the renderer. The native shell lives in repository-root `desktop-shell/` (Go bindings in `desktop-shell/internal/host/`). Packaged-release claims require separate packaging evidence.

## Verification

```bash
corepack pnpm --dir app/desktop typecheck
corepack pnpm --dir app/desktop test:ci
corepack pnpm --dir app/desktop test:e2e:chat-flow
```

Local Edge smoke:

```powershell
Invoke-RestMethod http://127.0.0.1:3210/v1/health
Invoke-RestMethod http://127.0.0.1:3210/v1/agents
```

Real E2E, Visual QA, observed-local, approved-real, and packaged-release evidence must be labelled by actual command and `real_tested`; fixture/stub runs cannot claim real login or packaged output.

## Links

- Root README: [../../README.md](../../README.md)
- API contract: [../../api/README.md](../../api/README.md)
- Edge Server: [../../edge-server/README.md](../../edge-server/README.md)
- Hub Server: [../../hub-server/README.md](../../hub-server/README.md)
- Architecture: [../../docs/architecture.md](../../docs/architecture.md)
