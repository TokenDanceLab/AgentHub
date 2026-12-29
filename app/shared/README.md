# @agenthub/shared

`app/shared/` 是 Desktop 和 Web 共用的前端包，负责服务端客户端合同、类型、事件、错误解析、Diff 工具、上下文统计、assistant-ui 对话面（`src/ui/assistant-ui`）与通用 UI 组件。它不直连本地 Daemon 或 Agent CLI；REST/WS 方法和 DTO 由 shared 统一，平台层只注入 base URL、认证存储与 Desktop host IPC 胶水。

## 职责

| 模块 | 路径 | 说明 |
|---|---|---|
| `@shared/types` | `src/types.ts` | Edge REST 响应、Run、Thread、Agent Runtime 能力等共享类型 |
| `@shared/events` | `src/events.ts` | Edge WebSocket typed events |
| `@shared/hubEvents` | `src/hubEvents.ts` | Hub WebSocket event 常量和类型 |
| `@shared/hub/hubEventReactor` | `src/hub/hubEventReactor.ts` | 按端刷新 Hub 查询缓存，更新会话置顶状态，在检测到缺帧或重连后同步消息 |
| `@shared/hub/hubClient` | `src/hub/hubClient.ts` 及 `src/hub/hubClient*` 模块 | Hub REST/WS 方法、DTO、payload 和 transport SSOT；平台 API 文件只能是 thin shell |
| `@shared/api/auth` | `src/api/auth/` | Hub 认证状态机 SSOT（OIDC PKCE、token 生命周期、refresh fallback、logout 清理）；平台只注入 Port 实现 |
| `@shared/errors` | `src/errors.ts` | `api/conventions.md` 错误格式解析 |
| `@shared/diff` | `src/diff.ts` | Diff 解析和展示辅助 |
| `@shared/context/*` | `src/context/` | 上下文用量和 token breakdown 工具 |
| `@shared/ui` | `src/ui/` | Desktop/Web 共用 UI 组件、测试和 Storybook story |
| `@shared/ui/assistant-ui` | `src/ui/assistant-ui/` | assistant-ui 对话与线程列表渲染（`AssistantConversation` / `AssistantThreadList`） |
| `src/chatview/` | `src/chatview/` | chatview 共享层：i18n、typing presence、failedToastKey 与 RowItem 类型/卡片 |

端级 workbench shell 位于 `app/workbench/`（`@agenthub/workbench`），依赖方向固定为 workbench → shared 单向。

## 使用

Desktop 和 Web 通过路径别名导入：

```typescript
import type { AgentInfo, HealthResponse, RunInfo } from '@shared/types';
import type { EventEnvelope } from '@shared/events';
import { parseError } from '@shared/errors';
import { Button, StatusBadge } from '@shared/ui';
import { AssistantConversation } from '@shared/ui/assistant-ui/AssistantConversation';
```

新增通用类型、组件或工具先放这里，再由 Desktop/Web 消费。不要在 `app/desktop-ui/` 或 `app/web/` 内复制一套本地共享组件。

`@agenthub/shared` 没有根 barrel：所有消费方从具体子路径导入（Desktop/Web/Workbench 用 `@shared/*` 路径别名），新增公开子路径时同步 `package.json` 的 `exports`。

## AgentHub 术语

共享类型命名必须区分 Agent Runtime / Agent Profile / Agent Configuration / Execution Target；定义见 [docs/architecture.md](../../docs/architecture.md)「核心产品概念」，API 字段映射见 [api/README.md](../../api/README.md)。如果旧接口仍使用 `agentId` 表示 adapter ID，应在 shared 类型或 API client 边界处做清晰注释，避免 UI 把 Runtime 当作用户可管理 Profile 展示。

## UI 规范

- 通用组件放 `src/ui/`，并从 `src/ui/index.ts` barrel export。
- 新组件放 `src/ui/`，必须同时提供同目录 `*.test.tsx`、`*.stories.tsx`，并按根 [AGENTS.md](../../AGENTS.md) 的组件验收与验证纪律检查。
- 样式使用 CSS Modules 和项目 OKLCH token，避免硬编码颜色。
- Desktop 的 Storybook 读取 shared UI story：`cd app/desktop-ui && pnpm storybook`。

## 验证和已知限制

shared 有独立的测试和类型检查脚本；涉及平台胶水时再补消费者验证：

```powershell
cd app
corepack pnpm --filter @agenthub/shared test
corepack pnpm --filter @agenthub/shared lint
corepack pnpm --filter @agenthub/desktop typecheck
corepack pnpm --filter @agenthub/web typecheck
corepack pnpm --filter @agenthub/web build
```

已知限制：`app/shared/src/ui` 的 React 类型解析和 pnpm 跨包虚拟存储会影响部分 shared-ui 测试/typecheck。
