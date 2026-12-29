# app/ — 前端 monorepo

AgentHub 的全部前端代码，pnpm workspace 管理。Go 后端在 `../server/`、`../daemon/`，桌面宿主由 MyGo（纯 Go）实现，跨语言契约在 `../api/`。

权威边界见 `../AGENTS.md`。

## 子包

| 目录 | 定位 |
|---|---|
| `web/` | `@agenthub/web`：Hub-only 浏览器工作台（Vite，5174） |
| `desktop-ui/` | `@agenthub/desktop`：MyGo Desktop 前端渲染器（Vite，5173） |
| `shared/` | `@agenthub/shared` SSOT：通用 UI、`hubClient`、transcript/composer/inspector、platform contract、design token |
| `workbench/` | `@agenthub/workbench`：端级工作台壳；依赖方向 workbench → shared 单向 |
| `test-config/` | 前端 coverage 契约 factory |
| `e2e/` | 真实栈 E2E spec（需 live Hub+Edge；非 PR required） |

## 常用命令

从仓库根或 `app/` 执行，根 `Makefile` 定义本地入口：

```bash
make fe-install   # pnpm install
make fe-dev       # Desktop Vite（Web 用 pnpm dev:web）
make fe-test      # 全部前端包（单 Vitest 进程）
make fe-typecheck # tsc --noEmit
make fe-build     # 构建 web + desktop-ui
make fe-lint      # eslint + stylelint
pnpm --dir app lint:boundaries   # 包依赖方向
```

设计 token 在 `shared/src/styles/` 与 `shared/src/designTokens.ts`（`--td-*`）；组件样式用 CSS Modules + OKLCH token。
