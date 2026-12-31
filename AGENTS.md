# AgentHub 项目规则

先按维护者当前指令确定变更范围。仓库规则只维护在本文件。设计上下文见 [docs/rfcs/README.md](docs/rfcs/README.md)，长期方向见 [ROADMAP.md](ROADMAP.md)。分支、检查和合入状态以 GitHub 及本地 Git 回读为准。

## 目录与验证入口

| 目录 | 职责 | 本地验证入口 |
|---|---|---|
| `engine/` | 本地引擎与 CLI（SQLite WAL、进程树监督、ACP / CLI Harness 驱动、内容指纹与受控 Git 交付） | `make test-engine` |
| `ui/` | 桌面端与浏览器共用的 React 19 + TypeScript 工作台 | `make ui-check`、`make build-engine-ui` |
| `shell/` | 纯 Go MyGo 桌面宿主，同进程内嵌 `engine/embedded` | `make build-shell`（Windows 原生窗口须在 Windows 验收） |
| `pkg/` | 跨模块共享的基础包（`pathguard`、`worktree`、`winjob`） | `make test-engine` |

本地运行、配置和打包步骤见 [开发指南](docs/developer-quickstart.md)。检查项及 CI 接线见 [docs/governance/verifier-map.md](docs/governance/verifier-map.md)。单独编译 Go 程序只证明入口可构建，验证工作台须使用本次生成的前端资源（`make build-engine-ui` 或 `make build-shell`）。

## 不变量

- 本地工作台独立运行，零外部数据库依赖。`ui/` 通过 `ui/src/lib/host.ts` 取得宿主能力，界面不直接访问进程或任意文件。新增运行器通过 `engine/internal/harness` 的协议驱动与 Profile 接入。保留同源资源策略、回环鉴权、进程树监督和每项操作的最小授权。
- 同一 Work 的写进程静默后才可捕获和交付。检查、审批与交付绑定修订与目标指纹。界面以引擎快照为准，写请求由引擎重新校验。结果未确认时先只读探测回执，禁止重复交付。
- 架构边界由 `engine/internal/architecture/architecture_test.go` 在编译级守卫：`engine/internal/domain` 纯标准库无外部依赖，`sqlite` 仅限 `engine/internal/store`，`acp-go-sdk` 仅限 `engine/internal/harness/acp`，`engine/internal/server` 与 `engine/internal/mcp` 不直连底层适配器。
- 出站 HTTP 设置超时、TLS 校验、拒绝重定向及正文上限。凭据不得进入模型上下文、工作树、审批展示或日志。禁止提交密钥、真实用户数据、私有主机和内部路径。示例使用占位符。

## 验证与交付

- 每个改动验证调用方可观察的行为和失败路径。异步测试等待实际状态，禁用裸延时。避免模拟被测函数、复述实现或断言源码措辞。性能结论附实测命令。
- 可见改动保留真实界面截图，验证相关主题、窄屏、键盘与焦点。分开记录脚本演示、协议握手、模型调用、原生窗口和发行包，明确列出跳过及未测项。
- 从最新 origin/master 开短分支，仓内工作树放在 `.worktrees/`。每个工作树只允许一个写入者，依赖独立安装。
- 一个主题一个 PR。提交与 PR 标题采用仓库支持的 Conventional Commits。首次推送前运行 `bash scripts/verify/verify-commit-messages.sh origin/master HEAD` 检查整个提交范围。
- 禁止直推主干、强推共享分支或绕过检查。个人分支确需更新已推送历史时仅用 `--force-with-lease`。仅以 squash 合入，按 [贡献署名规范](CONTRIBUTING.md#crediting-contributors) 保留作者。核对合入结果后清理本次工作树与分支。
- 架构代际为 v2。发布遵循 [CI 与发布规则](docs/architecture/deployment-and-ci.md)，从主干历史创建 SemVer 注解标签。依赖更新配置归 `.github/renovate.json`。
- 规则、协议或目录职责变化时同步相应文档。新增机器门禁须有 CI 执行点。文档与 CI 契约检查使用 `python scripts/verify/verify-doc-ssot.py` 和 `python scripts/verify/verify-ci-invariants.py`。提交前运行 `git diff --check`。
