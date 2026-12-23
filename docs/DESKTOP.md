# 桌面版（MyGo）

文疏的 Windows 桌面版是一个 **MyGo + Go + WebView2** 的单二进制应用：前端（React + pdf.js）构建产物与 tiny OCR 模型都内嵌在 `Wenshu.exe` 中，不再包含 Electron、Node 运行时或本地 HTTP 代理端口。

## 开发

需要 Node.js 24+、Go 1.27.3+ 和 MyGo CLI v1.0.0-beta.12：

```bash
go install github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.12
npm install
$env:MOCK_AI="1"; npm run dev   # PowerShell
```

`npm run dev` 调用 `mygo dev`：启动 `npm run dev:web` 的 Vite 开发服务器，编译开发版 `Wenshu Dev.exe`，并在 WebView2 中加载 <http://localhost:5173>。改动 Go 代码会自动重新编译；前端改动由 Vite 热更新。

`src/mygo.ts` 由 `npm run generate`（`mygo generate`）根据 Go 服务的导出方法与类型生成，不要手工编辑。修改 Go 绑定签名后重新生成。

## 代码结构

| 路径                                       | 说明                                                                                           |
| ------------------------------------------ | ---------------------------------------------------------------------------------------------- |
| `main.go`                                  | 单实例锁、`OnOpenFile`/`OnSecondInstance`、启动时初始化数据目录并创建主窗口                    |
| `provider.go`                              | 模型服务配置、API Key/代理校验、模型列表、`MOCK_AI`                                            |
| `chat.go` / `mock.go`                      | `Chat.Stream`（MyGo Channel 流式事件）、上游 SSE 转发、agent 工具循环、本地 mock 流            |
| `mcp.go` / `mcp_client.go` / `sciverse.go` | MCP 配置、Sciverse 工具、手写 Streamable HTTP 客户端                                           |
| `ocr.go` / `ocr_assets.go`                 | `Ocr` 绑定、状态/下载/测速/修复、内嵌 tiny 模型                                                |
| `internal/ocr`                             | 纯 Go OCR 管线（检测、透视裁剪、行分组、识别批处理、CTC 解码）、模型与运行时下载管理、识别队列 |
| `internal/ort`                             | `purego` 调用 ONNX Runtime C API，加载 `onnxruntime.dll` 与 `.onnx`/`.ort` 模型                |
| `desktop.go` / `assoc.go` / `pdf.go`       | 主窗口与对比窗口、标题栏主题、更新检查、PDF 关联注册/移除、PDF 负载校验                        |
| `store.go`                                 | 原子写 JSON、数据目录解析                                                                      |
| `resources/ocr-models/ppocrv6`             | 随二进制内嵌的 tiny 模型（构建时用 `go:embed` 读取，不复制到安装目录）                         |
| `resources/icon.png`                       | 1024×1024 应用图标（`npm run icons` 生成）                                                     |
| `resources/windows-amd64/pdf-file.ico`     | 随 exe 同目录分发的白底 PDF 文件图标                                                           |
| `src/`                                     | 前端 React 19 + Zustand + pdf.js，通过 `src/mygo.ts` 绑定访问 Go 服务                          |

## 窗口与标题栏

- 主窗口 1440×920（最小 1024×700），`TitleBarStyle: TitleBarHidden`、`TitleBarHeight: 52`，无第二层系统标题栏；右侧是 Windows 原生最小化/最大化/关闭按钮。
- 标题栏空白区使用 `--app-region: drag` 拖动、双击最大化；按钮、输入框与菜单排除拖拽。
- 切换亮色/夜间主题时调用 `Desktop.SetTitleBarTheme` 同步系统按钮颜色。
- 图标：`resources/icon.png` 由 `build/icon.svg` 经 `npm run icons` 生成 1024px 版本；MyGo 将其写入 exe 资源、安装器与快捷方式。`resources/windows-amd64/pdf-file.ico` 由同一脚本生成，并随应用放在 exe 同目录。

## 打开 PDF

- MyGo 安装器通过 `mygo.config.ts` 的 `fileAssociations` 为当前用户默认注册 `.pdf` 打开方式（ProgID `cn.paperreader.app.wenshu.pdf`），不再显示旧版 Electron 安装器的 PDF 关联勾选页。
- `App.SetOpenFileExtensions("pdf")` 与 `App.OnOpenFile` 接收首启文件参数与第二实例转发的文件；`OnSecondInstance` 聚焦已有窗口。渲染页就绪前到达的文件通过 `Desktop.TakePendingPdf` 取走，就绪后通过 `openPdf` 事件送达。
- 文件只读取一次，上限 128 MB；不暴露按任意路径读取文件的接口。
- 设置 → 关于 中的“默认 PDF 应用”由 Go 直接写 HKCU/HKLM 注册表（`Wenshu.pdf` ProgID、`Applications\Wenshu.exe`、`RegisteredApplications`、`Capabilities`）；`.pdf` 的 `DefaultIcon` 指向同目录 `pdf-file.ico`（缺失回退到 exe 图标）。注册不会静默修改系统默认应用，系统级注册需要一次 UAC。

## 构建与打包

```bash
npm run build          # mygo build（先跑 build:web，再编译并生成 NSIS 安装器）
npm run build:win      # mygo build -platform windows/amd64 + scripts/fix-integrity.ps1
npm run package:ocr-pack
```

`mygo build` 输出到 `release/windows-amd64/`：

- `Wenshu.exe`：Go 可执行文件，嵌入前端 `dist/` 与 tiny OCR 模型，带图标、版本信息与 DPI manifest。
- `wenshu-setup-<version>-amd64.exe`：MyGo 生成的 NSIS 安装器，安装到 `%LOCALAPPDATA%\Programs\Wenshu`（当前用户，无需管理员权限），创建开始菜单快捷方式，完成页可选桌面快捷方式，并写入卸载项与默认文件关联。
- `icon.png`、`pdf-file.ico`、`.mygo-files`：随应用分发的资源；`resourcesExclude: ["ocr-models"]` 避免内嵌模型在目录里重复一份。

`scripts/fix-integrity.ps1` 用于沙箱/CI 目录继承 Low integrity 的情况：对 `Wenshu.exe` 与安装器执行 `icacls /setintegritylevel M`，否则 WebView2 无法创建用户数据目录或写 `%APPDATA%`。普通机器上该脚本是幂等的无害操作。

`npm run package:ocr-pack` 生成 `release/ocr-pack/`（`onnxruntime.dll` + `runtime.json`）。优先使用环境变量 `OCR_RUNTIME_DLL`，其次使用本地 `node_modules/onnxruntime-node`；都没有时通过 `npm pack onnxruntime-node@1.31.1` 下载并只提取 `bin/napi-v6/win32/x64/onnxruntime.dll`。在 PowerShell 中打包压缩包：

```powershell
Compress-Archive -Path 'release/ocr-pack/*' -DestinationPath 'release/wenshu-ocr-v0.16.1-win-x64.zip'
```

发布物（由 `.github/workflows/release.yml` 生成与上传）：

- 安装包：`wenshu-setup-<version>-amd64.exe`
- 便携版：`wenshu-<version>-win-x64.zip`（`release/windows-amd64/` 下除安装器外的文件）
- OCR 运行时组件：`wenshu-ocr-v<version>-win-x64.zip`
- 校验和：`SHA256SUMS.txt`

不提供 `.msi`。`build/installer.nsh` 只包含 MyGo 安装器钩子：清理旧 Electron 版 `Wenshu.pdf` / `Applications\Wenshu.exe` / `Software\Wenshu` / `RegisteredApplications` 与旧 `PaperReader` /「纸间」的注册项和快捷方式；升级旧 Electron 安装时还清理其卸载注册项和默认安装目录里的旧运行时文件（`locales/`、`resources/`、旧 `Uninstall Wenshu.exe`、DLL/PAK 等），MyGo 自己负责新 ProgID 的注册与卸载。

## 数据位置

MyGo 应用名在构建后为 `Wenshu`，开发态为 `Wenshu Dev`，数据目录位于 `mygo.App.Path(PathUserData)`：

- 正式版：`%APPDATA%\Wenshu`
- 开发版：`%APPDATA%\Wenshu Dev`
- 可用 `WENSHU_DATA_DIR` 覆盖（测试/便携使用）

文件：

- `provider.json`：模型服务配置（Base URL、模型允许列表、可选 API Key、代理；权限 0600）
- `mcp.json`：外部工具配置（Sciverse token、MCP 服务器与请求头；0600）
- `ocr-source.json`：自定义模型镜像根地址（如果设置）
- `ocr-models/ppocrv6`（tiny 的用户副本，可选）、`ocr-models/ppocrv6-small`、`ocr-models/ppocrv6-medium`
- `ocr-runtime/`：OCR 运行时组件（`runtime.json` + `onnxruntime.dll`）
- WebView2 用户数据（阅读位置、对话、高亮、OCR 文本、最近文档等）由 WebView2 保存在应用数据目录下

开发时旧的 Electron 数据目录不会被读取，属于预期的不兼容切换。

## OCR 运行时组件

- tiny 模型（`det.onnx`、`rec.onnx`、`dict.txt`，约 6 MB）内嵌在 `Wenshu.exe` 中，状态一开始即“tiny 已安装”。
- 运行时组件只包含 ONNX Runtime 的 Windows x64 CPU DLL（`onnxruntime.dll`，约 30 MB；zip 约 11.4 MB）和 `runtime.json`，不再需要 Node、OpenCV 或 canvas 二进制。
- 首次使用 OCR 时在设置 → 扫描件 OCR 中显式下载；运行时校验 `SHA256SUMS.txt` 中的 SHA-256，解压前检查 zip 路径穿越，安装失败时若目标目录无权限会回退到 `%TEMP%\wenshu-ocr\runtime-v1`。
- 运行时目录由 `runtime.json` 的 `format`（当前为 1）标识，不与应用版本绑定，升级后继续复用。
- “修复组件”会先停止识别 worker、关闭 ONNX Runtime 会话，再强制重新下载；由于 Windows 会锁定已加载的 DLL，安装器先把旧目录改名为 `ocr-runtime.old-*`，换入新目录，旧目录在下次启动时清理。
- 后台识别不会自动下载运行时组件；组件缺失时停在设置页引导，避免打开扫描件就产生流量。

## 网络、代理与更新

- Go 的 HTTP 请求使用 MyGo `netproxy.Transport()`：读取 Windows 系统代理（含 PAC/WPAD 与绕过列表）；设置 → 模型服务 中可覆盖自定义代理。`localhost`/`127.0.0.1` 直连。
- 不再监听任何本地固定端口；外部链接由 `mygo.Shell.OpenExternal` 打开。
- 手动检查更新：点击后由 Go 请求 GitHub Releases API（8 秒超时），与 `mygo.App.Version()` 比较，仅给出打开发布页的入口，不后台轮询、不自动下载或安装。

## 测试

```powershell
npm run build:win
npm run package:ocr-pack
npm run test:e2e
```

- `release/ocr-pack/onnxruntime.dll` 供需要 OCR 运行时的用例以硬链接方式预置；未安装运行时的用例会触发真实下载流程并从本地 mock 服务取组件包。
- 可用 `WENSHU_E2E_EXE` 指向其他生产版可执行文件；`WENSHU_E2E_ORT_DLL` 可覆盖运行时 DLL 路径。
- 测试默认以隐藏窗口启动生产版（`WENSHU_E2E_HIDDEN=1`），WebView2 仍会正常渲染并开放 CDP，因此不会反复弹窗；需要观察界面时用 `WENSHU_E2E_SHOW_WINDOW=1` 运行。
- 测试会验证内嵌前端（包括 pdf.js worker）、Go 服务、WebView2 渲染与退出清理，运行前应确保没有残留的 `Wenshu.exe` 进程。
- E2E 需要交互式 Windows 桌面会话：GitHub 托管的 Windows runner 上创建 WebView2 控制器会返回 `HRESULT 0x80070005`，因此这些用例不在 GitHub Actions 中执行；CI 跑前端单测、Go 测试与构建，生产版 E2E 在本地或自托管 Windows runner 上运行。

## 已知限制

- 未做代码签名，SmartScreen 会提示未知发布者。
- OCR 运行时组件与 small/medium 模型仍需联网首次下载；模型也可以手动放到 `%APPDATA%\Wenshu\ocr-models`。
- 安全软件可能拦截未签名进程向用户目录写 DLL；应用会回退到临时目录，若临时目录被清理需要重新下载组件。
- 端到端用例（Playwright）不是驱动开发服务器，而是直接启动生产版 `release/windows-amd64/Wenshu.exe`：每次使用临时 `WENSHU_DATA_DIR` 与 `WEBVIEW2_USER_DATA_FOLDER`、空闲调试端口和 `--remote-debugging-port`，再通过 `chromium.connectOverCDP` 连接 WebView2。模型上游、更新检查、MCP、OCR 组件包与 tiny 模型镜像由每个用例的本地 HTTP 服务模拟；单实例锁要求用例串行执行。
