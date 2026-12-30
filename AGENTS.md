# AgentHub 项目规则

先按维护者当前指令确定变更范围。仓库规则只维护在本文件。任务与验收证据见对应 issue 或 PR，长期目标见 [ROADMAP.md](ROADMAP.md)。分支、检查和合入状态以 GitHub 及本地 Git 回读为准。

## 选择运行路径

| 改动 | 实现与契约 | 本地验证入口 |
|---|---|---|
| 本地工作台 | `ui/` 同时服务浏览器和 `shell/`。桌面宿主内嵌 `engine/embedded`。[本地架构](docs/architecture.md#local-workbench)说明 REST、SSE 和进程权限 | `make ui-check`、`make test-engine`。验证嵌入产物用 `make build-engine-ui` 或 `make build-shell` |
| 多人协作 | `server/` 和 `daemon/` 提供控制面与本地执行。`app/` 和 `desktop/` 消费 [协作协议](api/)。[身份契约](docs/architecture/auth-identity.md)负责凭据范围 | `make test`、`make test-server-integration`、`make e2e-local`、`make fe-typecheck`、`make fe-test`、`make fe-build`、`make test-desktop` |
| 共享代码 | `pkg/`、`go.work` | 按真实调用方验证受影响的运行路径。Windows 进程树与原生窗口须在 Windows 验收 |

本地运行、配置和打包步骤见[开发指南](docs/developer-quickstart.md)。检查项及 CI 接线见 [docs/governance/verifier-map.md](docs/governance/verifier-map.md)。单独编译 Go 程序只证明入口可构建，验证工作台须使用本次生成的前端资源。

## 不变量

- 本地工作台独立运行。`ui/` 通过 `ui/src/lib/host.ts` 取得宿主能力，界面不直接访问进程或任意文件。新增运行器通过引擎的协议驱动接入。保留同源资源策略、回环鉴权、进程树监督和每项操作的最小授权。
- 同一 Work 的写进程静默后才可捕获和交付。检查、审批与交付绑定修订及目标。界面以引擎快照为准，写请求由引擎重新校验。结果未确认时先查回执，禁止重复交付。
- 协作栈的 Hub 不执行模型 Turn。Hub 到 Edge 使用可重试、幂等、可审计的 outbox 和 ACK，接收方避免重复启动。调度、审批和重试由确定性状态机控制。
- 协作 Web 只访问 Server。桌面宿主通过受限 IPC 和本地 Daemon 通信。共享 UI 在 `app/shared/src/ui`，Hub 请求集中于 `app/shared/src/hub/hubClient.ts`。依赖方向为 workbench 到 shared，由 `pnpm --dir app lint:boundaries` 检查。
- OIDC 只证明身份。业务授权归 Server。上游凭据留在 OIDC 服务。Hub 使用同源 HttpOnly 会话加 CSRF 校验，或原生 HS256 会话与系统钥匙串。已配对 Edge 使用独立设备凭据，三类凭据不可互换。
- 出站 HTTP 设置超时、TLS 校验、拒绝重定向及正文上限。凭据不得进入模型上下文、工作树、审批展示或日志。禁止提交密钥、真实用户数据、私有主机和内部路径。示例使用占位符。

## 验证与交付

- 每个改动验证调用方可观察的行为和失败路径。异步测试等待实际状态，禁用裸延时。避免模拟被测函数、复述实现或断言源码措辞。性能结论附实测命令。
- 可见改动保留真实界面截图，验证相关主题、窄屏、键盘与焦点。分开记录脚本演示、协议握手、模型调用、原生窗口和发行包。明确列出跳过及未测项。
- 从最新 origin/master 开短分支。仓内工作树放在 `.worktrees/`。每个工作树只允许一个写入者，依赖独立安装。并行写集分离，在集成分支统一验收。
- 一个主题一个 PR。提交与 PR 标题采用仓库支持的 Conventional Commits。首次推送前用 `bash scripts/verify/verify-commit-messages.sh origin/master HEAD` 检查整个提交范围。类型清单以该脚本为准。
- 禁止直推主干、强推共享分支或绕过检查。个人分支确需更新已推送的提交历史时，仅用 `--force-with-lease`。仅以 squash 合入，按[贡献署名规范](CONTRIBUTING.md#crediting-contributors)保留作者。核对合入结果后清理本次工作树与分支。
- 架构代际为 v2。发布遵循[版本与热修规则](docs/architecture/deployment-and-ci.md)，从主干历史创建 SemVer 注解标签。依赖更新配置归 `.github/renovate.json`。
- 规则、协议或目录职责变化时同步相应文档。新增机器门禁须有 CI 执行点。文档与契约检查使用 `python scripts/verify/verify-doc-ssot.py` 和 `python scripts/verify/verify-openapi-contract.py`。提交前运行 `git diff --check`。
