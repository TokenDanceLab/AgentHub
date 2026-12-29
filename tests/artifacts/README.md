# 真实 E2E 证据目录

本目录内容被 `.gitignore` 忽略（仅保留本说明），用于存放真实栈 E2E 运行产物。

| 文件/目录 | 内容 | 产出方 |
|---|---|---|
| `report-<YYYYMMDD-HHMMSS>.json` | Playwright JSON 报告 | `app/web/playwright.real.config.ts` |
| `html-<YYYYMMDD-HHMMSS>/` | Playwright HTML 报告 | `app/web/playwright.real.config.ts` |
| `test-results/` | Playwright trace / 失败截图 | Playwright |
| `real-e2e-account.env` | 本地运行期凭据（gitignored） | 操作者本地准备 |

痕迹文件可能含 OIDC code、JWT、cookie 和 workspace 路径：`test-results/` 与 `real-e2e-account.env`
永不进 Git，不上传公开 artifact；上传前按操作者流程脱敏。该目录不参与 CI required checks。
