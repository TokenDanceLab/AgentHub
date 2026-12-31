# 从修订到 Git 交付

用户看过哪份改动，检查覆盖了什么，允许把结果写到哪里？引擎把这三项绑定到修订、检查和决定，最后用 Git 回执确认写入结果。

## 捕获与身份

Agent 成功结束、手动 **Capture** 和同步基线分别对应 `run`、`submit`、`sync_base` 来源。没有文件变化的首次自动捕获不会创建空修订。再次捕获与活动候选相同的指纹会沿用原修订。新候选取代旧候选时，旧修订进入 `stale`，关联检查和决定失效。已交付的修订保持冻结。

| 标识 | 计算输入 | 用途 |
|---|---|---|
| `content_digest`（AHG1） | 基线、HEAD、排序后的变化路径，以及各路径在基线、HEAD、索引、工作树四处的存在性、模式、大小、内容哈希和适用的链接目标 | 绑定 Diff、检查、决定和交付。仅改暂存状态也可能改变指纹。 |
| `target_digest`（AHT1） | 模式、仓库 ID、目标完整引用 `refs/heads/<target_branch>`、修订基线提交 | 约束批准范围。新建分支的名称另存于交付计划，参与幂等匹配。 |

[Git 适配器](../../engine/internal/adapter/git/digest.go)按字节计算 SHA-256，返回 64 位小写十六进制值。单文件上限 256 MiB，每组变化内容上限 1 GiB。扫描会核对 HEAD、索引、未跟踪路径及文件稳定性。客户端从引擎读取完整指纹，界面上的短 ID、变更计数和截断的补丁都不能替代它。

开始检查、记录决定和发起新交付前，[应用服务](../../engine/internal/app/service.go)重新捕获并比较候选身份。工作树已变化时，服务尝试登记新修订并返回 `409 STALE_REVISION`。客户端应刷新快照、审阅新差异、重跑检查并重新决定。并行检查尚未退出时不会提前切换修订。

## 检查与决定

- `draft` 候选可运行多个不同名称的检查。同名运行未结束时拒绝重复启动，重跑已结束的检查会使上次结果失效。默认模板 `go-test` 执行 `go test ./...`（5 分钟），`go-vet` 执行 `go vet ./...`（2 分钟）。使用工作树根的 `go.work`，缺失时关闭上层工作区发现。
- 检查状态包含 `queued`、`running`、`passed`、`failed`、`cancelled`、`interrupted`。决定前的候选随有效检查在 `draft`、`check_failed`、`verified` 间变化。批准或拒绝后分别为 `approved`、`rejected`。重跑检查可以保留批准，交付仍须重新满足条件。
- [ReviewChecks](../../engine/internal/domain/review.go) 只采信同一修订和内容指纹。至少有一项有效检查通过，全部有效检查都通过，且每个曾中断的检查都有同名有效通过记录，才能批准或交付。中断记录即使已失效，也会触发同名重跑要求。
- `accept` 和新交付都要求通过检查。决定绑定目标指纹。刷新时根据持久化决定反推 `approved_mode`，无法还原时须停止交付。**Local Apply** 时用户应确认目标、基线和完整修订指纹，不能沿用上次界面偏好。

## 两种写入方式

[计划](../../engine/internal/adapter/git/plan.go)从冻结内容构建一条以基线为父提交的 squash commit，记录交付 ID。内容与基线相同会返回 `EMPTY_DELIVERY`。目标分支必须仍指向基线。目标前移时，先处理工作树中的未提交编辑，再对干净、空闲的工作树运行 **Sync Base**。该操作用本地目标提交执行 rebase，成功后更新基线并捕获修订。

| 模式 | 条件与效果 |
|---|---|
| `branch`（默认） | 在本地创建尚不存在的分支，默认名为 `agenthub/<work_id>`。可用 `delivery_branch` 指定其他新分支，不能与目标分支相同。目标分支和原仓工作区保持原状。 |
| `local_apply` | 原仓必须检出目标分支，HEAD 等于基线，工作区干净且无冲突的忽略文件或在途 Git 操作。预检通过后更新索引、工作区和目标引用。 |

两种方式都只操作本地 Git。推送和创建 Pull Request 由用户另行决定。

## 写入中断与回执

1. 引擎将计划保存为 `planned`，占用目标。再次确认内容并持久化 `committing` 意图后，才尝试更新目标引用。客户端断开后，引擎仍有独立的 5 秒写回已取得的结果。
2. [观察 Git](../../engine/internal/adapter/git/delivery.go) 后，[存储层](../../engine/internal/store/delivery.go)把确认生效的结果写成 `committed` 并保存 `receipt_json`，对应修订变为 `delivered`。Work 只更新活动时间，仍可继续迭代。确认未生效则写成 `failed`，证据不足则写成 `uncertain` 并保留目标占用。
3. 响应丢失时先从快照查找交付。处于 `committing` 或 `uncertain` 时用[交付探测](../reference/local-api.md#delivery)。它只读 Git 并更新本地记录，不重放写入。保留原幂等键，不要换键重试。若仍无法确认，保留工作树和 Git 现场供人工核对。
