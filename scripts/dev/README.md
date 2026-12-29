# scripts/dev — 开发与测试平台脚本

## devserver.sh（远程 dev 服务器测试平台，L3 真实测试面）

面向维护者的远程测试入口。外部贡献者用本地 `dev-up.sh` + `make test`，或
本地全栈可用 `scripts/dev/dev-up.sh` + `make test` 或 `dev-start.sh`；远程目标、仓库路径和 `.env`
由维护者在本地配置，仓库不提供默认值。

统一入口：`scripts/dev/devserver.sh <sync|start|stop|status|test|integration>`。

远程服务器承载 L3 真实测试（外部 TokenDance Account + hub + edge + web
vite），本脚本从本地发起同步、启动、健康检查与测试报告回传。Account
issuer/client 由 operator 在服务器本地配置并已注册；仓库不启动或克隆内部
Account provider。

### 前置配置

1. 通过 `AGENTHUB_DEVSERVER_SSH` 提供 SSH 目标。

2. 默认调用 PATH 中的 `ssh`。若运行环境需要受控 wrapper / 独立 ssh client，可把 `AGENTHUB_DEVSERVER_SSH_BIN` 设为一个 ssh-compatible 可执行文件路径；脚本不解析任意 shell 参数字符串。

3. 服务器仓库路径必须通过 `AGENTHUB_DEVSERVER_ROOT` 显式传入。

4. 服务器本地 `.env` 必须包含启动所需全部键（`AGENTHUB_DB_*`、
   `AGENTHUB_ACCOUNT_OIDC_*`、`AGENTHUB_JWT_SECRET`）；缺键时 `start`
   会 fail-closed 并指出缺哪个键，值永不出服务器。`start` 只探测已配置的
   Account discovery，不启动本地 Account。

5. Account 侧须为该 client 精确登记 desktop loopback
   `http://127.0.0.1:53682/callback`，以及实际 Web dev origin/path（默认
   `/workbench/auth/account/callback`）。

6. 若服务器出站受限，`devserver.sh` 会读取 `/etc/environment` 或 `DEVSERVER_GOPROXY`。

### 证据纪律

- `sync` 只在服务器工作树干净时允许快进；脏树先处理（避免证据跑在
  未知代码上）。
- `test` / `integration` 回传 JSON 报告到本地 `.tmp/devserver-reports/`
  （gitignored），报告只保留 commit/branch/arch/结果。

### integration 命令与测试库隔离

`integration` 对齐 CI `backend-integration` job（真实 PostgreSQL +
Redis）：每次运行前在服务器 PG 上 DROP+CREATE 独立测试库
`agenthub_test`，与 CI 的 ephemeral service 容器语义一致。共享 dev 库
会被重复运行的残留数据污染（用户/session/owner-scope 断言失败），
因此 lane 必须跑在全新数据库上；`integration` 把这条纪律固化在命令里，
凭据仍从服务器 `.env` 提取、不出仓库。

## 其他脚本

| 脚本 | 职责 |
|---|---|
| `dev-start.py` / `dev-start.sh` | 本地开发栈（edge+hub+desktop），Ctrl+C 前台模型 |
| `dev-up.py` / `dev-up.sh` | 本地依赖容器（compose postgres/redis + Hub）启停 |
| `dev-down.py` / `dev-down.sh` | 停止并清理本地依赖容器 |
| `setup.py` / `setup.sh` | 启用仓库 git hooks（`scripts/git-hooks`） |
| `devserver.sh` | 远程 dev 服务器测试平台（本文件） |
