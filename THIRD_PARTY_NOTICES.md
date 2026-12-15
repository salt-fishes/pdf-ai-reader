# 第三方声明

文疏使用以下开源软件。完整许可证文本以各项目仓库、Go 模块缓存与 `node_modules` 中的 LICENSE 为准。

## 运行时

| 项目                                                         | 许可证         | 用途                            |
| ------------------------------------------------------------ | -------------- | ------------------------------- |
| MyGo (`github.com/egoist/mygo`)                              | MIT            | 桌面壳、窗口、WebView2 与绑定   |
| Microsoft Edge WebView2 Runtime                              | Microsoft 条款 | 渲染引擎（随 Windows 提供）     |
| Go 标准库                                                    | BSD-3-Clause   | 应用运行时                      |
| `github.com/ebitengine/purego`                               | Apache-2.0     | 无 CGO 调用 ONNX Runtime C API  |
| `golang.org/x/image`、`x/sys`、`x/net`、`x/crypto`、`x/text` | BSD-3-Clause   | WebP 解码、系统调用、网络与加密 |
| pdf.js (`pdfjs-dist`)                                        | Apache-2.0     | PDF 解析、渲染与文字层          |
| React / React DOM                                            | MIT            | 界面                            |
| Zustand                                                      | MIT            | 状态管理                        |
| idb-keyval                                                   | Apache-2.0     | IndexedDB                       |
| KaTeX                                                        | MIT            | 数学公式                        |
| react-markdown / remark / rehype                             | MIT            | Markdown 渲染                   |
| semver                                                       | ISC            | 版本比较                        |

Node.js 只用于前端构建、测试与发布脚本，不随桌面应用分发。

## 图标与品牌

| 项目                                     | 许可证 | 用途               |
| ---------------------------------------- | ------ | ------------------ |
| Lucide                                   | ISC    | 界面图标           |
| lobe-icons (`@lobehub/icons-static-svg`) | MIT    | 模型厂商标识       |
| 文疏 BrandMark                           | 自制   | 应用图标与品牌标记 |

## OCR

tiny 模型内嵌在可执行文件中；ONNX Runtime 运行时组件首次使用时按需下载。

| 项目                                  | 许可证     | 用途                                   |
| ------------------------------------- | ---------- | -------------------------------------- |
| PP-OCRv6 模型                         | Apache-2.0 | 文字检测与识别                         |
| oar-ocr ONNX 转换                     | Apache-2.0 | tiny 模型发布                          |
| ppu-paddle-ocr                        | MIT        | 检测 / 识别 / CTC 管线算法参考         |
| ONNX Runtime (`onnxruntime-node` DLL) | MIT        | 本机推理（仅分发 Windows x64 CPU DLL） |

## 开发工具

Vite、TypeScript、Vitest、Playwright、ESLint、Prettier、sharp 等开发依赖的许可证见 `package-lock.json` 与各包内的 LICENSE。
