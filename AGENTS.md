# AGENTS.md — AgentHub 项目规则

> 项目规则的唯一入口。人类快速上手见 README.md；架构见 docs/architecture.md；模块细节以源码与 owner 文档为准。

## 事实源与阅读顺序

1. 维护者当前指令。
2. 本文件：硬边界、工作流、验证纪律。
3. GitHub issue/PR：任务、进度与验收证据。
4. `api/`、`docs/architecture.md`、`docs/architecture/auth-identity.md`：契约与架构事实。
5. 其他 owner 文档。

动态状态现场重读，不依据历史记录、提交信息或本地缓存推断。

## 产品与 3-Stack 架构

AgentHub 是 IM 优先的多 Agent 协作工作台：真人与 AI Agent 在共享会话/群聊中协作，围绕 Diff、Preview、Approval、Artifact 完成工作。

- **Go 1.27.3+ 后端与桌面宿主**
  - `server`: 控制面（OIDC、会话、IM、路由 outbox、审批、审计），**永不执行模型 Turn**。
  - `daemon`: 数据面（本地项目、Thread、Run、CLI/SDK adapter、Git Worktree 隔离、SQLite 事件存储、产物）；本地执行不依赖 `server`。
  - `pkg`: `server`/`daemon` 共享 Go 包，经 `go.work` 联编。
  - `desktop`: MyGo 纯 Go（`CGO_ENABLED=0`）桌面宿主，同进程内嵌 `daemon/embedded`；原生 WebView + typed Go↔TS IPC 承担 OIDC loopback（`127.0.0.1:53682`）、OS keyring、白名单文件访问与托盘。
- **React 19 + TypeScript + Vite（`app/`）**
  - `app/web`: Server-only 浏览器工作台；不直连本地 Daemon 或 raw runtime。
  - `app/desktop-ui`: MyGo 桌面前端（Vite :5173）。
  - `app/shared` 与 `app/workbench`: 共享 UI/契约与端级壳；依赖方向仅 workbench → shared（由 `app/eslint.boundaries.config.mjs` 阻塞）。
  - 通用 UI 只在 `app/shared/src/ui`；`app/shared/src/hub/hubClient.ts` 是 Server REST/WS 唯一 SSOT，平台 hubClient 只能做薄胶水；shared 禁止 import workbench。
  - Desktop renderer 不获得 raw process 权限；原生宿主能力走 `desktop` typed IPC，本地执行数据面经内嵌 `daemon` 的本机 loopback HTTP/WS。
- **契约（`api`，SSOT）**：`api/openapi.yaml`、`api/events.md`、`api/dispatch.md`、`api/conventions.md`。自有 REST JSON + typed WebSocket 是产品契约；MCP/A2A/AG-UI 只做 capability mapping。

## 硬边界

- Hub 是控制面、不执行模型 Turn；Edge 是数据面并产生证据；调度/审批/重试由确定性状态机承担。
- Hub→Edge 交付走 outbox：可重试、幂等、可审计（ack/retry/dead-letter）；接收侧在进程内去重窗口与持久任务身份约束下避免重复拉起第二个 run owner。
- 授权遵循 task-scoped / per-action 最小代理权；secret 不进入 agent context/sandbox/日志；出站 HTTP 统一 timeout、拒 redirect、TLS 校验、正文上限。
- 登录通过标准 OIDC Provider（`AGENTHUB_ACCOUNT_OIDC_*`）接入：OIDC 只证明身份，业务授权由 `server` 本地 membership/resource/action 决定。
- 上游 OIDC token / ID token / client secret 只留在 `server` OIDC service；**上游 OIDC token 不能作为服务端 REST/WS bearer**。
- Hub REST/WS 只接受 Hub HS256 native session 或同源 HttpOnly browser session；浏览器用 X-Hub-CSRF，Desktop 用 native token + OS keyring。
- 已配对 Edge 使用独立设备凭据（仅 `/edge/device/*` middleware）；产品 session 与 Edge API JWT 不可互换。
- 禁止提交 .env、token、cookie、私钥、证书、真实服务器/内网信息、用户数据或敏感日志；示例只用占位符。
- stub/demo/fixture/readiness-only 不得冒充真实登录、真实模型/API、packaged Desktop 或生产发布。
- 机器门禁映射以 `docs/governance/verifier-map.md` 为准；不新增无 CI 执行点的门禁。

## 验证

- 后端：`make test`（Edge+Hub，short）；集成 `make test-server-integration`；fixture E2E `make e2e-local`。
- 前端：`make fe-typecheck`、`make fe-test`、`make fe-build`；包边界 `pnpm --dir app lint:boundaries`。
- Desktop（MyGo 纯 Go）：`make test-desktop`、`make build-desktop`。
- 文档/契约：`python scripts/verify/verify-doc-ssot.py`、`python scripts/verify/verify-openapi-contract.py`；收尾 `git diff --check`。
- 性能/泄漏路径按 behavior test + `make bench` 取证；结论必须绑定实际命令。
- 异步测试用项目等待工具/测试框架，不用裸 sleep；禁止无保护力测试（复制实现 switch、只测常量、mock 被测函数本身）。
- 未跑到的层级标注 pending/skipped；fixture/stub 不得冒充真实登录、真实模型执行或打包结果。
- 完整映射见 `docs/governance/verifier-map.md`。

## Git / PR

- 从最新 origin/master 起分支；worktree 固定在 `.worktrees/`，一个 worktree 同时只允许一个写 agent。
- 并行任务写集不重叠；共享写集先集成到短 integration 分支，最终只开一个 PR。
- master 禁直接 push；所有变更走 PR，只允许 Squash and merge；一个 PR 一个主题。
- 提交与 PR 标题用 Conventional Commits：`type(scope): 摘要`（破坏性变更用 `type(scope)!:` 或 `BREAKING CHANGE:`）。
- 架构代际统一沿用 `v2`，发布版本号严格走 SemVer `v0.x.y[-rc.N]`（annotated tag，用 `scripts/release/bump-version.py` 同步前端 5 个包版本）；不建常驻 `develop`，线上热修先合 `master` 再按需 `cherry-pick -x` 到短命 `release/v0.<minor>` 分支。
- 不在共享分支 force-push；个人分支因 rebase/amend 需要更新时只用 `--force-with-lease`。
- PR 写清验收证据与未跑项；合并后清理分支/worktree。
- 不依据历史推断分支/CI 状态；以 GitHub + git 为准。
- 依赖更新配置唯一在 `.github/renovate.json`。

## 文档纪律

- 规则只写本文件；不要创建 CLAUDE/CODEX/GEMINI/CURSOR 等第二套根规则。
- 人类入口：`README.md` → `docs/developer-quickstart.md` → `docs/architecture.md`；稳定裁决在 `docs/decisions.md`。
- 修改稳定规则、协议、目录职责时同步对应 owner 文档与 verifier；不在多个常驻文件复制同一事实。
- 模块 README 只写入口、边界与验证命令；不堆叠历史 backlog。
