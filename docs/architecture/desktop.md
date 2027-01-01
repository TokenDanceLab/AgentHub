# 浏览器与桌面宿主

> 何时读：改动 `ui/` 页面结构、设计变量、组件边界、草稿恢复、原生逃生舱或 `shell/` 桌面宿主 IPC 时读。

两个宿主使用同一份 `ui/` 构建产物。[host.ts](../../ui/src/lib/host.ts) 隔离宿主差异，[api.ts](../../ui/src/lib/api.ts) 发送业务请求。两端的项目、线程、实时 Diff、检查和交付都由[本机 API](../reference/local-api.md)处理。

| 边界 | 浏览器 | MyGo 桌面 |
|---|---|---|
| 启动 | `agenthub serve` 提供同源页面，用户兑换一次性链接 | [shell/main.go](../../shell/main.go) 以 GUI 子系统（Windows `-ldflags "-H=windowsgui"`，经 [gen-win-syso.py](../../scripts/release/gen-win-syso.py) 嵌入图标与 `VS_VERSIONINFO`，无黑框控制台）启动同进程引擎并加载内嵌页面 `mygo://localhost/`；开发期支持 `--dev-url` 直连 Vite 热更新 |
| 连接 | 使用同源 Cookie，写请求（`POST/PATCH/DELETE`）附加 CSRF 头 | `HostService.Bootstrap` 提供当前引擎 URL、Bearer 和演示状态。Windows WebView2 的 HTTP Origin 为 `http://mygo.localhost` |
| 目录授权 | `--allow` 可重复指定任意可登记根目录 | `PickProjectDirectory` 弹出系统目录选择器，将用户选择的任意文件夹加入授权范围并注册为 `Project`；`PickDirectory` 用于选择自定义 Worktree 根目录 |
| 逃生舱 | 路径复制 | `OpenDirectory` 与 `OpenTerminal` 经受控白名单校验（仅允许已授权项目或受管 Worktree 目录，无 shell 拼接注入）直接拉起系统文件管理器与终端 |
| 演示 | `agenthub demo` 在独立临时目录启动 | 应用内可随时切换临时演示引擎，也可用 `--demo` 直接启动独立演示 |

## 桌面宿主 IPC 边界

[HostService](../../shell/host.go) 与 [escape.go](../../shell/escape.go) 对来自页面的连接、目录选择、原生打开目录/终端、演示切换、外链及草稿操作严格核对调用页来源。只信任无用户信息、主机为 `localhost` 的 `mygo` 页面；窗口拦截离开该来源的导航；外链仅接受无内嵌凭据的 HTTPS URL。

- `StartDemo` 保留主引擎，另启临时演示实例，返回新的连接信息和 `demo_thread_id`。演示期间禁用目录选择。
- 仅 `can_exit_demo` 为真时使用 `ExitDemo`，切回主引擎并关闭临时演示实例。进入与退出时均清空宿主内存草稿副本。
- `--demo` 直接以演示作为唯一引擎，不能与 `--data-dir` 或 `--harnesses` 同用。

## 界面组织与恢复

工作台采用三栏 ADE 布局与独立全页设置视图：

- **左侧项目与线程栏**：展示可折叠的项目树、紧凑单行线程列表（含后台完成未读提示与行内重命名/操作菜单）以及底部 Agents 概览、全局设置与主题切换。
- **中间执行画布**：零弹窗直发式对话区，结构化工作日志（`reasoning`/`tool`/`message`）自动收拢为有界可滚动卡片并在轮次结束后折叠；输入框运行期间持续可编辑，支持 `@file` 文件引用、`/` 斜杠命令、`↑`/`↓` 历史回溯、持久化追问队列、按线程内联切换 Agent/模型/思考强度/`Local | Worktree` 与权限卡固定停靠。
- **右侧可拖拽工作区检查器**：面向所有目录提供 **Files** 文件浏览与可扩展产物预览注册表（[previewers.tsx](../../ui/src/features/files/previewers.tsx)，支持 Markdown、交互式 HTML 沙箱、代码、PDF、Office、CSV/TSV、图片）；Git 仓库额外提供 **Changes**（实时 Unified/Split 词级差异）与 **Checks & Ship** 面板。
- **框架无关客户端运行时与薄状态层**：协议类型集中在 [protocol.ts](../../ui/src/types/protocol.ts)，可实例化多环境客户端位于 [client.ts](../../ui/src/runtime/client.ts)，单一传输连接监督器（抖动退避 + 前台 `/v2/health` 探活）位于 [connection.ts](../../ui/src/runtime/connection.ts)；页面偏好与快照投影经零依赖的 [store.ts](../../ui/src/lib/store.ts) 与 `ui/src/state/` 管理。

Windows 的[渲染恢复](../../shell/recovery.go)在 WebView2 进程异常退出时最多自动重载两次受信首页，重载后从快照和内存草稿副本恢复当前 `thread_id` 与未发送输入，不重放请求或审批。

[草稿副本](../../shell/workbench.go)仅存于宿主内存：`RestoreWorkbench` 分配新 `page`，`SaveWorkbench` 仅接受递增 `sequence`，最多保留 16 份草稿（单份 ≤64 KiB，ID ≤256 字节），正常退出后清空。

## UI 设计约束与静态门禁

- **单一语义色板**：所有颜色集中定义在 [theme.css](../../ui/src/styles/theme.css) 的 `:root`、`[data-theme="dark"]` 与 `@theme inline`，并同步更新 `<meta name="color-scheme">` 与标准滚动条属性。除 `theme.css` 与图标资源外，禁止裸 hex、`rgb()/rgba()/hsl()` 或原始 Tailwind 调色板类。
- **克制视觉层次**：带填充底色的胶囊与选中行不叠加多余边框；输入框、浮层和高风险权限卡保留结构边界。界面不展示内部缩写或协议术语（如 `AHG1`、`T1`、`Draining`）。
- **清晰图标与无障碍**：所有纯图标按钮（`<Button size="icon*">`）必须声明 `aria-label`。
- **分层零越界与显式状态**：`ui/src/types/` 仅允许纯类型导入；`ui/src/runtime/` 保持框架无关（禁导入 React、`components/` 或 `features/`）；`ui/src/components/` 仅做纯展示与回调分发，禁止运行时引入 `ui/src/lib/{api,host,events}.ts`、`ui/src/runtime/` 或 `ui/src/features/`（允许 `import type`），也不得直接调用 `fetch`/`EventSource`/`WebSocket`。宿主桥接统一收口于 `ui/src/lib/host.ts`。
- **机器门禁**：[boundaries.test.ts](../../ui/test/boundaries.test.ts) 随 `make ui-check` 与 CI `frontend-required` 自动校验上述规则，违规时附带直接改法。
