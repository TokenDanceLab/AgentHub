# RFC-002 · 通用 Harness 抽象、协议驱动与进程树托管

> **Implemented · 历史定稿快照**　本文已冻结，不再随代码更新。现行契约见[Harness Profile 与 ACP](../../reference/harnesses.md)和[运行与资源释放](../../architecture/storage.md#运行与物理目录写锁)。

- **核心模块**：`engine/internal/harness`、`engine/internal/proc`、`pkg/winjob`、`pkg/pathguard`

AgentHub 将执行层拆为四个正交层次：**进程树与环境边界**、**协议驱动**、**声明式 Harness Profile**、**持久化审批闸门**。内核仅依赖窄接口 `HarnessDriver`，新增 Coding Agent 工具只需声明 Profile 或增加一个轻量驱动，无需改动状态机、存储、Git 适配或 UI。

## 1. 分层拓扑

```text
engine/internal/app & domain  (HarnessRegistry · HarnessDriver · InteractionBroker)
   │
   ▼
engine/internal/harness
   ├── acp/   ACP over stdio JSON-RPC (codex-acp, claude-acp, opencode-acp, agy, tdagent-acp)
   └── cli/   通用 CLI / stream-json 驱动 (pi, dsh, 自定义 CLI)
   │
   ▼
engine/internal/proc  (ProcessSupervisor · EnvSanitizer · 脱敏 stderr 尾缓冲)
   ├── Windows : pkg/winjob (挂起入 Job + KILL_ON_JOB_CLOSE + WaitQuiescent)
   ├── Linux   : Setpgid + Pdeathsig + 负 PGID 组信号
   └── macOS   : Setpgid + 负 PGID 组信号
```

协议驱动禁止直接绕过 `engine/internal/proc` 启动子进程，所有子进程统一纳入进程树监管与环境变量清洗。

## 2. 声明式 Profile 与能力边界

内置配置定义在 `engine/internal/harness/profiles.go`，支持通过 `--harnesses <file.json>` 覆盖或扩展自定义运行器。每个 Profile 声明协议、可执行文件、参数模板、允许透传的认证环境变量白名单以及真实能力（`Streaming`、`SessionResume`、`InteractivePermissions`）：

| 内置 ID | 协议 | 默认入口 | 能力说明 |
|---|---|---|---|
| `codex-acp` | `acp` | `codex-acp` | 流式输出、交互权限、会话续接协商 |
| `claude-acp` | `acp` | `claude-agent-acp` | 流式输出、交互权限、会话续接协商 |
| `opencode-acp` | `acp` | `opencode acp` | 流式输出、交互权限、会话续接协商 |
| `agy` | `acp` | `agy` | 流式输出、交互权限、会话续接协商 |
| `tdagent-acp` | `acp` | `tdagent acp` | 流式输出、会话续接协商（可选外部运行器） |
| `pi` | `cli` | `pi -p --mode json {{prompt}}` | 流式 JSON 输出，交付前统一审阅与检查 |
| `dsh` | `cli` | `dsh` | 流式文本输出，交付前统一审阅与检查 |

ACP 的 `SessionResume` 仅代表允许协商，实际续接方式（`session/resume`、`session/load` 或仅新建会话）以每次运行握手时的对端声明为准。CLI 驱动不通过 shell 拼接用户指令，避免命令注入。

## 3. 进程树回收与环境清洗

- **Windows**：通过 `pkg/winjob` 挂起创建进程并绑定 `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`，宿主被强杀或关闭时内核自动清理整棵子进程树；取消后通过 `WaitQuiescent` 确认活跃进程归零才释放 Work 写锁。
- **Unix**：使用独立进程组（`Setpgid`，Linux 额外设置 `Pdeathsig`），按 `SIGTERM → 宽限期 → SIGKILL` 回收整个进程组。
- **环境隔离**：默认仅构造最小系统白名单环境，剥离 `AGENTHUB_*` 与无关系统凭据；Harness 进程仅透传其 Profile 显式声明的 `AuthEnvKeys`；Check 进程不透传模型 API Key。所有推流输出与日志在落盘前遮盖非系统环境变量值。

## 4. 三档持久化审批（`InteractionBroker`）

| 档位 | 适用范围 | 行为 |
|---|---|---|
| **T0** | 隔离 worktree 内的只读操作 | 经 `pkg/pathguard` 校验路径边界后自动放行并记事件 |
| **T1** | worktree 内的文件编辑、常规构建与测试 | 支持「仅批准本次」「本轮 Run 内同类放行」或「拒绝」 |
| **T2** | 破坏性操作、网络写操作、无路径编辑或未识别工具 | 禁止同类放行，强制逐次确认；越界路径直接拒绝 |

所有待决请求落盘提交后才通知界面；Run 取消或引擎重启一律按 fail-closed 拒绝未决请求并清空 Run 级授权。
