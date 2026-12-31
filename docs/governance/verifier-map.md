# 规则 → 机器验证映射（verifier-map）

> Owner：本文件是 AgentHub「规则 → 机器验证」映射的 SSOT；`AGENTS.md` 链接到这里。
> 机器门禁：`scripts/verify/verify-doc-ssot.py` 校验本表验证脚本路径与存在性。

## 高杠杆门禁

| 规则 | 验证脚本 | CI / 工作流 |
|---|---|---|
| 提交消息符合 Conventional Commits | `scripts/verify/verify-commit-messages.sh` | checks.yml → validate |
| Python 脚本静态检查（ruff） | `pyproject.toml` | checks.yml → validate |
| CI 安全/合同门禁保持接线 | `scripts/verify/verify-ci-invariants.py` | checks.yml → validate |
| 仓库不得提交 secret | `scripts/verify/check-secrets.sh` | checks.yml → validate |
| 依赖检查（app、server、daemon、engine） | `scripts/verify/verify-vulnerability-gates.sh` | checks.yml → vuln-scan-js / vuln-scan-go / engine-check |
| Go 安全扫描 fail-closed | `scripts/verify/verify-gosec-gates.sh` | checks.yml → go-server / go-daemon / engine-check |
| 文档入口、链接、反引号路径存在性、行数预算 | `scripts/verify/verify-doc-ssot.py` | checks.yml → validate |
| OpenAPI 与 Hub router 一致 | `scripts/verify/verify-openapi-contract.py` | checks.yml → validate |
| Hub 纯包依赖方向与 handler 不直连 repository | `server/internal/architecture/architecture_test.go` | checks.yml → go-server |
| Engine 依赖方向、零旧栈回流与零 CGO 守卫（旧守卫不扫描 `engine/`） | `engine/internal/architecture/architecture_test.go` | checks.yml → engine-check（聚合至 backend-required） |
| 前后端聚合检查的实际通过、失败和跳过条件 | `scripts/verify/tests/test_engine_aggregation.py` | checks.yml → validate |
| 本地工作台 UI 依赖方向、渲染限制和业务行为 | `ui/test/boundaries.test.ts`、`ui/test/run-stream.test.tsx`、`ui/test/review-workbench.test.tsx` | checks.yml → ui-check → frontend-required |
| Vite 产物嵌入引擎并编译 Windows 桌面宿主 | `ui/scripts/bundle.mjs`、`engine/internal/server/embed_release_test.go` | checks.yml → ui-check |
| 工作台 0.x 版本、发布审批、原生打包与预发布标记 | `scripts/release/bump-version.py`、`scripts/release/verify-release-gate.py`、`scripts/release/package-workbench.py`、`scripts/release/publish-workbench.py`、`scripts/verify/tests/test_verify_release_gate.py`、`scripts/verify/tests/test_package_workbench.py`、`scripts/verify/tests/test_publish_workbench.py` | checks.yml → validate 验证版本、打包、请求边界及发布行为，release.yml → tag-guard、release-gate、build-workbench、release 验证并发布候选制品 |
| 协作 Server 稳定标签、五包版本和独立审批 | `scripts/release/verify-release-gate.py` 的 Server 模式、`scripts/verify/tests/test_verify_release_gate.py` | checks.yml → validate，release-server.yml → server-gate、server-image |
| MyGo 工作台宿主的能力及目录授权 | `shell/host_test.go` | checks.yml → engine-check（Windows） |
| 协作前端包依赖方向（`pnpm lint:boundaries`） | `app/eslint.boundaries.config.mjs` | checks.yml → frontend-check |
| shared REST 客户端与 Hub router 合同一致 | `scripts/verify/verify-shared-rest-contract.py` | checks.yml → validate |
| Design token 唯一来源与 surface 薄 re-export | `app/shared/src/styles/surfaceStyles.test.ts` | checks.yml → frontend-check |
| 出站 HTTP client 收敛与安全合同 | `scripts/verify/verify-outbound-client-hygiene.py` | checks.yml → validate |
| OIDC 常量后端/前端一致 | `scripts/verify/verify-oidc-code-ssot.py` | checks.yml → validate |
| 部署形状 SSOT（compose 唯一模板） | `scripts/verify/verify-deployment-shape.py` | cd-pr-check.yml → deployment-files |

## 边界

- 本表只登记高杠杆、每个相关 PR 真执行的门禁；无 CI 执行点的脚本不算门禁。
- 新增门禁必须说明它替代了哪个旧门禁，或证明现有测试/契约检查无法覆盖。
- 发布前检查与一次性验收脚本记录在对应 PR 或 release 说明中，不列入常驻表。
