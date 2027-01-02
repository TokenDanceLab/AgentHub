# CI 与发布规则

> 何时读：修改 GitHub Actions 门禁、版本规则、预发布标签或原生打包流程时读。
> 主架构：[architecture.md](../architecture.md) · 规则与 verifier 映射：[../governance/verifier-map.md](../governance/verifier-map.md)

## CI：3 个 required checks

`.github/workflows/checks.yml` 只在 `pull_request`（目标 `master`）与手动 `workflow_dispatch` 时触发，由路径过滤驱动，`concurrency` 取消同一 PR 旧运行。合入 `master` 不再重复整套门禁：squash 合入的内容已在 PR 上通过同一套检查，主干需要复验时手动触发 `workflow_dispatch`。`master` 分支保护要求以下 3 个稳定 required check 全绿。仓内由 `scripts/verify/verify-ci-invariants.py` 检查工作流接线与触发面，分支保护设置须在 GitHub 单独核对：

| required check | 作用 |
|---|---|
| `validate` | whitespace、actionlint、提交消息（PR）、ruff、secret 门禁、doc SSOT、CI 不变量与发布脚本自测 |
| `backend-required` | 聚合 `engine-check`（Linux 与 Windows 矩阵测试 `engine/` 与 `pkg/`；Windows 原生测试与构建 `shell/` 及 `pkg/winjob`；Linux 执行 `gosec`、`govulncheck` 与 `-race`） |
| `frontend-required` | 聚合 `ui-check`（同一检出执行 `make build-engine-ui` 验证真实内嵌资源，并交叉编译 Windows MyGo 宿主）与 `vuln-scan-js`（fail-closed `pnpm audit`） |

规则：

- 聚合 job 用 `if: always()` 汇总结果；路径未选中时报告受控 no-op success，`changes` 失败时 fail-closed。
- `validate` 与安全门禁 fail-closed，禁用 `continue-on-error` 或 `|| true`。
- 不监听 `push`；`verify-ci-invariants.py` 拒绝重新引入 `push` 触发或非 `master` 的 PR 目标。

<a id="workbench-release"></a>
## 版本、Tag 与发布纪律

**AgentHub v2** 表示架构代际。版本源是 [ui/package.json](../../ui/package.json)。

| 变化 | 版本规则 |
|---|---|
| 内部构建或修订文档 | 用提交 SHA 追踪，沿用当前版本 |
| 使用者需要重新下载已公开的候选包 | 同一目标版本依次使用 `-rc.1`、`-rc.2` 等。保留既有标签和制品 |
| 首轮候选验收通过 | 发布 `v0.1.0`。向后兼容的修复使用 `v0.1.1` 等补丁版本 |
| 独立功能里程碑或不兼容变更 | 评估 `v0.2.0` 等次版本。不兼容变更在提交中使用 `!` 或 `BREAKING CHANGE:` |

当前只接受 `v0.MINOR.PATCH` 和 `v0.MINOR.PATCH-rc.N`。正式稳定版 `1.0` 需要单独决定并更新版本策略。

### 发布流程

1. 在短分支运行 `python scripts/release/bump-version.py 0.1.0-rc.1`（换成目标版本），再运行 `python scripts/release/gen-win-syso.py` 重新生成 `shell/resource_windows_amd64.syso`（`test_gen_win_syso.py` 核对它与 `ui/package.json` 一致），同步准备 `docs/releases/v<version>.md` 双语发布说明。完成 PR 验证后，以 squash 合入 `master`。
2. 从干净主干核对目标 SHA，确认本地和远端均不存在同名标签。维护者核对打包清单与验收记录后，在 GitHub 设置 `RELEASE_RISK_REVIEWED` 为完整目标标签，并确认 `release` 环境的审批人。旧标签或布尔值均无效。
3. 在 `origin/master` 祖先链上的已验收提交创建注解标签，例如 `git tag -a v0.1.0-rc.1 <commit> -m "Release v0.1.0-rc.1"`，只推送该标签。不要移动已发布的标签。热修也先走主干 PR。
4. [发布工作流](../../.github/workflows/release.yml) 验证标签、主干祖先、版本与发布说明。通过受保护的 `release` 环境审批和风险检查后，Windows 与 Linux x64 原生运行器各自构建 WebUI、验证嵌入资源、打包并对解压后的 CLI 执行版本与演示冒烟测试。
5. 上传前核对远端标签，拒绝已公开的同名 Release。把两份压缩包和 `SHA256SUMS` 上传到草稿，按 Release ID 核对标签、文件清单、字节数与 SHA-256 后再公开。RC 标为 GitHub 预发布。下载后核对哈希并完成线上验签。

### 本地验证打包

在 Windows 或 Linux x64 上执行 `make ui-bundle`。使用 [打包脚本](../../scripts/release/package-workbench.py) 时传入当前标签和对应的 `--target windows-amd64` 或 `--target linux-amd64`，并指定独立的 `--out` 目录。脚本拒绝覆盖同名文件。

脚本只接受恰好检出在目标注解标签提交上、工作树干净的目录，否则拒绝打包：同一个版本号必须对应同一份代码。要把构建交给他人使用时走预发布标签，不传散包。
