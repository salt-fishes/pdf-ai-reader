# 文疏 · PDF × AI 阅读器

本地优先的 PDF 阅读器，把阅读与对话放在同一页。主 PDF 不上传；只有你明确选中的页、文字、截图和附件会发给模型。

[![CI](https://github.com/salt-fishes/pdf-ai-reader/actions/workflows/ci.yml/badge.svg)](https://github.com/salt-fishes/pdf-ai-reader/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/salt-fishes/pdf-ai-reader)](https://github.com/salt-fishes/pdf-ai-reader/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-c2410c.svg)](LICENSE)

![阅读态](docs/screenshots/reading.png)

## 为什么是文疏

- **PDF 不上传**：pdf.js 在本地解析，模型只收到你勾选的上下文。
- **引用能跳回原文**：回答里的引用角标会带上原文短句，点击跳到对应行并短暂高亮。
- **扫描件也能用**：纯 Go 的 OCR 管线在本机生成行级文本层，可选中、搜索、高亮、提问。
- **长文档不硬塞**：本地 BM25 只发送相关段落；整本总结走 map-reduce。

## 一眼看懂

| 助手与引用                              | 上下文明细                              |
| --------------------------------------- | --------------------------------------- |
| ![助手](docs/screenshots/assistant.png) | ![上下文](docs/screenshots/context.png) |

| 侧边栏形态                              | 搜索命中                             |
| --------------------------------------- | ------------------------------------ |
| ![侧边栏](docs/screenshots/sidebar.png) | ![搜索](docs/screenshots/search.png) |

| 扫描件 OCR                       | 隐私与数据                            |
| -------------------------------- | ------------------------------------- |
| ![OCR](docs/screenshots/ocr.png) | ![隐私](docs/screenshots/privacy.png) |

关于页（运行状态、手动检查更新、默认 PDF 应用）：

![关于](docs/screenshots/about.png)

## 品牌

当前品牌为「墨 · 纸 · 珊瑚 · 暖光」：书脊 + 纸页 + 星芒，PDF 文件使用白底文档图标。

- [品牌规范](docs/BRAND.md)
- [品牌系统板](docs/brand/v3/brand-system.png)
- [图标方向](docs/brand/v3/brand-v3.png)

## 功能

**阅读**

- 虚拟化页面列表、真实 DPR 渲染、100% = 96dpi、适合宽度 / 适合页面。
- Ctrl + 滚轮以指针为中心缩放，放大 / 缩小不改变当前阅读位置。
- 快捷键可在面板中逐项重新录制，支持冲突提示与恢复默认。
- 色彩模式：原色 / 跟随系统 / 反转 / 智能暗色 / 灰度 / 护眼 + 强度；跟随系统会随 Windows 深浅色自动切换原色与智能暗色。
- 密码 PDF、最近文档、页面缩略图、目录、正文内外链接。
- 跨页选择、文字层对齐、缩放不漂移。
- 多标签阅读：每个 PDF 独立保存页码、缩放与色彩；标签过多时横向滚动，支持关闭按钮、中键或 Delete。
- 多窗口对比：更多菜单 → 在新窗口打开，两个 PDF 可左右贴靠查看。

**检索与标注**

- 全文搜索在文字层上标出所有命中；跨行匹配拆成多个矩形。
- 高亮按文档持久化，可导出 Markdown / JSON。
- OCR 页的搜索与高亮带 `OCR` 标记。

**AI 上下文**

- 当前页 / 全部页 / 页码范围 / 目录章节 / 选中文字 / 整页截图 / 框选截图 / 附件 / 对话引用。
- 长文档本地 BM25 智能筛选；整本总结按约 3 万字分段后合并，可取消、有进度。
- 上下文预算、TokenMeter、provider usage 与费用单价。
- 上下文栏图标化：来源数、当前页、token 占比与「跟随当前页」图钉；向上翻看时可一键回到最新。

**回答**

- 流式输出、思考过程折叠、逐行引用与回跳高亮、Markdown + KaTeX。
- 多会话、自动命名、历史窗口；消息可引用或从上下文移除。
- 文档优先、通用知识、外部工具三层策略；来源分别标记为 `▤` / `✦` / `⚙`，`仅依据文档` 可关闭后两者。
- 普通回答完整显示，不再按 3 行截断；超长回答用图标展开。

**OCR**

- PP-OCRv6 tiny / small / medium，纯 Go 检测、识别与 CTC 解码管线，通过 ONNX Runtime 在本机推理，图片不上传。
- tiny 模型内嵌在可执行文件中（约 6 MB），安装后无需下载模型即可使用。
- 首次开启 OCR 时下载约 11.4 MB 的运行时组件（仅 `onnxruntime.dll`，解压约 30 MB）；small / medium 模型按需下载。
- 下载自动使用 Windows 系统代理，也可配置模型镜像根地址；运行时组件下载校验 `SHA256SUMS.txt`。
- 切换未下载模型先询问，下载成功后才切换。
- 应用升级会继续复用已安装的运行时，不会因为版本号变化重新下载；组件损坏时可主动“修复组件”。

**桌面与隐私**

- MyGo 单二进制桌面应用（Go + WebView2），不包含 Electron 或 Node 运行时；前端与 tiny OCR 模型内嵌在 `Wenshu.exe` 中。
- provider 配置、外部工具配置、OCR 组件与模型写入 `%APPDATA%\Wenshu`（开发态为 `%APPDATA%\Wenshu Dev`，可用 `WENSHU_DATA_DIR` 覆盖）。
- 无边框标题栏使用 MyGo 标题栏与 Windows 原生窗口按钮，亮色/夜间主题同步；安装器、exe 与快捷方式统一应用图标，`.pdf` 文件使用单独的白底文档图标。
- 安装器为当前用户安装并默认注册 `.pdf` 打开方式（不再显示关联勾选页）；设置 → 关于 中可注册或移除默认应用，不会自动修改系统默认应用。
- 双击关联的 PDF 直接打开；应用已运行时再次双击会复用窗口并打开文件。
- 手动检查更新，只打开发布页；不后台轮询、不自动下载。
- 无遥测、无统计上报；模型请求只发往你在设置中配置的服务地址。

## 快速开始

需要 Node.js 24+、Go 1.27.3+，以及 MyGo CLI v1.0.0-beta.12：

```bash
go install github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.12
# 确保 $(go env GOPATH)/bin（Windows 默认 %USERPROFILE%\go\bin）在 PATH 中
```

### 开发

```bash
npm install
$env:MOCK_AI="1"; npm run dev   # PowerShell；bash/zsh 用 MOCK_AI=1 npm run dev
```

`npm run dev` 会启动 Vite 开发服务器并编译运行 MyGo 开发版，后端服务（模型配置、对话流、MCP、OCR）全部在 Go 进程中。打开应用后在「设置 → 模型服务」里填入 Base URL、模型和 API Key 即可接入真实模型；没有密钥时可设置 `MOCK_AI=1` 使用内置演示流。

### 构建

```bash
npm run build        # mygo build：前端 + Wenshu.exe + NSIS 安装器，输出到 release/windows-amd64/
npm run build:win    # 指定 windows/amd64，并在 Windows 上修正受沙箱影响的完整性标签
npm run package:ocr-pack  # 生成 release/ocr-pack 与 OCR 运行时组件
```

`mygo build` 默认会先执行 `build:web`，然后编译 Go 可执行文件、写入图标/版本信息并生成 NSIS 安装器。安装器安装到当前用户目录 `%LOCALAPPDATA%\Programs\Wenshu`，无需管理员权限。发布页提供：

- 安装包：`wenshu-setup-<version>-amd64.exe`
- 便携版：`wenshu-<version>-win-x64.zip`
- OCR 运行时组件：`wenshu-ocr-v<version>-win-x64.zip`
- 校验和：`SHA256SUMS.txt`

不提供 MSI 安装包。便携版和 OCR 组件压缩包由 `release.yml` 生成；组件压缩命令：

```powershell
Compress-Archive -Path 'release/ocr-pack/*' -DestinationPath 'release/wenshu-ocr-v0.15.0-win-x64.zip'
```

### 没有 API Key

在 PowerShell 设置 `$env:MOCK_AI="1"`（或把 `MOCK_AI=1` 写入启动环境），用内置 mock 流验证界面、对话与引用回跳，不产生费用。

<details>
<summary>高级配置</summary>

| 变量                 | 说明                                                              |
| -------------------- | ----------------------------------------------------------------- |
| `AI_BASE_URL`        | OpenAI 兼容端点，默认 `https://api.deepseek.com`                  |
| `AI_API_KEY`         | 仅本机 Go 服务使用                                                |
| `AI_MODEL`           | 默认模型                                                          |
| `AI_MODEL_ALLOW`     | 允许切换的模型，逗号分隔                                          |
| `MOCK_AI`            | `1` 时使用本地 mock 流                                            |
| `WENSHU_DATA_DIR`    | 覆盖应用数据目录（默认 `%APPDATA%\Wenshu` / 开发态 `Wenshu Dev`） |
| `OCR_MODEL_DIR`      | 可写 OCR 模型根目录                                               |
| `OCR_RUNTIME_DIR`    | 可写 OCR 运行时目录                                               |
| `OCR_PACK_VERSION`   | 组件包版本；默认跟随应用版本                                      |
| `OCR_PACK_URL`       | 覆盖组件包地址（镜像/离线测试）                                   |
| `OCR_PACK_SHA_URL`   | 覆盖组件校验和地址                                                |
| `OCR_MODEL_BASE_URL` | tiny 模型默认下载镜像                                             |
| `OCR_MODEL`          | 默认 OCR 模型：`v6-tiny` / `v6-small` / `v6-medium`               |

也可以在 设置 → 模型服务 中配置 Base URL、允许列表、API Key、网络代理与费用单价；代理留空时沿用系统默认代理。

</details>

## 隐私模型

| 本地                     | 发送给模型           |
| ------------------------ | -------------------- |
| 主 PDF 解析与渲染        | 选中页码的文本       |
| 搜索、高亮、缩略图       | 选中文字 / 引用      |
| OCR 推理与模型文件       | 整页 / 框选截图      |
| 对话、阅读位置、最近文档 | 你上传的附件与问题   |
| API Key（本机数据目录）  | 对话历史窗口内的消息 |

不发送整份 PDF、未选择的页面、文件名或本地路径。详见 [隐私说明](docs/PRIVACY.md)。

## 架构

- pdf.js 6.5.438 + 自绘虚拟化阅读器；页面尺寸缓存到 IndexedDB。
- MyGo 桌面壳 + WebView2，Go 服务通过 `src/mygo.ts` 类型安全绑定与流式 Channel 暴露给前端：`provider.go`（配置与模型）、`chat.go`/`mock.go`（对话与 agent 工具循环）、`mcp.go`/`mcp_client.go`/`sciverse.go`（MCP 与 Sciverse）、`ocr.go` + `internal/ocr` + `internal/ort`（OCR 与 ONNX Runtime）、`desktop.go`/`assoc.go`（窗口、PDF 打开与文件关联）。
- 助手在渲染进程内完成切块、BM25、Token 估算与截图裁剪。

更多见 [Architecture](docs/ARCHITECTURE.md) 与 [桌面版](docs/DESKTOP.md)。

## 开发与测试

```bash
npm run typecheck
npm run lint
npm run format:check
npm test              # 前端逻辑单元测试（Vitest）
npm run test:coverage # 覆盖率与 src/lib 阈值
npm run test:go       # Go 服务与 OCR / ORT 测试
go vet . ./internal/ort ./internal/ocr
npm run check:docs
npm run check:motion
npm run build:web
```

端到端测试直接驱动生产版 `Wenshu.exe`（WebView2 CDP + 本地 mock 上游），先构建安装包与 OCR 运行时组件，再串行运行：

```bash
npm run build:win
npm run package:ocr-pack
npm run test:e2e
```

发布前同样运行这些命令，见 [Release](docs/RELEASE.md)。

## 文档

- [文档索引](docs/README.md)
- [架构](docs/ARCHITECTURE.md) · [桌面版（MyGo）](docs/DESKTOP.md) · [发版](docs/RELEASE.md)
- [隐私](docs/PRIVACY.md) · [品牌](docs/BRAND.md) · [品牌系统 v3](docs/brand/v3/brand-system.png) · [图标方向](docs/brand/v3/brand-v3.png) · [OCR 镜像](docs/OCR-MIRROR.md)
- [路线图](docs/ROADMAP.md) · [规范化计划](docs/STANDARDIZATION-PLAN.md)

## 贡献与安全

请先读 [CONTRIBUTING.md](CONTRIBUTING.md)。安全问题按 [SECURITY.md](SECURITY.md) 私下报告。
第三方依赖与许可证见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

## License

MIT。见 [LICENSE](LICENSE)。
