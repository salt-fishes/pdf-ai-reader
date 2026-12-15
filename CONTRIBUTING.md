# 贡献指南

感谢你愿意改进文疏。这个项目优先保证**本地优先、内容可控、可离线阅读**，提交前请先确认没有把 PDF 正文、密钥或用户对话发送到不应去的地方。

## 开发环境

- Node.js 24+
- Go 1.27.3+
- Windows 10/11（当前主要开发和桌面运行环境；WebView2 随 Windows 提供）
- MyGo CLI v1.0.0-beta.12：`go install github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.12`，并确保 `$(go env GOPATH)/bin` 在 PATH
- 可选：Python 3 + ReportLab（重新生成测试 PDF）；NSIS（`mygo build` 在 Windows 上找不到时会自动下载）

```bash
npm install
$env:MOCK_AI="1"; npm run dev   # PowerShell；bash/zsh 用 MOCK_AI=1 npm run dev
```

`npm run dev` 启动 Vite 开发服务器并编译运行 MyGo 开发版。模型服务配置在应用内「设置 → 模型服务」完成；临时演示可用 `MOCK_AI=1`。

## 常用命令

```bash
npm run typecheck     # TypeScript 项目引用检查
npm run lint          # ESLint（typescript-eslint + react-hooks + jsx-a11y）
npm run format:check  # Prettier
npm test              # Vitest 前端逻辑单元测试
npm run test:coverage # 覆盖率
npm run test:go       # Go 服务 / OCR / ORT 测试
go vet . ./internal/ort ./internal/ocr
npm run check:docs
npm run check:motion
npm run build:web     # 仅构建前端
npm run build         # mygo build：前端 + Go 二进制 + NSIS 安装器
npm run build:win     # 指定 windows/amd64 并修正沙箱完整性标签
npm run package:ocr-pack
```

发布流程、tag 与校验和见 [`docs/RELEASE.md`](docs/RELEASE.md)。

## 代码约定

- 桌面壳是 MyGo（Go + WebView2）；Go 服务在根目录的 `*.go` 与 `internal/`，前端是 React 19 + Zustand + Vite，PDF 渲染在 `src/features/viewer`，AI 状态在 `src/features/assistant/useAssistantStore.ts`。
- 修改 Go 绑定方法与类型后运行 `npm run generate` 更新 `src/mygo.ts`（不要手工改）。
- 纯逻辑优先放到 `src/lib` 或 `internal/`，并补对应单元测试；不要把所有逻辑塞进组件。
- 新增用户可见文案用简体中文；代码标识符用英文。
- 不引入会默认上传整份 PDF 的依赖；任何上下文扩展都必须先经过 store 的显式来源（页码、选区、截图、附件）。
- 颜色、圆角、动效使用 `src/styles/tokens.css` 与 `motion.css` 中已有的变量。
- 不要提交 `dist/`、`release/`、`.mygo/`、`node_modules/`、`*.tsbuildinfo` 或测试报告。
- OCR 算法和模型格式参考 `ppu-paddle-ocr`（MIT），保持 `CGO_ENABLED=0`，不要引入 Rust/Zig/native 模块或 Node 运行时。

## 测试要求

- 修改纯逻辑：补或更新 Vitest（前端）或 Go 测试（服务/OCR）。
- 修改阅读、上下文、设置、桌面相关流程：尽量补端到端用例（`tests/e2e`，通过 WebView2 CDP 驱动生产版）。
- 提交前至少运行：

```bash
npm run typecheck
npm run lint
npm run format:check
npm run check:docs
npm test
npm run test:go
npm run build:web
```

如果改了构建或 OCR，运行 `npm run build:win` 与 `npm run package:ocr-pack`。

端到端测试串行启动并关闭生产版 `release/windows-amd64/Wenshu.exe`（默认隐藏窗口，`WENSHU_E2E_SHOW_WINDOW=1` 可显示），每次使用独立的 `WENSHU_DATA_DIR` 与 `WEBVIEW2_USER_DATA_FOLDER`，模型、更新检查、MCP 与 OCR 组件下载由本地 mock HTTP 服务承接。运行前需要先构建生产版并准备 OCR 运行时组件（`release/ocr-pack/onnxruntime.dll`），再运行 `npm run test:e2e`；这样会同时验证前端资源、Go 服务与 WebView2 集成，而不是浏览器里的开发服务器。E2E 需要交互式 Windows 桌面会话，GitHub 托管的 Windows runner 无法创建 WebView2 控制器（`0x80070005`），请在本地或自托管 Windows runner 上执行。

## 提交与 PR

- 一个 PR 只解决一件事，标题写清“做了什么 + 为什么”。
- 附上复现步骤、截图/录屏（视觉改动）、测试命令。
- 不要提交真实 API Key、真实文档或个人对话截图；截图前先替换成 `sample-*.pdf`。
- 发现安全问题请走 `SECURITY.md`，不要直接开公开 issue。

## 许可证

提交即表示你同意以 MIT License 授权你的贡献。
