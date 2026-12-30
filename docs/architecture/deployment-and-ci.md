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

工作台的 `ui/`、`engine/`、`shell/` 采用源码构建。协作桌面端的发行流程使用 `app/desktop-ui` 和 `desktop/`，不能用其打包结果证明工作台已发布。

## 版本、Tag 与发布纪律

- **代际名与发布号分离**：架构演进代际统一沿用 **AgentHub v2**；代码与制品发布严格走 SemVer `v0.x.y`（预发布 `v0.x.y-rc.N`）。在 `1.0.0` 之前，`0.MINOR.0` 承载新能力与允许的破坏性变更（提交须带 `!` 或 `BREAKING CHANGE:`），`0.MINOR.PATCH` 严格仅含向后兼容修复与安全补丁。禁止把代际名作为 Git Tag。
- **单一版本源**：发布前使用 `python scripts/release/bump-version.py <X.Y.Z[-rc.N]>` 一次性同步 `app/` 下全部 5 个 `package.json`；`scripts/release/verify-release-gate.py` 与 `.github/workflows/release.yml` 均强制校验 5 个包版本一致且与发布 Tag 对齐。
- **Annotated Tag 与审批门禁**：正式与 RC 发布一律在 `origin/master` 祖先链上创建 annotated tag（`git tag -a vX.Y.Z -m "Release vX.Y.Z"`），拒绝 lightweight tag 与非 SemVer `v*` tag；发布需经受保护 `release` environment 审批并设置 tag 级 `RELEASE_RISK_REVIEWED=vX.Y.Z`。
- **分支与热修策略**：单主干 `master`（Trunk-Based，Squash-only，无常驻 `develop`）。`0.x` 阶段所有发布与热修均从 `origin/master` 向前修复并打新补丁 tag（`.github/workflows/release.yml` 强制校验 tag 位于 `origin/master` 祖先链，按设计拒绝旁路旧版分支 tag）；若未来 `1.0` 后需要维护旧版 LTS 分支，须同步放开并更新该祖先链门禁。

## 镜像与发布边界

- [Server](../../.github/workflows/cd-server.yml) 和 [Web](../../.github/workflows/cd-web.yml) 在 `master` 相关路径变更或手动触发时复用[多架构镜像构建](../../.github/workflows/cd-image.yml)。两者都发布短 SHA，`master` 另发日期标签，只有 Web 在 `master` 更新 `latest`。手动选择 Git tag 也只发布短 SHA。
- [Release](../../.github/workflows/release.yml) 在 tag 校验、受保护的 `release` 审批和 GitHub Release 发布全部成功后，用同一提交构建 `ghcr.io/tokendancelab/agenthub-server`。镜像内的版本号和镜像标签均保留完整 Git tag。正式版更新 `latest`，RC 不更新。若镜像构建失败，可在对应的 Release 运行中重试失败的作业。
- 自托管 [Compose 模板](../../deployments/production/docker-compose.yml) 默认使用 Server 的 `latest`。发布镜像不会自动更新已部署实例。
- 生产部署需准备镜像 digest、备份与回滚方案；数据库密码、JWT secret 与 OIDC client secret 通过外部 secret store 注入，不写入仓库或镜像。
