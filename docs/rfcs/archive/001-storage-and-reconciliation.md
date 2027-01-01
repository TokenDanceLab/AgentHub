# RFC-001 · 本地存储、并发边界与崩溃对账

> **Implemented · 历史定稿快照**　本文已冻结，不再随代码更新。现行契约见[本地数据与崩溃恢复](../../architecture/storage.md)。

- **核心模块**：`engine/internal/store`、`engine/internal/reconcile`、`engine/internal/domain`

本地引擎采用单文件 SQLite WAL 存储，使实体状态变更与审计事件在同一事务内原子提交。普通本地写请求使用乐观并发前提（`expected_revision_digest` 与状态 CAS），在不可逆的外部交付边界（`deliveries`）使用强 `idempotency_key` 与只读探测对账。

## 1. 数据目录锁与打开顺序

引擎（`engine/`）使用纯 Go `modernc.org/sqlite`（`CGO_ENABLED=0`），零外部数据库依赖。

1. 解析本机数据目录实路径，以非阻塞独占锁打开 `engine.lock`（Unix `flock`，Windows `LockFileEx`）。抢锁失败返回 `ENGINE_LOCKED`，禁止并发打开同一数据目录。
2. 锁文件句柄不可被子进程继承；引擎先停止调度并关闭数据库，最后释放文件锁。
3. 打开同目录 `engine.db`，单连接串行写（`SetMaxOpenConns(1)`），初始化并回读校验五项 PRAGMA：`busy_timeout=5000`、`journal_mode=WAL`、`foreign_keys=ON`、`synchronous=FULL`、`temp_store=MEMORY`。
4. 启动时校验 schema 版本、`PRAGMA quick_check` 与 `PRAGMA foreign_key_check`，再执行崩溃对账，全部通过后才对外开放 HTTP/CLI 服务。

## 2. 核心实体与并发边界

数据模型围绕 9 张 `STRICT` 表组织：`repos`、`works`、`runs`、`interactions`、`revisions`、`checks`、`decisions`、`deliveries`、`events`。

- **同仓多 Work 并行**：`repos` 与 `works` 拆分，同一 Git 仓库可并发创建多个隔离 `Work`，各自绑定独立 worktree 与分支，互不阻塞。
- **单 Work 写锁与并发 Check**：`runs_writer_lock` 唯一约束仅作用于 `kind='agent' AND resource_state<>'quiescent'`，保证同一 Work 不会出现两个 Agent 同时写工作树，同时允许同一修订的多个只读 `check` 并行执行。
- **冻结修订模型**：每个 Work 最多只有一个活动候选修订；一旦修订进入 `delivered` 终态即永久冻结，后续迭代生成新修订而不会污染已交付记录。
- **审批与交付绑定**：`interactions` 按 `(run_id, request_id)` 唯一，通过状态 CAS 防止重复审批；`deliveries` 按 `idempotency_key` 唯一并持有目标锁，防止同一目标分支并发覆盖。

## 3. 启动崩溃对账（Fail-Closed）

`engine/internal/reconcile` 在启动阶段自动修复上次异常退出留下的半截状态：

1. **未终结 Run**：通过平台进程监督器核对原进程是否已彻底退出；确认归零后置为 `interrupted` + `quiescent` 释放写锁，存疑时保持 `draining` 防止误捕获。
2. **未决 Interaction**：所有 `pending` 权限/澄清请求一律置为 `rejected_on_recovery`，并作废该 Run 的同类授权（`approved_for_run`），迟到审批返回 `409 INTERACTION_CLOSED`。
3. **中断 Check**：上次被中断的检查在重启后保留待重验标记；必须由同一修订、同一内容指纹下的同名有效通过记录清除。
4. **半截 Delivery**：`reconcile` 仅依赖只读探针接口 `ProbeDelivery`（编译期禁止调用写交付），按只读核验结果将 `committing` 精确收敛为 `committed`、`failed` 或 `uncertain`，绝不盲目重放写操作。
