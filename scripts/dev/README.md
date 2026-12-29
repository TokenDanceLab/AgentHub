# scripts/dev — 开发辅助脚本

## 本地脚本

| 脚本 | 职责 |
|---|---|
| `dev-start.py` / `dev-start.sh` | 本地开发栈（`daemon` + `server` + `desktop-ui`），Ctrl+C 前台模型 |
| `dev-up.py` / `dev-up.sh` | 本地依赖容器（compose PostgreSQL/Redis + `server`）启停 |
| `dev-down.py` / `dev-down.sh` | 停止并清理本地依赖容器 |
| `setup.py` / `setup.sh` | 启用仓库 git hooks（`scripts/git-hooks`） |
| `devserver.sh` | 远程开发/测试主机同步与集成测试脚本 |

## devserver.sh（远程开发与集成测试主机）

面向维护者的远程测试入口。日常贡献直接使用本地 `dev-up.sh` + `make test` 或 `dev-start.sh` 即可；远程目标、仓库路径和 `.env` 由操作者自行配置，仓库不内置默认值。

统一入口：`scripts/dev/devserver.sh <sync|start|stop|status|test|integration>`。

远程主机承载完整开发栈（外部 OIDC Provider + `server` + `daemon` + Web Vite），本脚本从本机触发同步、启动、健康检查与测试报告回传。

### 前置配置

1. 通过 `AGENTHUB_DEVSERVER_SSH` 提供 SSH 目标。

2. 默认调用 PATH 中的 `ssh`。若运行环境需要受控 wrapper / 独立 ssh client，可把 `AGENTHUB_DEVSERVER_SSH_BIN` 设为一个 ssh-compatible 可执行文件路径；脚本不解析任意 shell 参数字符串。

3. 服务器仓库路径必须通过 `AGENTHUB_DEVSERVER_ROOT` 显式传入。

4. 服务器本地 `.env` 必须包含启动所需全部键（`AGENTHUB_DB_*`、
   `AGENTHUB_ACCOUNT_OIDC_*`、`AGENTHUB_JWT_SECRET`）；缺键时 `start`
   会 fail-closed 并指出缺哪个键，值永不出服务器。`start` 只探测已配置的
   Account discovery，不启动本地 Account。

5. OIDC Provider 侧须为该 client 精确登记 desktop loopback
   `http://127.0.0.1:53682/callback`，以及实际 Web dev origin/path（默认
   `/workbench/auth/account/callback`）。

6. 若服务器出站受限，`devserver.sh` 会读取 `/etc/environment` 或 `DEVSERVER_GOPROXY`。

### 运行规则

- `sync` 只在服务器工作树干净时允许快进。
- `test` / `integration` 回传 JSON 报告到本地 `.tmp/devserver-reports/`（gitignored），只保留 commit/branch/arch/结果。

### integration 命令与测试库隔离

`integration` 对齐 CI `backend-integration` job（PostgreSQL + Redis）：每次运行前在测试库上重建 `agenthub_test`，与 CI 的 ephemeral 容器语义一致，避免残留数据污染断言。
