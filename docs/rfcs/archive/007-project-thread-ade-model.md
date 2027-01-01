# RFC-007 · 通用 Project / Thread 模型与 ADE 第一阶段重塑

> 何时读：查阅 `Project / Thread` 通用 ADE 重塑的历史设计背景时读；本 RFC 正文已冻结，现行契约见 [architecture.md](../../architecture.md)、[storage.md](../../architecture/storage.md)、[delivery.md](../../architecture/delivery.md)、[desktop.md](../../architecture/desktop.md) 与 [local-api.md](../../reference/local-api.md)。

- **状态**：Implemented（历史定稿快照，已冻结；不再随代码更新）
- **关联文档**：[architecture.md](../../architecture.md) · [decisions.md](../../decisions.md) · [ROADMAP.md](../../../ROADMAP.md) · [RFC-005](../005-remote-access-and-evolution.md) · [RFC-006](../006-harness-ecosystem-and-builtin-agent.md)

## 1. 背景与重构原则

当前主干实现将顶层对象强绑定在单 Git 仓库（`Repo` 必须含 `.git` 目录且已有 commit）、强制前置表单创建独立 Worktree（`Work`），并把 `Capture → 内置 Go 检查 → Approve → Deliver` 设为唯一主流程。这与 AgentHub 作为「本地优先、Harness 无关的开源 ADE」的定位存在结构性错位：打开普通文件夹、空目录或多仓父目录会被直接拒绝；非 Go 项目缺少检查路径；Windows 桌面端缺少 GUI 子系统标记导致启动弹出黑框控制台。

本 RFC 吸收成熟开源控制面（如 T3 Code）与桌面 ADE（如 Codex Desktop）的经验证范式，结合 AgentHub 的纯 Go 单二进制、强进程隔离与确定性交付优势，在 **0.x 阶段执行一次彻底的零垫片重构**：

- **直接替换为 `projects` / `threads`**：不保留旧 `repos` / `works` 表、旧接口或兼容双轨；
- **复杂度留在适配器边界**：编排与状态机保持纯领域逻辑，客户端保持薄投影，不靠猜测或本地缓存伪造权威状态；
- **面向阶段 2–6 零重写演进**：单机引擎从第一天起即作为一个带稳定身份的 `Environment` 建模，后续跨设备、多环境与 Relay 无需重改核心实体。

## 2. 统一四层域模型与词汇表

| 概念 | 职责与边界 |
|---|---|
| **Environment** | 一台运行 AgentHub Engine 的主机实例，持有持久 `environment_id`、数据目录 `epoch`、单调 `events.seq`、环境默认设置与授权边界。Phase 1 为本机唯一默认实例；Stage 2–6 扩展至多台远程开发机。 |
| **Project** | 锚定在单个本地目录（`workspace_root`）上的通用工作空间记录，支持自定义名称、置顶与归档。**目录本身不要求是 Git 仓库**；Git 能力由引擎动态探测而非写入静态必填字段。 |
| **Thread** | 隶属于某个 Project（或无项目时的受管 Scratch 临时目录）的持久对话与任务载体，跨越运行器进程退出与引擎重启持续存在。生命周期为 `active` → `settled` → `archived`。 |
| **Turn（Run）** | Thread 内的一次用户到智能体的执行轮次，以及独立的检查/收尾动作。运行器结束与后续快照/检查结算分离，避免晚到的后台收尾卡住对话态。 |

## 3. 通用 Project 与动态 VCS 探测

打开任意已授权的本地目录（桌面端经原生目录选择器授权，浏览器端经 `--allow` 授权）均立即成为合法 `Project`，绝不因缺少 `.git` 报错拒开：

- **单 Git 仓库**（根含有效 `.git` 目录）：探测为 `vcs = git`，直接解锁 `Local` 与 `Worktree` 双模式、实时 Diff 与分支交付。
- **多仓父目录**（根无 `.git`，例如包含多个独立子仓的工作区根目录）：自动向下发现一级子目录中的 Git 仓库（跳过指向其他仓库的 linked worktree，可在项目配置中排除指定路径），允许单条 Thread 跨子仓读写并在右侧 Diff 按仓库切换查看。
- **普通非 Git 文件夹 / 空目录 / 仓内子目录**：探测为 `vcs = none`，以 `Local` 模式立即可用；不越权向上自动扩大到父级 Git 仓库根；界面提供可选的一键 `git init` 升级入口。
- **Scratch 临时区（可选）**：未选定目录时，允许在受管临时目录（`<data_dir>/scratch/<thread_id>`）直接开聊并按需转为正式 Project。

## 4. 可自定义 Worktree 策略与 `agenthub.json`

参考成熟 ADE 的分层配置继承，Worktree 策略由用户按需自选，继承优先级为：**`Thread 当次选择` → `Project 覆盖` → `Environment 设置` → 项目根 `agenthub.json` → 内置默认**。

- **执行模式（`env_mode`）**：
  - **`local`**：直接在 Project 的 `workspace_root` 内运行，适合快速单线程修改、只读调研以及所有非 Git 目录。共享同一物理目录的多个 `local` 线程由引擎在 SQLite 写事务内强制写串行（同一物理目录同时至多一个未静默的写 Run），防止并发互踩。
  - **`worktree`**：为 Thread 创建独立 Git checkout 与工作分支，支持多智能体真正并行推进而不干扰主分支。
- **自定义托管位置与命名**：
  - 默认外置托管在 `<data_dir>/worktrees/`，避免在用户仓库中生成额外目录或修改 `.gitignore`；
  - 支持在 Environment 或 Project 设置中自定义任意绝对路径（如 `D:\worktrees`）或仓库内 `.worktrees`，以及分支前缀（默认 `agenthub/`）。
- **项目级声明式配置（`agenthub.json`，可选）**：
  - 支持声明 `defaultEnvMode`（`local | worktree`）、`ignoreRepositories`、自定义检查/脚本命令（如 `pnpm test`、`pytest`、`cargo test`）以及可选的 `worktreeSetup` 钩子。
  - **命令审批安全边界**：任何来自仓库文件的 `worktreeSetup` 或自定义布局命令，均以宿主系统用户身份运行；首次执行前必须由人类在桌面/Web 端对**精确命令原文**显式批准并按项目存储，命令文本改动即刻失效。Agent 自身永不可批准命令，且低于 `full_access` 模式的代理不得自动触发仓库 setup 脚本。
- **安全清理与生命周期**：
  - 删除或清理托管 Worktree 前，必须确认无活跃/排空进程；默认保护含未提交改动或未跟踪文件的 Worktree，不静默丢弃用户代码；移除 Project 记录永不删除磁盘原目录。

## 5. 执行自主度（`RuntimeMode`）与安全护栏

Thread 在输入框底部显式选择执行自主度，并与协议驱动的真实能力对齐（不伪造缺失模式，详见 [RFC-006](../006-harness-ecosystem-and-builtin-agent.md)）：

| `runtime_mode` | 行为边界 |
|---|---|
| `supervised` | 树内只读（T0）自动放行；树内常规写入与已识别测试/构建（T1）支持本轮放权；高风险或越界操作（T2）每次显式确认。 |
| `auto_edit` | 工作区内的文件读写与已识别测试/构建自动放行；高风险 Shell 命令、越界路径与外部写入仍需确认。 |
| `full_access` | 工作区内全自主执行，不弹常规审批，但保留完整事件审计与系统级路径边界记录。 |

所有模式下：澄清问题（clarification）始终直达用户；凭据不进入模型上下文、工作树与日志；路径写边界继续由 `os.OpenRoot` 与规范路径校验把关。

## 6. 无弹窗直聊、实时 Diff 与轻量收尾

- **零弹窗开聊**：选中 Project 或点 `+` 直接进入空白 Thread 输入页，输入框底部一行配置 `Harness`、`Local | Worktree`（含基线分支）与 `RuntimeMode`；发送首句即落库建 Thread 并启动首个 Turn，不再弹出重型前置表单。
- **实时工作区 Diff**：Git 关联的 Thread（无论 `local` 或 `worktree`）右侧随时读取当前工作区与基线分支的实时 Diff（Unified / Split），多仓项目支持按仓库筛选，不再要求先手动点 Capture 才能看到改动。
- **按需检查与轻量交付**：
  - 废除“必须跑内置 `go-test`/`go-vet` + 强制人工批准”的硬卡口；检查模板由 `agenthub.json` 或内置默认按需触发并绑定内容指纹 `AHG1`；
  - 保留 AgentHub 已验证的幂等交付、目标指纹 `AHT1` 与中断只读 Git 探测底座，对外交互收敛为轻量的「创建本地分支」或「应用到目标分支（带确认）」。
- **原生逃生舱**：工具栏提供「在文件管理器打开目录 / 复制路径 / 打开系统终端」，避免把所有系统操作都塞进工作台内部。

## 7. 客户端连接、测试与真机验收纪律

- **客户端状态与连接边界**：传输重试归单一连接监督器所有，区分传输连通性与数据新鲜度；断线重连只重建投影与补读输出游标，永不静默重放写命令。
- **测试分层与反脆弱纪律**：逻辑、状态机、权限、迁移与竞态问题在最低可执行层写行为回归测试（且修 Bug 必先验证去掉修复必红）；禁止在测试中依赖 `sleep` 或轮询等待异步完成，统一等待确定性事件或通道信号；不为纯视觉微调堆砌脆弱 DOM 断言。
- **Windows 原生桌面构建**：Windows 编译 `agenthub-desktop.exe` 必须使用 GUI 子系统（`-ldflags "-H=windowsgui"`），彻底消除启动黑框控制台及外部 Shell 扩展向 `stderr` 倾倒的警告。
- **Phase 1 真机验收硬清单**：每轮影响桌面端或核心流程的交付，除单测与 CI 外须完成端到端实机验证：
  1. Windows 冷启动无黑框、无控制台刷屏；
  2. 无报错打开普通空目录、多仓父目录与标准 Git 仓库；
  3. 零弹窗发起对话，并在输入框验证 `Local` / `Worktree` 与 `RuntimeMode` 切换；
  4. 使用真实本地 Harness 在普通目录与 Git Worktree 各完成一轮真实任务；
  5. Git 线程右侧实时展示 Diff，不卡死于硬编码 Go 检查，一键交付分支并落回执；
  6. 同一 Git 仓双 Worktree 并行运行不互扰，同一 `Local` 目录双线程写操作被事务串行拦截；
  7. 归档/删除托管 Worktree 线程安全回收目录；强杀进程重启后崩溃对账与草稿恢复正常。

## 8. Phase 1 明确不做（留待后续阶段）

- **内置完整 PTY 终端模拟器**：Phase 1 由「打开系统终端」逃生舱覆盖，避免过早引入跨平台 ConPTY 复杂度。
- **内置 Forge PR / Issue 托管与定时自动化**：Phase 1 坚持零外部账号与 Token 依赖，本地 Git 交付即止。
- **每轮 Turn 隐藏 Git ref 自动回滚**：留待实时 Diff 与交付体验稳定后再评估，避免过早操作用户 `.git` 引用空间。
- **Connect / Relay / IM 服务端实现**：Phase 1 仅保持 `environment_id`、`epoch` 与单调 `events.seq` 缝隙，阶段 2–6 详见 [RFC-005](../005-remote-access-and-evolution.md)。
