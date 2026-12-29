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

默认只绑 `127.0.0.1`；远程调试需显式配置网络与防火墙，不能暴露默认开发密码或 admin 端口。

## 仓库内部署资产

| 资产 | 用途 |
|---|---|
| `docker-compose.yml` | 本地开发：PostgreSQL、Redis、Hub Server |
| `deployments/production/docker-compose.yml` | 生产形状 compose 模板（唯一 in-repo 模板） |
| `deployments/production/.env.example` | 生产 env 占位模板 |
| `hub-server/deployments/` | Hub 镜像 Dockerfile、entrypoint、README |
| `scripts/verify/verify-deployment-shape.py` | 部署形状 SSOT（fail-closed） |

`verify-deployment-shape.py` 拒绝：`hub-server/deployments/` 下的 compose 文件，或 `deployments/production/` 的第二份手维护 compose。

本地启动顺序：`redis` healthcheck → `hub-server` → entrypoint 校验 `AGENTHUB_DB_PASSWORD` 与 `AGENTHUB_JWT_SECRET` 非空 → `config.Load`/`Validate` → `InitDB` → `RunMigrations`（自动执行 `hub-server/migrations/*.up.sql`）→ `InitRedis` → `app.Run`。

## 必填与安全环境变量

| 变量 | 必填 | 说明 |
|---|---|---|
| `AGENTHUB_DB_HOST` / `_PORT` / `_USER` / `_PASSWORD` / `_NAME` | 是 | 生产 `PG_HOST` 只写主机不带端口；端口走 `PG_PORT`（默认 5433）；生产 `PG_SSLMODE=require` |
| `AGENTHUB_JWT_SECRET` | 是 | ≥32 字符且不在弱密钥 blocklist；`change-me-production*` / `dev-secret-change-in-production*` 被拒 |
| `AGENTHUB_REDIS_HOST` / `_PORT` | 是 | Hub cache/session |
| `AGENTHUB_ACCOUNT_OIDC_ISSUER_URL` / `_CLIENT_ID` / `_CLIENT_SECRET` / `_REDIRECT_URI` | production 是 | Account 公开 issuer + confidential client + 主 callback |
| `AGENTHUB_ACCOUNT_OIDC_ALLOWED_REDIRECT_URIS` | 否 | 逗号分隔的额外精确 callback |
| `AGENTHUB_BROWSER_SESSION_ORIGIN` / `_REDIRECT_URI` / `_POST_LOGOUT_REDIRECT_URI` | Web cookie lane 是 | 精确同源 origin、登录 callback、固定 logout callback |
| `AGENTHUB_BROWSER_SESSION_SECURE` / `_TTL` | 默认 `true` / `12h` | 生产不可关 Secure；TTL 1–24h，无滑动续期 |
| `AGENTHUB_AUTH_FAIL_CLOSED` | 生产必填（显式） | Redis 故障时 access jti 黑名单检查拒绝（401），防止已吊销 JWT 复活 |
| `AGENTHUB_RATE_LIMIT_FAIL_OPEN` | 否（生产建议 `false`） | 非认证限流 Redis 故障时：`true` 放行并写警告头；`false` 返回 503 `rate_limit_unavailable` |

行为补充：`/client/auth/*` 认证路径在 Redis 故障时始终 fail-closed；正常限流命中返回 429 `rate_limited` + `Retry-After`；WS 限流返回 429 `ws_rate_limited`。错误码全集见 `api/conventions.md`，开关常量见 `hub-server/internal/config/constants.go`。

其他有行为影响的配置：`AGENTHUB_PPROF_USER/PASS`（未配=404）、`AGENTHUB_CORS_ORIGINS`（精确 HTTP(S) origin，禁止 `*`/凭据/路径/query/fragment）、`AGENTHUB_ADMIN_USERS`、`AGENTHUB_ACCOUNT_OIDC_HTTP_TIMEOUT`（10s）/`_MAX_RESPONSE_BODY_BYTES`（64 KiB）、`AGENTHUB_MAX_CLOUD_EDGE_DEVICES`（50）。Edge 关键项：`AGENTHUB_EVENT_WORKERS`（4）、`AGENTHUB_DELIVERY_JOURNAL_DB`、`AGENTHUB_EDGE_SHUTDOWN_TIMEOUT`（10s）。

出站 HTTP 合同：在 composition root 构造、显式 timeout、拒 redirect、默认 TLS 校验、非流式正文 64 KiB 上限、用户可控地址走 `hub-server/internal/egress` 默认拒绝。扫描门禁：`scripts/verify/verify-outbound-client-hygiene.py`。

## 迁移与回滚

- 已发布迁移不可变；修复走后续迁移旁路旧触发器，新迁移使用幂等语法（`IF NOT EXISTS` / `DO $$ ... END $$`）。
- 早期非幂等迁移（0001–0068）禁止重跑；dirty 无法修补时从备份恢复。
- Down 等同数据丢失：回滚前必须 `pg_dump -Fc` 完整备份；修复根因后 `UPDATE schema_migrations SET dirty=false` 再重试。
- 升级镜像会自动跑新迁移；新迁移不得依赖与旧代码不兼容的破坏性 change。

## CI：7 个 required checks

`.github/workflows/checks.yml` 由路径过滤驱动，`concurrency` 取消同一 PR 旧运行。`master` 分支保护要求以下 7 个稳定 required check 全绿（`verify-ci-invariants.py` 机器守护）：

| required check | 作用 |
|---|---|
| `validate` | whitespace、actionlint、提交消息（PR）、ruff、secret 门禁、doc SSOT、OpenAPI/shared REST/outbound HTTP/OIDC 契约、安全/合同门禁自测 |
| `go-edge` | 路径过滤的 Edge gosec+vet、race 单元测试、govulncheck、desktop-shell 纯 Go 测试 |
| `go-hub` | 路径过滤的 Hub golangci-lint、gosec+vet、race 单元测试、govulncheck |
| `windows-go` | Windows 原生 Go 单元（edge/hub + desktop-shell） |
| `windows-frontend` | Windows 原生前端（Desktop typecheck/test/build） |
| `backend-required` | 聚合 `go-edge`、`go-hub`、`backend-integration`（PostgreSQL+Redis 集成 + e2e-local） |
| `frontend-required` | 聚合 `frontend-check`（lint/boundaries/CSS、web+desktop typecheck、单元测试、build） |

规则：

- 聚合/承载 job 用 `if: always()` 或 `!cancelled()` 汇总结果；路径未选中时报告受控 no-op success 并明确标注，changes 失败时 fail-closed。
- `validate` 与安全门禁 fail-closed；禁止 `continue-on-error`、`|| true`、空测试或降低 baseline 制造假绿。
- 单元车道不重试；浏览器 lane 仅允许显式声明的有限重试吸收抖动，retry 后通过仍须在报告可见。
- 没有阻塞 PR 的真实栈、性能/泄漏或安装包 job；这些验收走运维或发布 workflow 单独取证。
- 证据边界：success 只代表步骤实际通过；受控 no-op 只代表未触发；fixture / stub 不得冒充真实登录、真实模型执行或打包发布。

## 镜像与发布边界

- `cd-hub-server.yml` 与 `cd-web.yml` 按路径过滤各自输入，构建并推送多架构 GHCR 镜像；不部署运行环境。
- 生产发布需：镜像 digest、部署命令、rollback 方案与备份状态；secret 通过 secret store 注入；Account OIDC 配置完整；`/health`、CORS、OIDC callback、WebSocket upgrade 与 admin 暴露 smoke。
- 密钥、数据库密码、Account client secret 只经运维 secret store 注入，不写入仓库或镜像。
- 生产发布与真实 Account 登录验收由运维/发布 lane 单独取证，CI 绿不等于生产已激活。
