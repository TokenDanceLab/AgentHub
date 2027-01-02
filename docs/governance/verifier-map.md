# 规则 → 机器验证映射（verifier-map）

> 何时读：新增、调整或排查 CI 检查与本地门禁脚本时读。
> Owner：本文件是 AgentHub「规则 → 机器验证」映射的 SSOT；`AGENTS.md` 链接到这里。
> 机器门禁：`scripts/verify/verify-doc-ssot.py` 校验本表验证脚本路径与存在性。

## 高杠杆门禁

| 规则 | 验证脚本 | CI / 工作流 |
|---|---|---|
| 提交消息符合 Conventional Commits | `scripts/verify/verify-commit-messages.sh` | checks.yml → validate |
| Python 脚本静态检查（ruff） | `pyproject.toml` | checks.yml → validate |
| CI 安全/合同门禁保持接线与触发面（仅 PR 与手动触发，不重复跑 push） | `scripts/verify/verify-ci-invariants.py` | checks.yml → validate |
| 仓库不得提交 secret | `scripts/verify/check-secrets.sh` | checks.yml → validate |
| 依赖安全扫描（`ui/` 与 `engine/`） | `scripts/verify/verify-vulnerability-gates.sh` | checks.yml → vuln-scan-js / engine-check |
| Go 安全扫描 fail-closed | `scripts/verify/verify-gosec-gates.sh` | checks.yml → engine-check |
| README 与 `llms.txt` 入口、契约摘要头、文档链接与标题锚点、反引号路径存在性、活跃/归档 RFC 登记与编号唯一性、`AGENTS.md` ≤80 行预算 | `scripts/verify/verify-doc-ssot.py` | checks.yml → validate |
| Engine 依赖方向与零 CGO 守卫 | `engine/internal/architecture/architecture_test.go` | checks.yml → engine-check → backend-required |
| 前后端聚合检查的实际通过、失败和跳过条件 | `scripts/verify/tests/test_engine_aggregation.py` | checks.yml → validate |
| 本地工作台 UI 依赖方向、设计变量 SSOT、展示层零 I/O、图标无障碍、渲染限制和业务行为 | `ui/test/boundaries.test.ts`、`ui/test/run-stream.test.tsx`、`ui/test/ade-workbench.test.tsx`、`ui/test/diff-review.test.tsx` | checks.yml → ui-check → frontend-required |
| Vite 产物嵌入引擎并编译 Windows 桌面宿主 | `ui/scripts/bundle.mjs`、`engine/internal/server/embed_release_test.go` | checks.yml → ui-check → frontend-required |
| MyGo 工作台宿主的能力及目录授权 | `shell/host_test.go` | checks.yml → engine-check（Windows） |
| 0.x 版本、发布审批、Windows 资源/高 DPI 清单、原生打包与预发布标记 | `scripts/release/bump-version.py`、`scripts/release/verify-release-gate.py`、`scripts/release/gen-win-syso.py`、`scripts/release/package-workbench.py`、`scripts/release/publish-workbench.py`、`scripts/verify/tests/test_verify_release_gate.py`、`scripts/verify/tests/test_gen_win_syso.py`、`scripts/verify/tests/test_package_workbench.py`、`scripts/verify/tests/test_publish_workbench.py` | checks.yml → validate；release.yml → tag-guard / release-gate / build-workbench / release |

## 边界

- 本表只登记高杠杆、每个相关 PR 真执行的门禁；无 CI 执行点的脚本不算门禁。
- 新增门禁必须说明它替代了哪个旧门禁，或证明现有测试/契约检查无法覆盖。
- 发布前检查与一次性验收脚本记录在对应 PR 或 release 说明中，不列入常驻表。
