# 部署与 CI

> 主架构：[architecture.md](../architecture.md) · 身份：[auth-identity.md](auth-identity.md) · 规则与 verifier 映射：[../governance/verifier-map.md](../governance/verifier-map.md)

## 本地端口

| 服务 | 端口 |
|---|---:|
| Hub API | 8080 |
| Hub admin / pprof / metrics | 6060 |
| PostgreSQL 18.6 | 5432 |
| Redis 7 | 6379 |
| Desktop Vite | 5173 |
| Web Vite | 5174 |
| Local Edge | 3210 |
| Desktop OIDC loopback callback | 53682 |

Docker Compose 宿主机端口默认只绑 `127.0.0.1`（裸机直接运行 `agenthub-server` 主 HTTP 服务默认监听 `:${AGENTHUB_SERVER_PORT}`）；远程调试需显式配置网络与防火墙，不能暴露默认开发密码或 admin 端口。

## 仓库内部署资产

| 资产 | 用途 |
|---|---|
| `docker-compose.yml` | 本地开发：PostgreSQL、Redis、Hub Server |
| `deployments/production/docker-compose.yml` | 仓内自托管生产参考模板（唯一 in-repo 模板；实际运维拓扑由外部运维配置管理） |
| `deployments/production/.env.example` | 生产 env 占位模板 |
| `server/deployments/` | Hub 镜像 Dockerfile、entrypoint、README |
| `scripts/verify/verify-deployment-shape.py` | 部署形状 SSOT（fail-closed） |

`verify-deployment-shape.py` 拒绝：`server/deployments/` 下的 compose 文件，或 `deployments/production/` 的第二份手维护 compose。

本地启动顺序：`redis` healthcheck → `server` → entrypoint 校验 `AGENTHUB_DB_PASSWORD` 与 `AGENTHUB_JWT_SECRET` 非空 → `config.Load`/`Validate` → `InitDB` → `RunMigrations`（自动执行 `server/migrations/*.up.sql`）→ `InitRedis` → `app.Run`。

## 必填与安全环境变量

| 变量 | 必填 | 说明 |
|---|---|---|
| `AGENTHUB_DB_HOST` / `_PORT` / `_USER` / `_PASSWORD` / `_NAME` | 是 | 生产 `PG_HOST` 只写主机不带端口；端口走 `PG_PORT`（默认 5433）；生产 `PG_SSLMODE=require` |
| `AGENTHUB_JWT_SECRET` | 是 | ≥32 字符且不在弱密钥 blocklist；`change-me-production*` / `dev-secret-change-in-production*` 被拒 |
| `AGENTHUB_REDIS_HOST` / `_PORT` | 是 | Hub cache/session |
| `AGENTHUB_ACCOUNT_OIDC_ISSUER_URL` / `_CLIENT_ID` / `_CLIENT_SECRET` / `_REDIRECT_URI` | production 是 | OIDC Provider 公开 issuer、confidential client 与主 callback |
| `AGENTHUB_ACCOUNT_OIDC_ALLOWED_REDIRECT_URIS` | 否 | 逗号分隔的额外精确 callback |
| `AGENTHUB_BROWSER_SESSION_ORIGIN` / `_REDIRECT_URI` / `_POST_LOGOUT_REDIRECT_URI` | Web cookie lane 是 | 精确同源 origin、登录 callback、固定 logout callback |
| `AGENTHUB_BROWSER_SESSION_SECURE` / `_TTL` | 默认 `true` / `12h` | 生产不可关 Secure；TTL 1–24h，无滑动续期 |
| `AGENTHUB_AUTH_FAIL_CLOSED` | 生产必填（显式） | Redis 故障时 access jti 黑名单检查拒绝（401），防止已吊销 JWT 复活 |
| `AGENTHUB_RATE_LIMIT_FAIL_OPEN` | 否（生产建议 `false`） | 非认证限流 Redis 故障时：`true` 放行并写警告头；`false` 返回 503 `rate_limit_unavailable` |

行为补充：`/client/auth/*` 认证路径在 Redis 故障时始终 fail-closed；正常限流命中返回 429 `rate_limited` + `Retry-After`；WS 限流返回 429 `ws_rate_limited`。错误码全集见 `api/conventions.md`，开关常量见 `server/internal/config/constants.go`。

其他有行为影响的配置：`AGENTHUB_PPROF_USER/PASS`（未配=404）、`AGENTHUB_CORS_ORIGINS`（精确 HTTP(S) origin，禁止 `*`/凭据/路径/query/fragment）、`AGENTHUB_ADMIN_USERS`、`AGENTHUB_ACCOUNT_OIDC_HTTP_TIMEOUT`（10s）/`_MAX_RESPONSE_BODY_BYTES`（64 KiB）、`AGENTHUB_MAX_CLOUD_EDGE_DEVICES`（50）。Edge 关键项：`AGENTHUB_EVENT_WORKERS`（4）、`AGENTHUB_DELIVERY_JOURNAL_DB`、`AGENTHUB_DAEMON_SHUTDOWN_TIMEOUT`（10s）。

出站 HTTP 合同：在 composition root 构造、显式 timeout、拒 redirect、默认 TLS 校验、非流式正文 64 KiB 上限、用户可控地址走 `server/internal/egress` 默认拒绝。扫描门禁：`scripts/verify/verify-outbound-client-hygiene.py`。

## 迁移与回滚

- 已发布迁移不可变；修复走后续迁移旁路旧触发器，新迁移使用幂等语法（`IF NOT EXISTS` / `DO $$ ... END $$`）。
- 早期非幂等迁移（0001–0068）禁止重跑；dirty 无法修补时从备份恢复。
- Down 等同数据丢失：回滚前必须 `pg_dump -Fc` 完整备份；修复根因后 `UPDATE schema_migrations SET dirty=false` 再重试。
- 升级镜像会自动跑新迁移；新迁移不得依赖与旧代码不兼容的破坏性 change。

## CI：7 个 required checks

`.github/workflows/checks.yml` 由路径过滤驱动，`concurrency` 取消同一 PR 旧运行。`master` 分支保护要求以下 7 个稳定 required check 全绿。仓内由 `scripts/verify/verify-ci-invariants.py` 检查工作流接线，分支保护设置须在 GitHub 单独核对：

| required check | 作用 |
|---|---|
| `validate` | whitespace、actionlint、提交消息（PR）、ruff、secret 门禁、doc SSOT、OpenAPI/shared REST/outbound HTTP/OIDC 契约、安全/合同门禁自测 |
| `go-daemon` | 路径过滤的 Edge gosec、vet、race 单元测试、govulncheck 和 desktop 纯 Go 测试 |
| `go-server` | 路径过滤的 Hub golangci-lint、gosec、vet、race 单元测试和 govulncheck |
| `windows-go` | Windows 原生 Go 单元（edge/hub + desktop） |
| `windows-frontend` | Windows 原生前端（Desktop typecheck/test/build） |
| `backend-required` | 聚合 `go-daemon`、`go-server`、`backend-integration`（PostgreSQL+Redis 集成 + e2e-local）与 `engine-check`（Linux 和 Windows 测试引擎，Windows 验证 `shell/`，Linux 执行 race 和 gosec） |
| `frontend-required` | 聚合协作前端 `frontend-check` 与独立工作台 `ui-check`，后者在同一检出执行 `make build-engine-ui` 并交叉编译 Windows MyGo 宿主 |

规则：

- 聚合/承载 job 用 `if: always()` 或 `!cancelled()` 汇总结果；路径未选中时报告受控 no-op success，changes 失败时 fail-closed。
- `validate` 与安全门禁 fail-closed，禁用 `continue-on-error` 或 `|| true`。
- 单元车道不自动重试；浏览器 E2E 仅允许有限重试吸收环境抖动。

工作台使用 `ui/`、`engine/` 和 `shell/`。协作桌面端的 `app/desktop-ui` 与 `desktop/` 继续按[开发指南](../developer-quickstart.md)从源码构建。

<a id="workbench-release"></a>
## 版本、Tag 与发布纪律

**AgentHub v2** 表示架构代际。工作台单独从 `v0.1.0-rc.1` 开始，版本源是 [ui/package.json](../../ui/package.json)。协作栈的五个 `app/` 包保持彼此一致，发布工作台时不改动这些包。两个产品入口的版本号各自演进。

| 变化 | 版本规则 |
|---|---|
| 内部构建或修订文档 | 用提交 SHA 追踪，沿用当前版本 |
| 使用者需要重新下载已公开的候选包 | 同一目标版本依次使用 `-rc.1`、`-rc.2` 等。保留既有标签和制品 |
| 首轮候选验收通过 | 发布 `v0.1.0`。向后兼容的修复使用 `v0.1.1` 等补丁版本 |
| 独立功能里程碑或不兼容变更 | 评估 `v0.2.0` 等次版本。不兼容变更在提交中使用 `!` 或 `BREAKING CHANGE:` |

工作台目前只接受 `v0.MINOR.PATCH` 和 `v0.MINOR.PATCH-rc.N`。正式稳定版 `1.0` 需要单独决定并更新版本策略。

### 发布本地工作台

1. 在短分支运行 `python scripts/release/bump-version.py 0.1.0-rc.1`（换成目标版本），同步准备 [双语发布说明](../releases/v0.1.0-rc.1.md) 和下载指引。说明文件名必须与完整标签匹配。完成 PR 验证后，以 squash 合入 `master`。
2. 从干净主干核对目标 SHA，确认本地和远端均不存在同名标签。维护者检查打包清单、未签名提示、授权范围和验收证据。确认后在 GitHub 设置 `RELEASE_RISK_REVIEWED` 为完整目标标签，并核对 `release` 环境的审批人。旧标签或布尔值均无效。
3. 在 `origin/master` 祖先链上的已验收提交创建注解标签。例如 `git tag -a v0.1.0-rc.1 <commit> -m "Release v0.1.0-rc.1"`，只推送该标签。不要移动已发布的标签。热修也先走主干 PR。
4. [发布工作流](../../.github/workflows/release.yml) 验证标签、主干祖先、工作台版本和发布说明。通过受保护的 `release` 环境审批和风险检查后，Windows 与 Linux x64 原生运行器各自生成 WebUI 并验证嵌入资源。从解压后的 CLI 核对版本、离线演示资源和进程退出。
5. 上传前核对远端标签，拒绝已公开的同名 Release。把两份压缩包和 `SHA256SUMS` 上传到草稿，按 Release ID 核对标签、文件清单、字节数与 SHA-256 后再公开。RC 标为 GitHub 预发布，保留原有默认下载版本。下载后核对哈希，按[试用指南](../developer-quickstart.md#workbench-rc)验证。若某步失败，先查失败任务和已上传制品，避免重复发布。

### 本地验证打包

在 Windows 或 Linux x64 上执行 `make ui-bundle`。使用 [打包脚本](../../scripts/release/package-workbench.py) 时传入当前标签和对应的 `--target windows-amd64` 或 `--target linux-amd64`，并指定独立的 `--out` 目录。脚本拒绝覆盖同名文件。Windows 压缩包附带 MyGo 桌面程序，Linux 压缩包通过浏览器使用工作台。二进制未签名。检查桌面窗口仍需 Windows 与 WebView2。

## 镜像与发布边界

- [Server](../../.github/workflows/cd-server.yml) 和 [Web](../../.github/workflows/cd-web.yml) 在 `master` 相关路径变更或手动触发时复用[多架构镜像构建](../../.github/workflows/cd-image.yml)。两者都发布短 SHA，`master` 另发日期标签，只有 Web 在 `master` 更新 `latest`。手动选择 Git tag 也只发布短 SHA。
- 工作台的发布标签只生成 GitHub Release。协作服务镜像继续使用独立的构建流程。工作台发布不创建或更新协作镜像，也不触发生产部署。
- [Server 稳定镜像](../../.github/workflows/release-server.yml) 使用独立的注解标签 `server/v0.X.Y`。先在 PR 中对齐五个 `app/` 包的版本，合入后核对主干提交及远端标签。维护者确认风险后，将 `RELEASE_RISK_REVIEWED` 设为含 `server/` 的完整标签，再推送该标签并审批 `release` 环境。
- Server 发布任务核对注解、主干祖先、版本和审批，构建 Linux amd64 和 arm64 镜像。`ghcr.io/tokendancelab/agenthub-server` 使用 `v0.X.Y` 和 `latest`，镜像内版本为 `v0.X.Y`。工作台标签、Server 候选标签和普通手动构建都不会更新 Server 的 `latest`。
- 自托管 [Compose 模板](../../deployments/production/docker-compose.yml) 默认使用 Server 的 `latest`。发布镜像不会自动更新已部署实例。
- 生产部署需准备镜像 digest、备份与回滚方案；数据库密码、JWT secret 与 OIDC client secret 通过外部 secret store 注入，不写入仓库或镜像。
