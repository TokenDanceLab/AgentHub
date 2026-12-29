# AgentHub Desktop UI (`app/desktop-ui/`)

`app/desktop-ui/` 是 AgentHub Desktop（MyGo 纯 Go 桌面壳 + React 19 前端）的渲染层入口，负责本地工作台、OIDC 登录、多端 IM、设置、Agent/Profile 管理、Diff/Preview/Approval 与本地 Daemon 状态展示。

## Boundary

```text
Desktop UI -> MyGo Host (desktop/) -> Embedded Daemon (daemon/embedded) -> Runtime Adapter -> CLI / SDK
```

- Desktop renderer 不直接启动 Agent CLI；执行由本地 `daemon` 和 MyGo host typed IPC（`src/host/desktopHost.ts` → `desktop/internal/host/`）承担。
- 本地执行不依赖远端 Server 登录；登录 Server 用于团队 IM、多端同步、远程查看/审批与设备中继。
- 认证状态机共享自 `../shared/src/api/auth/`；`src/api/hubAuth.ts` 只注入 Desktop Port（OS keyring、本地 loopback callback、系统浏览器跳转）。
- Desktop 与 Web 共享工作台、chat、transcript、composer、inspector 和 design tokens；不要在端内复制共享 UI。

## 本地优先入口

- Desktop 首屏直接显示“进入本地工作台”和“使用 OIDC 登录”；不启动 Server、不配置 OIDC 也可进入本地工作台。
- MyGo 宿主会自动启动内嵌 `daemon`。离线时入口只显示一条操作指引；仅当前目标为默认内嵌地址时，MyGo 模式才会原地启动/重试 `EdgeService.StartEdge`。纯 Vite 预览或通过 `edge_url` / localStorage / `VITE_DAEMON_URL` 指向的自定义目标只重新探测，需要先自行启动目标 Daemon。
- 账号登录用于团队 IM、多端同步与远程协作。登录失败或未登录不会阻塞本地入口。

## Source Map

| Area | Owner |
|---|---|
| Desktop shell | `src/AppShell.tsx` -> `src/App.tsx`（挂载 `@agenthub/workbench` 的 `AgentHubWorkbench`） |
| Platform adapter / diagnostics | `src/components/`, `src/api/` |
| Views and slots | 视图由共享工作台 `../workbench/src/`（`WorkbenchRoutes.tsx` 各 route view）承担；本包无 `src/views/` |
| State/hooks | `src/stores/`, `src/hooks/` |
| Native host bridge | `src/host/desktopHost.ts` → 仓库根 `desktop/`（Go + MyGo shell） |
| Shared UI/workbench/chat | `../shared/src/ui/`, `../workbench/src/`, `../shared/src/chatview/` |

## Local Preview

Start Local Edge when testing online local execution:

```bash
go run ./daemon/cmd/agenthub-daemon --addr 127.0.0.1:3210 --agent-default claude-acp --dev
```

Start Desktop renderer:

```bash
corepack pnpm --dir app/desktop-ui install --ignore-scripts
corepack pnpm --dir app/desktop-ui dev
```

`vite.config.ts` owns strict port `5173`.

## Desktop Shell (MyGo)

```bash
# Go shell unit tests + build (pure Go, CGO_ENABLED=0)
cd desktop && CGO_ENABLED=0 go test ./... -count=1
cd desktop && CGO_ENABLED=0 go build ./cmd/agenthub-desktop

# Renderer + shell together:
# 1. start Vite dev server in app/desktop-ui (port 5173)
# 2. build the renderer, copy app/desktop-ui/dist into desktop/internal/frontend/dist
# 3. point the shell at the dev server with AGENTHUB_DESKTOP_DEV_URL=http://127.0.0.1:5173
#    or run the binary that embeds the built dist/.
```

`pnpm build` 仅构建前端资源；在仓库根目录运行 `make fe-build && make build-desktop` 可构建内嵌前端与 `daemon/embedded` 的纯 Go 单二进制桌面应用。

## Verification

```bash
corepack pnpm --dir app/desktop-ui typecheck
corepack pnpm --dir app/desktop-ui test:ci
```

## Links

- Root README: [../../README.md](../../README.md)
- API contract: [../../api/README.md](../../api/README.md)
- AgentHub Daemon: [../../daemon/README.md](../../daemon/README.md)
- AgentHub Server: [../../server/README.md](../../server/README.md)
- Architecture: [../../docs/architecture.md](../../docs/architecture.md)
