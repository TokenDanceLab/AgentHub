# AgentHub Server (`server/`)

AgentHub Server 是可自托管的协作控制面：标准 OIDC 登录 → 本地会话与授权、多人 IM、多端同步、设备路由、Daemon 中继、确定性审批与审计。它不直接启动 Agent CLI；实际执行由 `daemon/` 完成。完整边界见 [docs/architecture.md](../docs/architecture.md)。

## 运行

开发 compose 从仓库根目录启动：

```powershell
docker compose up -d
```

只跑 Hub 进程：

```powershell
cd server
go run ./cmd/agenthub-server
```

默认端口：Hub API `8080`，admin/pprof/metrics `6060`，PostgreSQL `5432`，Redis `6379`。

## 测试

```powershell
cd server
go test ./... -short            # 复用 Go test cache
go test ./... -short -count=1   # 需要干净结果时
```

## Source Map

| 主题 | 位置 |
|---|---|
| 入口 / 路由 / handler | `cmd/agenthub-server/main.go`, `internal/app/`, `internal/router/`, `internal/handler/` |
| 业务 / 数据 / WebSocket | `internal/service/`, `internal/repository/`, `internal/model/`, `internal/ws/` |
| 配置 / 迁移 / 部署 | `internal/config/`, `configs/`, `.env.example`, `migrations/`, `deployments/` |
| REST / WS 契约 | `api/openapi.yaml`, `api/events.md`, `api/conventions.md` |
| 架构 / 身份 / 部署 / 安全 | `docs/architecture.md`, `docs/architecture/auth-identity.md`, `docs/architecture/deployment-and-ci.md`, `SECURITY.md` |

## Auth Boundary

Server 只消费配置的 OIDC Provider 公开端点，不依赖任何私有管理 API 或外部数据库，以 `(issuer, subject)` 映射本地用户。

上游 OIDC access/ID token 只在服务端 code exchange 中使用，不能作为 AgentHub REST/WS bearer。REST 与 `/client/ws` 只接受服务端签发的 HS256 session token 或同源 HttpOnly browser session cookie。

生产环境缺少完整 OIDC 配置时 `config.Validate` 启动失败；新增登录、session、device、permission 或回调行为时同步更新 `api/openapi.yaml`、`api/events.md` 与 `docs/architecture/auth-identity.md`。
