# 浏览器与桌面宿主

两个宿主使用同一份 `ui/` 构建产物。[host.ts](../../ui/src/lib/host.ts) 隔离宿主差异，[api.ts](../../ui/src/lib/api.ts) 发送业务请求。两端的仓库、任务、检查和交付都由[本机 API](../reference/local-api.md)处理。

| 边界 | 浏览器 | MyGo 桌面 |
|---|---|---|
| 启动 | `agenthub serve` 提供同源页面，用户兑换一次性链接 | [shell/main.go](../../shell/main.go) 在同一进程启动引擎并加载内嵌页面 `mygo://localhost/` |
| 连接 | 使用同源 Cookie，写请求附加 CSRF 头 | `HostService.Bootstrap` 提供当前引擎 URL、Bearer 和演示状态。Windows WebView2 的 HTTP Origin 为 `http://mygo.localhost` |
| 仓库授权 | `--allow` 可重复指定可登记的根目录。未显式指定时，引擎尝试使用已登记的仓库根 | `PickRepoDirectory` 弹出系统目录选择器，将用户选择的 Git 根加入授权范围并登记。取消选择不添加仓库 |
| 演示 | `agenthub demo` 在独立临时仓库启动 | 应用内可切换临时引擎，也可用 `--demo` 直接启动独立演示 |

## 桌面能力

[HostService](../../shell/host.go) 对来自页面的连接、目录选择、演示切换、外链及草稿操作核对调用页。只信任无用户信息、主机为 `localhost` 的 `mygo` 页面。窗口拦截离开该来源的导航。外链交给系统浏览器，仅接受通过校验且无内嵌凭据的 HTTPS URL。界面不接受任意文件读取或进程执行指令。

- `StartDemo` 保留主引擎，另启临时实例，返回新的连接信息和 `demo_work_id`。已在演示中时返回当前连接。演示期间禁用目录选择。
- 仅 `can_exit_demo` 为真时使用 `ExitDemo`。它切回主引擎并关闭临时实例。进入和退出时均清空宿主的草稿副本，界面应重新连接并加载快照。
- `--demo` 直接以演示作为唯一引擎，不能与 `--data-dir` 或 `--harnesses` 同用。退出该演示需关闭宿主。不同发行包的操作入口见[快速上手](../developer-quickstart.md#workbench-rc)。

## 界面和恢复

界面依据快照选择 Work，迟到的响应不能覆盖已切换的工作项。对话默认加载最近三轮，按需读取早期内容。收到含文件变化的新修订时展开审阅，同一修订刷新时保留收起状态。窄屏可在对话与审阅之间切换。

Windows 的[渲染恢复](../../shell/recovery.go)在 WebView2 浏览器或渲染进程异常退出时最多自动重载两次受信首页。重载后重新获取快照，恢复未发送的输入，不重放请求或审批。

[草稿副本](../../shell/workbench.go)只存在于宿主内存。`RestoreWorkbench` 分配新的 `page`，`SaveWorkbench` 仅接受当前页面递增的 `sequence`，按整份状态替换。最多保留 16 份草稿，单份正文最多 64 KiB，Work ID 最多 256 字节。运行器偏好按当前实例的有效 ID 过滤。正常退出后清空。

## 渲染与依赖

将 Agent 输出视为不可信文本。Markdown 可复制代码，禁止执行原始 HTML、加载外部图片或直接跳转链接。字体、样式及已知运行器的 [LobeHub Icons](https://github.com/lobehub/lobe-icons) 图标随包分发，自定义名称不决定资源路径。许可随 `licenses.txt` 提供。

`ui/src/components/ui/` 保存按主题调整的 shadcn/ui 控件，`ui/src/components/ai-elements/` 保存会话、消息和输入控件。升级 Radix Select 时核对 `ui/src/components/ui/radix-select.patch`，在两个宿主检查菜单、焦点恢复和样式限制。
