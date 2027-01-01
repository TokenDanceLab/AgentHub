# pkg/ — AgentHub 共享 Go 模块

AgentHub 的共享 Go module（`github.com/TokenDanceLab/AgentHub/pkg`），由根 [go.work](../go.work) 与 `engine/`、`shell/` 一起联编。只放跨模块复用的低层原语，不依赖业务包。

| 包 | 职责 |
|---|---|
| `pathguard/` | 基于真实路径（解析符号链接与 junction）的目录越界校验：`NormalizedRealPath`、`IsPathWithin`、`ResolveWithin` |
| `worktree/` | 并发 Agent 线程的 Git worktree 隔离：在允许列表内创建、列出、清理 worktree 与 `agenthub/thread-*` 分支 |
| `winjob/` | Windows 子进程树监督：Job Object `KILL_ON_JOB_CLOSE`、启动后归属再恢复、退出前等待进程树静默 |

## 验证

```bash
go -C pkg test ./pathguard ./worktree
go -C pkg test ./winjob   # Windows
```

具体接口契约见各包注释。
