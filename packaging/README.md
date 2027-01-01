# AgentHub 打包

> 何时读：准备构建 AgentHub 原生 Windows 安装包，或规划 WinGet / macOS `.dmg` 分发时。

本目录维护面向终端用户的安装包配方。当前只包含 Windows 原生安装包（Inno Setup 6）；由 `scripts/release/package-workbench.py` 产出的 zip / tar.gz 归档仍由发布流水线负责。

## Windows 安装包（Inno Setup 6）

- 安装脚本：[packaging/windows/agenthub.iss](windows/agenthub.iss)
- 构建脚本：[scripts/release/build-windows-installer.py](../scripts/release/build-windows-installer.py)

### 前置条件

- Windows x64 环境；
- 已生成 `agenthub-desktop.exe` 与 `agenthub.exe`（例如执行 `make build-shell` 与 `make build-engine-ui`，产物位于 `dist/`）；
- 安装 Inno Setup 6（`winget install JRSoftware.InnoSetup`），或使用 `--dry-run` 只做校验。

### 构建

```powershell
python scripts/release/build-windows-installer.py --stage-dir dist --output-dir dist
```

- `--version` 默认读取 `ui/package.json` 中的 workbench 版本，也可显式传入（接受 `0.1.0` 或 `v0.1.0-rc.1`）；
- `--stage-dir` 需包含 `agenthub-desktop.exe` 与 `agenthub.exe`；脚本会自动附上仓库根目录的 `LICENSE`，并在存在时一并打包 `THIRD_PARTY_NOTICES.md` 与 UI 依赖声明 `UI-LICENSES.txt`；
- `--icon` 可选，默认使用 `shell/icon.png` 并转换为多尺寸 `.ico`；
- `--dry-run` 校验版本、安装脚本与暂存文件，不要求本机已安装 Inno Setup；
- 产物为 `AgentHub-Setup-<version>-windows-amd64.exe`，脚本输出路径、大小与 SHA-256。

也可以直接用 ISCC 编译，通过 `/DMyAppVersion`、`/DMyVersionQuad`、`/DMySourceDir`、`/DMyOutputDir`、`/DMyIconFile`、`/DMyChineseIsl` 传入参数（均为可选）。

### 安装器行为

- 默认按当前用户安装到 `%LocalAppData%\Programs\AgentHub`，不触发 UAC；安装时可在对话框中选择为所有用户安装；
- 创建开始菜单项；桌面快捷方式与“将 agenthub 命令行加入用户 PATH”均为可选任务（默认不勾选）；
- PATH 修改直接读写 `HKCU\Environment\Path`（保持 `REG_EXPAND_SZ`），只增删自身目录，卸载时不会破坏其它条目；
- 固定 `AppId`，升级原地覆盖、不产生重复卸载项；
- 卸载和升级不会删除 `%AppData%\AgentHub` 中的用户数据；
- 默认英文界面；若 Inno Setup 的 `Languages` 目录或 `packaging/windows/` 下存在 `ChineseSimplified.isl`，自动启用简体中文界面。

## 后续分发（尚未实现）

- **WinGet**：为每个正式版本提交 `AgentHub-Setup-<version>-windows-amd64.exe` 的 manifest，`InstallerSha256` 直接复用构建脚本输出的 SHA-256；当前 `release.yml` 尚未自动构建或上传安装包。
- **macOS `.dmg`**：需要将 Go 原生二进制打包为 `.app` 并做 Developer ID 签名与公证，另行设计，不在本目录现有脚本范围内。
