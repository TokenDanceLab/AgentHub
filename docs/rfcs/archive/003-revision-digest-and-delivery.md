# RFC-003 · 修订指纹、双模式 Git 交付与本地协议

> **Implemented · 历史定稿快照**　本文已冻结，不再随代码更新。现行契约见[修订与 Git 交付](../../architecture/delivery.md)、[本机 HTTP 与 SSE](../../reference/local-api.md) 和 [MCP 边界](../../architecture.md)。

- **核心模块**：`engine/internal/adapter/git`、`engine/internal/server`、`engine/internal/mcp`

本 RFC 定义 Git 工作树适配契约、免 `mtime` 信任的内容指纹 `AHG1`、双模式安全交付（`branch` / `local_apply` + `sync-base`）、环回 HTTP/SSE 协议以及受限 stdio MCP。

## 1. 免 `mtime` 信任的 `AHG1` 内容指纹

为确保「检查通过的版本 == 人工批准的版本 == 实际交付的版本」，引擎绝不信任文件 `mtime` 或 `git status` 缓存：

1. 在隔离 worktree 内以固定 Git 参数（禁用 hooks、外部 filters 与 replace refs）读取基线树 `B`、当前提交 `H`、暂存区 `I` 与未跟踪文件 `U`。
2. 并发流式读取工作树文件字节计算 Git blob SHA-1（`W`），自动跳过与 `B/H/I` 完全一致的未变更文件，仅对实际变更集合 `P` 按 SHA-256 原子写入引擎私有快照存储。
3. 对变更集 `P` 按 POSIX 路径升序编码 `AHG1` 清单并求 SHA-256 得到 `content_digest`；对交付目标（模式、仓库、目标 ref 与基线 HEAD）编码 `AHT1` 得到 `target_digest`。
4. 在检查起止、人工批准、交付规划与提交意图前都会复核现场摘要。只要工作树在审阅后发生哪怕 1 字节变化，立即将未交付旧版及其检查/批准标为 `stale`，生成新草稿修订并返回 `409 STALE_REVISION`。

## 2. 双模式 Git 交付与只读探测

两种模式共享同一套确定性构建流程：基于冻结快照 `W`（不重新读取活动工作树）使用私有临时索引生成树对象 `T` 与单个干净 squash commit `C`（附带 `AgentHub-Delivery` trailer）。

- **`branch`（默认，适配受保护分支 / PR 流程）**：通过 `git update-ref --no-deref` CAS 原子更新交付分支并回读验证，产出可直接推送开 PR 的分支与提交。
- **`local_apply`（适配本地直接合入）**：校验目标工作树干净且分支未前移后，执行 `git read-tree -m -u` 与 CAS `update-ref` 并回读核验。
- **`sync-base`**：当目标分支在并行开发期间前移（`409 TARGET_MOVED`）时，显式同步 worktree 基线并产出新修订重新核验。
- **崩溃只读核验（`ProbeDelivery`）**：交付进入 `committing` 后若发生崩溃或断线，重启或 `op=probe` 只读探测 Git ref、提交父子关系与树对象，精确落态为 `committed`、`failed` 或 `uncertain`，绝不自动 `reset --hard` 或重复写入。

## 3. 环回 HTTP / SSE 协议与安全边界

- 引擎仅监听 `127.0.0.1:<port>`，严格校验精确 `Host`、同源 `Origin`，关闭 CORS。
- **CLI 与桌面端**：使用仅当前用户可读的进程随机 Bearer Token 或同进程受限宿主通道。
- **浏览器端**：通过一次性登录链接（`GET /auth/callback?code=...`）原子兑换 `HttpOnly; SameSite=Strict` 会话 Cookie 并 `302 /`（F5 刷新不掉线）；所有写请求叠加 `X-AgentHub-CSRF` 与同源校验。
- **通知 + 快照同步**：状态真源为 `GET /v2/snapshot` 单读事务快照；`GET /v2/events` 通过 SSE 推送 `delta`（流式输出增量）与 `change`（状态变更触发刷新）；长输出通过 `GET /v2/runs/{id}/output?cursor=...` 有界回读。
- **外部改动纳管**：开发者在任意外部终端或 IDE 编辑隔离 worktree 后，可通过 `agenthub submit`（`POST /v2/works/{id}/revisions`）直接纳入同一套检查与交付门禁。

## 4. 受限 stdio MCP

`agenthub mcp --work <work_id>` 向外部工具暴露最小只读/暂存能力面，仅白名单 4 个工具：`stage_revision`、`run_check`、`get_work_status`、`get_revision_diff`。严禁暴露审批、权限裁决、交付或跨 Work 读取。
