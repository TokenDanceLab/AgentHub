# AgentHub 项目规则

> 何时读：开始任何代码、UI、文档或 CI 改动前必读；本文件是面向所有人类贡献者与 Coding Agent 的唯一仓库规则入口（不维护重复的 `CLAUDE.md`、`GEMINI.md` 或 `.cursorrules`）。

产品与交互准则见[产品与设计准则](docs/concepts/product-principles.md)，现行契约见[运行架构](docs/architecture.md)，安全与信任边界见[安全模型](docs/architecture/security.md)，术语口径见[核心术语表](docs/concepts/glossary.md)，提案和历史设计见 [RFC 索引](docs/rfcs/README.md)，产品演进见 [ROADMAP.md](ROADMAP.md)，持久任务统一用 GitHub Issues 跟踪（不在仓内另建待办清单）。

## 技术栈与验证入口

工具链基线：**Go 1.27.3+**（`CGO_ENABLED=0`）、**Node.js 24+**、**pnpm 10.32.1**、**Git 2.40+**、**Python 3.10+ / PyYAML**。

| 目录 | 职责 | 本地验证命令 |
|---|---|---|
| `engine/` | 本地引擎与 CLI（SQLite WAL、进程树监督、ACP / CLI 驱动、内容指纹与受控 Git 交付） | `make test-engine`（无缓存：`make test-ci`） |
| `ui/` | 桌面端与浏览器共用的 React 19 + TypeScript 工作台 | `make ui-check`、`make build-engine-ui` |
| `shell/` | 纯 Go MyGo 原生桌面宿主，同进程内嵌 `engine/embedded` | `make build-shell`（Windows 原生窗口须在 Windows 验收） |
| `pkg/` | 跨模块共享基础包（`pathguard`、`worktree`、`winjob`） | `make test-engine` |

详细运行、热更新与打包见 [docs/developer-quickstart.md](docs/developer-quickstart.md)，门禁映射见 [docs/governance/verifier-map.md](docs/governance/verifier-map.md)。单独编译 Go 入口不等于验证界面，涉及 `ui/` 须用本次生成的内嵌资源（`make build-engine-ui` 或 `make build-shell`）。

## 行为边界（Always / Ask First / Never）

- **Always（默认遵守）**
  - 先读代码与真实日志再下判断；按影响面跑真实命令验证，PR 中附上命令、结果与未测项。
  - **修 Bug 须反向验证**：新增回归测试须确认去掉修复必红、加上修复才绿，证明测试真的守住了故障路径。测试夹具必须自带上限，不依赖被测代码终止；反向验证用 `python scripts/verify/reverse-check.py <mutations.json>` 在临时副本上单条限时执行，不得在工作树原地改坏再还原。
  - **审码聚焦行为与不变量**：人工与 AI 审码优先核验复现条件、边界情况以及被删改代码原本守护的不变量；不纠缠已由工具接管的排版或主观命名挑刺。
  - **0.x 零垫片清理**：0.x 阶段废弃旧结构或旧接口时，在同一批次删净旧实现、调用方与过期测试，不留过渡垫片或双轨代码。
  - 从最新 origin/master 在 `.worktrees/<topic>` 开短分支；每个工作树仅允许一个写入者；一集成分支一 PR：相关功能先在本地各自验证并合入一条集成分支，全量回归通过后开一个 PR（不按小功能逐个开 PR），提交遵循 Conventional Commits（推送前运行 `bash scripts/verify/verify-commit-messages.sh origin/master HEAD` 与 `git diff --check`）。
  - 优先用清晰命名、显式状态枚举、窄接口和行为测试表达意图，**不写复述代码的解释性注释**；仅保留许可头、平台/协议/上游怪癖、linter 指令、公开 API 契约及非显然并发/安全原因（Why）。
- **Ask First（先确认再做）**
  - 破坏性协议或存储 schema 变更、新增外部重量级依赖、修改发版规则或分支保护、删除模块或大规模删文件、对外发布版本。
- **Never（硬红线）**
  - 禁止直推主干、强推共享分支、跳过或弱化 CI/安全门禁；个人分支确需改写历史仅用 `--force-with-lease`。
  - 禁止提交密钥、真实用户数据、内部主机名或本机绝对路径；凭据不得进入模型上下文、工作树、审批展示或日志。
  - 禁止写断言源码字样或仅靠 mock 被测函数报绿的弱测试；禁止把未实跑的推论写成已验证。

## 架构不变量

- **单机独立与最小授权**：工作台零外部数据库依赖；`ui/` 仅经 `ui/src/lib/host.ts` 调用宿主能力，不直接访问进程或任意文件；新增运行器走 `engine/internal/harness` 驱动与 Profile；保持同源策略、回环鉴权、进程树监督与出站 HTTP 护栏（显式超时、TLS 校验、拒重定向、正文上限）。权限分级、密钥隔离、只缩不扩与越界防护以[安全模型](docs/architecture/security.md)为唯一入口。
- **UI 设计与分层门禁**：`ui/` 统一使用 `ui/src/styles/theme.css` 语义变量（禁裸色值与原始调色板类），`ui/src/types/` 仅含纯类型，`ui/src/runtime/` 保持框架无关，`ui/src/components/` 保持纯展示零 I/O，状态优先用显式判别联合替代散落布尔开关；静态不变量由 `ui/test/boundaries.test.ts` 随 `make ui-check` 守卫（详见 [docs/architecture/desktop.md](docs/architecture/desktop.md)）。
- **执行与写入**：运行、检查、审批与 Git 写入由引擎统一裁决，遵循[本地数据与崩溃恢复](docs/architecture/storage.md)及[工作区与 Git 交付](docs/architecture/delivery.md)契约；客户端不重复实现业务状态机，前台呈现遵循[产品与设计准则](docs/concepts/product-principles.md)。
- **编译级依赖守卫**：`engine/internal/architecture/architecture_test.go` 强制 `engine/internal/domain` 纯标准库零外部依赖、`engine/internal/app` 不直连 `engine/internal/harness/acp`、`engine/internal/harness/cli` 或 `engine/internal/adapter/git`（统一由 `engine/embedded` 装配）、`engine/internal/workspace` 与 `engine/internal/adapter/git` 互不依赖、`sqlite` 仅限 `engine/internal/store`、`acp-go-sdk` 仅限 `engine/internal/harness/acp`。

## 文档、门禁与发布纪律

- 行为变化时在同一 PR 更新对应架构或参考文档（开头用一句引用块说明用途），新增入口同步 [llms.txt](llms.txt)。[RFC 生命周期](docs/rfcs/README.md)规定提案落地后冻结原文。校验脚本默认输出精简摘要，出错时给出具体改法；提交前运行 `make gc-check`。新增机器门禁须有 CI 执行点。
- 架构代际为 v2，发布遵循 [docs/architecture/deployment-and-ci.md](docs/architecture/deployment-and-ci.md)（主干注解标签 + 受保护 `release` 环境审批）。PR 仅以 squash 合入，按 [CONTRIBUTING.md](CONTRIBUTING.md#crediting-contributors) 保留多作者 `Co-authored-by`，合入后清理工作树与分支。依赖更新由 `.github/renovate.json` 管理。
