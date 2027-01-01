# 浏览器与桌面宿主

> 何时读：改动 `ui/` 页面结构、设计变量、组件边界、扩展注册表、国际化、连接运行时、草稿恢复、原生逃生舱或 `shell/` 桌面宿主 IPC 时读。

两个宿主使用同一份 `ui/` 构建产物。[host.ts](../../ui/src/lib/host.ts) 隔离宿主差异，[api.ts](../../ui/src/lib/api.ts) 发送业务请求。两端的项目、线程、实时 Diff、检查和交付都由[本机 API](../reference/local-api.md)处理。

| 边界 | 浏览器 | MyGo 桌面 |
|---|---|---|
| 启动 | `agenthub serve` 提供同源页面，用户兑换一次性链接 | [shell/main.go](../../shell/main.go) 基于 MyGo `v1.0.0-beta.20`（[shell/go.mod](../../shell/go.mod)），以 GUI 子系统（Windows `-ldflags "-H=windowsgui"`，经 [gen-win-syso.py](../../scripts/release/gen-win-syso.py) 嵌入图标与 `VS_VERSIONINFO`，无黑框控制台）启动同进程引擎并加载内嵌页面 `mygo://localhost/`；开发期支持 `--dev-url` 直连 Vite 热更新；可带可选位置参数 `<folder>` 直接打开并登记目录 |
| 连接 | 使用同源 Cookie，写请求（`POST/PATCH/DELETE`）附加 CSRF 头 | `HostService.Bootstrap` 提供当前引擎 URL、Bearer 和演示状态。Windows WebView2 的 HTTP Origin 为 `http://mygo.localhost` |
| 目录授权 | `--allow` 可重复指定任意可登记根目录 | `PickProjectDirectory` 弹出系统目录选择器，将用户选择的任意文件夹加入授权范围并注册为 `Project`；`PickDirectory` 用于选择自定义 Worktree 根目录 |
| 逃生舱 | 路径复制 | `OpenDirectory`、`OpenFile` 与 `OpenTerminal` 经受控白名单校验（仅允许已授权项目或受管 Worktree 目录，无 shell 拼接注入）直接拉起系统文件管理器、默认程序与终端；`OpenDataDir` 打开应用数据目录，`Notify` 发送原生系统通知，`SetAttentionCount` 同步窗口标题、托盘提示与角标 |
| 演示 | `agenthub demo` 在独立临时目录启动 | 应用内可随时切换临时演示引擎，也可用 `--demo` 直接启动独立演示 |

## 桌面宿主 IPC 边界

[HostService](../../shell/host.go) 与 [escape.go](../../shell/escape.go) 对来自页面的连接、目录选择、原生打开目录/终端、数据目录、系统通知、演示切换、外链及草稿操作严格核对调用页来源。只信任无用户信息、主机为 `localhost` 的 `mygo` 页面；窗口拦截离开该来源的导航；外链仅接受无内嵌凭据的 HTTPS URL。

- `OpenDataDir` 校验调用页来源后打开宿主管理的应用数据目录；`Notify` 经 `HostService.Notify` 把标题与正文作为参数交给原生宿主发送系统通知，浏览器宿主回退到 Web `Notification` API。
- `OpenFile` 仅接受受信调用页，先经 [escape.go](../../shell/escape.go) 的 `existingFile` 解析符号链接得到规范路径并确认目标为已存在的普通文件，再核对位于引擎当前授权根目录内（目录、缺失文件、指向目录的链接与越权符号链接均拒绝），随后以参数数组直接拉起系统默认程序（Windows `rundll32.exe url.dll,FileProtocolHandler`，macOS `open`，Linux `xdg-open`），不经过 shell；演示模式、宿主关闭或开启器不可用时返回错误。
- `SetAttentionCount` 接收非负计数（负数归零；拒绝非受信调用页与已关闭宿主），在 UI 线程按序设置窗口标题与托盘提示为 `(N) AgentHub`（零时 `AgentHub`）并调用 `mygo.App.SetBadgeCount(N)`。页面在等待介入线程集合变化时同步 `document.title` 并以 best-effort 方式调用该方法，失败不阻塞工作台。
- 窗口尺寸与位置由 [window_state.go](../../shell/window_state.go) 持久化到 `<data_dir>/window-state.json`（仅在非演示模式且具备数据目录时启用，单文件上限 64 KiB，键长 ≤64 字符，临时文件原子替换写入）；读取时按当前连接的显示器工作区与最小尺寸 `800×580` 夹紧，尺寸被改写时丢弃旧像素坐标交由 MyGo 重新适配。
- 启动位置参数 `<folder>` 最多一个，不能与 `--demo` 同用，且必须是已存在目录；启动时在 10 秒超时内经 `AllowAndRegisterProject` 授权并登记为项目，通过 `BootstrapInfo.opened_folder` 告知前端。
- 同一数据目录已有引擎运行（或 CLI 持有数据目录锁）时，桌面壳的启动返回 `ENGINE_LOCKED`：`start` 将其识别为 `errEngineLocked`，由 `handleStartError` 发送标题为 `AgentHub` 的原生通知「AgentHub is already running. Switch to the existing AgentHub window instead of starting a second copy.」，通知不可用时向 stderr 输出同句提示并以正常退出（0）收尾，不视为启动故障。
- `StartDemo` 保留主引擎，另启临时演示实例，返回新的连接信息和 `demo_thread_id`。演示期间禁用目录选择、文件打开与数据目录打开。
- 仅 `can_exit_demo` 为真时使用 `ExitDemo`，切回主引擎并关闭临时演示实例。进入与退出时均清空宿主内存草稿副本。
- `--demo` 直接以演示作为唯一引擎，不能与 `--data-dir`、`--harnesses` 或 `<folder>` 同用。

## 界面组织与恢复

工作台采用三栏 ADE 布局与独立全页设置视图：

- **左侧项目与线程栏**：展示可折叠的项目树、紧凑单行线程列表（含后台完成未读提示与行内重命名/操作菜单）以及底部 Agents 概览、全局设置与主题切换。
- **中间执行画布**：零弹窗直发式对话区，结构化工作日志（`reasoning`/`tool`/`message`，以及 `plan` 计划项与 `usage` 用量项）自动收拢为有界可滚动卡片并在轮次结束后折叠；输入框运行期间持续可编辑，支持 `@file` 文件引用、`/` 斜杠命令（含 `harness_commands` 声明的运行器会话命令）、`↑`/`↓` 历史回溯、持久化追问队列、按线程内联切换 Agent/模型/思考强度/`Local | Worktree` 与权限卡固定停靠。`Ctrl/Cmd+F`（或命令面板 **Find in conversation**）在会话顶部打开线程内查找，仅搜索当前已渲染轮次中的可见文本：大小写不敏感的字面匹配，查询上限 200 字符，实时显示 `当前 / 总数` 并在无结果时提示，`Enter` / `Shift+Enter` 或上下按钮循环跳转，`Esc` 关闭并恢复先前焦点；可用时经 CSS Custom Highlight API 高亮全部与当前匹配并滚动至视口中央（尊重 `prefers-reduced-motion`），设置页打开或存在模态对话框时不拦截快捷键。新增的 `plan` / `usage` / `notice` 运行项同样经该区域渲染。
- **右侧可拖拽工作区检查器**：面向所有目录提供 **Files** 文件浏览与可扩展产物预览注册表（[previewers.tsx](../../ui/src/features/files/previewers.tsx)，支持 Markdown、交互式 HTML 沙箱、代码、PDF、Office、CSV/TSV、图片）；Git 仓库额外提供 **Changes**（实时 Unified/Split 词级差异）与 **Checks & Ship** 面板。检查器标签经 [inspectorRegistry.tsx](../../ui/src/features/review/inspectorRegistry.tsx) 注册表登记（见[前端可扩展注册表缝隙](#ui-extension-seams)）。
- **框架无关客户端运行时与薄状态层**：协议类型集中在 [protocol.ts](../../ui/src/types/protocol.ts)，可实例化多环境客户端位于 [client.ts](../../ui/src/runtime/client.ts)，单一传输连接监督器位于 [connection.ts](../../ui/src/runtime/connection.ts)（见[客户端连接运行时不变量](#connection-runtime)）；页面偏好与快照投影经零依赖的 [store.ts](../../ui/src/lib/store.ts) 与 `ui/src/state/` 管理。

跨平台的[渲染恢复](../../shell/recovery.go)覆盖 Windows WebView2（`browser-exited` / `crashed`）、macOS WKWebView（`terminated`）与 Linux WebKitGTK（`crashed` / `exceeded memory limit`）：渲染进程异常退出时最多自动重载两次受信首页，重载后从快照和内存草稿副本恢复当前 `thread_id` 与未发送输入，不重放请求或审批。

[草稿副本](../../shell/workbench.go)仅存于宿主内存：`RestoreWorkbench` 分配新 `page`，`SaveWorkbench` 仅接受递增 `sequence`，最多保留 16 份草稿（单份 ≤64 KiB，ID ≤256 字节），正常退出后清空。

## 客户端连接运行时不变量

<a id="connection-runtime"></a>

[connection.ts](../../ui/src/runtime/connection.ts) 的 `createConnectionSupervisor` 为每个环境提供唯一连接监督器，经 [events.ts](../../ui/src/lib/events.ts) 的 `subscribe` 接入、由 [controls.ts](../../ui/src/features/shell/controls.ts) 的 `useEngine` 消费；[client.ts](../../ui/src/runtime/client.ts) 的 `createEngineClient` 不持有全局单例，可按 `TransportConfig` 并实例化多个环境客户端。以下不变量由 [runtime-connection.test.ts](../../ui/test/runtime-connection.test.ts) 守卫：

- **单一重连所有权**：传输重试只归监督器所有，页面与状态层不得自建并发重连循环。同源浏览器使用原生 `EventSource`；带 Bearer 或自定义 `baseURL` 的连接使用 `fetch` SSE 流，断流后按 `computeBackoffMs` 执行抖动指数退避（300ms 起、25% 随机抖动、封顶 5s），仅在流成功建立后归零。
- **前台探活优先**：页面回到前台（`visibilitychange`）或触发 `online` 时，先经 `probeHealth` 探测 `/api/v1/health`；探活成功且当前在线只补一次刷新，不拆健康流重连；仅探活失败或确未在线时才重开流（探活失败先标记 `reconnecting`）。
- **连通性与新鲜度分离**：传输层 `online` 只表达 SSE 连接是否连通；`syncing` 独立表达选中切换、写命令提交后或快照刷新中的同步状态，`locked = busy || syncing || !online`。瞬时快照刷新失败只令 `online` 为假并锁住写入，不立即展示告警：重连横幅 `reconnecting` 仅在曾成功连接后、持续离线超过 1.5s 宽限期才置位（`scheduleReconnecting`），短暂抖动不闪黄色提示条；恢复连通时立即清除。
- **重连只补读，不重放写命令**：连接建立、流恢复与 SSE `change` 帧只经 50ms 去抖触发 `refreshSoon` → `/api/v1/snapshot` 重读当前快照，`delta` 帧携带 `seq` 交由状态层按序应用；每次 `refresh` 以新的 `AbortController` 中止未完成的旧请求，过期响应不得覆盖新状态。写操作只能通过 `submit()` 显式发起，要求当前 `online`、非写入中且持有连接；重连流程绝不静默重放待处理的写命令。

## 前端可扩展注册表缝隙（UI Extension Seams）

<a id="ui-extension-seams"></a>

工作台将可扩展点统一收口为 4 个开放注册表；新增能力优先挂注册表，而非修改核心壳层或分发组件：

| 扩展点 | 文件与注册 API | 扩展方式 |
|---|---|---|
| 产物预览器 | [previewers.tsx](../../ui/src/features/files/previewers.tsx) · `registerPreviewRenderer(kind, renderer)` | 按 `FilePreviewKind` 覆盖渲染器，`FilesPane` 只调用 `renderArtifactPreview`；内置 PDF、图片、HTML 沙箱、Markdown、Office 文档、表格、幻灯片、代码/文本与二进制兜底 |
| 右侧检查器标签 | [inspectorRegistry.tsx](../../ui/src/features/review/inspectorRegistry.tsx) · `registerInspectorTab` | 向右侧检查器追加标签页（Files、Changes、Checks & Ship 等内置标签经同一注册表登记），`Review` 壳层按注册结果渲染标签与面板 |
| 命令注册表 | [commandRegistry.ts](../../ui/src/features/shell/commandRegistry.ts) · `registerCommandProvider(provider)` | 返回注销函数；`resolveCommands(ctx)` 按 `order` 合并各 provider 的 `provide(ctx)`，统一供给命令面板（`Ctrl+K`）；核心已注册 `core.workbench` 与 `core.threads` |
| 国际化语言包 | [i18n/index.ts](../../ui/src/i18n/index.ts) · `registerLocale(id, label, messages)` | 注册 `Partial<MessageBundle>` 语言包；设置页语言列表与系统语言探测自动感知，缺失键回退 `en` |

## 国际化契约（i18n）

[i18n/index.ts](../../ui/src/i18n/index.ts) 以零外部依赖实现响应式多语言，底层复用 [store.ts](../../ui/src/lib/store.ts) 的 `useSyncExternalStore` 薄存储：

- **默认语言与热切换**：初始偏好为 `auto`，按 `navigator.language` 解析（`zh*` → `zh-CN`，其余按已注册语言前缀匹配，未命中回退 `en`）；设置页「General → Language」在 `Auto` 与 `listLocales()` 列出的语言间即时热切换，偏好持久化到 `localStorage`（`agenthub.locale`）并同步 `<html lang>`。无 `navigator` 的测试环境回退 `en`。
- **类型化键值与回退**：键联合 `MessageKey` 由 [en.ts](../../ui/src/i18n/en.ts) 的 `as const` 字典推导，`t(key, vars)` 在编译期约束键名，`{name}` 占位符按 `vars` 插值替换；内置 `en` 与 `zh-CN`，`zh-CN` 覆盖全部英文键（[i18n.test.ts](../../ui/test/i18n.test.ts) 守卫），任意语言包缺键按「当前语言 → `en` → 键名」回退。
- **翻译边界**：界面交互文案（按钮、标签、空态、`aria-label`、设置项、命令标题）统一走 `t()`；一句一条键，禁止把整句拆成可翻译碎片再拼接，变量经插值传入。产品名（AgentHub）、智能体与模型 ID、命令、文件路径、URL、快捷键字形与键名、用户输入以及服务端原始日志与报错原文保持原样（出现在句中时作为变量或独立文本渲染）。

## UI 设计约束与静态门禁

- **单一语义色板与集中动效体系**：所有颜色与动效曲线（`--ease-out`、`--ease-in-out`、`--ease-drawer` 与时长阶梯）集中定义在 [theme.css](../../ui/src/styles/theme.css) 的 `:root`、`[data-theme="dark"]` 与 `@theme inline`，并同步更新 `<meta name="color-scheme">` 与标准滚动条属性；组件触觉反馈、浮层入场与骨架闪烁统一收敛于 [motion.css](../../ui/src/styles/motion.css)（仅使用 GPU 合成的 `transform`/`opacity`、按钮按下 `scale(0.97)`、Popovers/Selects 按触发源 `transform-origin` 展开、高频键盘命令面板保持 0ms 零动画、完整响应 `prefers-reduced-motion`）。除 `theme.css` 与图标资源外，禁止裸 hex、`rgb()/rgba()/hsl()` 字面量与原始 Tailwind 调色板类；JSX 中禁止内联 `style` 属性与 `dangerouslySetInnerHTML`（样式走语义 token 类，不可信内容按纯文本或安全 React 节点渲染）。
- **克制视觉层次**：带填充底色的胶囊与选中行不叠加多余边框；输入框、浮层和高风险权限卡保留结构边界。界面不展示内部缩写或协议术语（如 `AHG1`、`T1`、`Draining`）。
- **清晰图标与无障碍**：所有纯图标按钮（`<Button size="icon*">`）必须声明 `aria-label` 或 `aria-labelledby`；图标按钮尺寸仅使用 `icon` / `icon-xs` / `icon-sm` / `icon-lg`。
- **分层零越界与显式状态**：`ui/src/types/` 仅允许纯类型导入；`ui/src/runtime/` 保持框架无关（禁导入 React、`components/`、`features/` 与 `App`）；`ui/src/components/` 仅做纯展示与回调分发，禁止运行时引入 `ui/src/lib/{api,host,events}.ts`、`ui/src/runtime/` 或 `ui/src/features/`（允许 `import type`），也不得直接调用 `fetch`/`EventSource`/`WebSocket`；宿主桥接 `window.mygo`/`__mygo` 只能经 `ui/src/lib/host.ts` 访问；外部依赖仅限 `ui/package.json` 已声明的包，且不得相对导入 `ui/src` 之外的文件。状态以显式判别联合表达，如 `TransportHealth = 'connecting' | 'connected' | 'reconnecting' | 'offline'` 与相互独立的 `online` / `syncing` / `reconnecting`。
- **机器门禁**：[boundaries.test.ts](../../ui/test/boundaries.test.ts) 随 `make ui-check` 与 CI `frontend-required` 自动扫描 `ui/src`，每条违规附带直接改法；测试同时用负例夹具自检各检测器，确保门禁本身不静默失效。
