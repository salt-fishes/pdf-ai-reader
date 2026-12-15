# 架构

## 进程

```text
MyGo 桌面应用（单个 Wenshu.exe）
├─ Go 服务层：Provider / Chat / Mcp / Ocr / Desktop
│    ├─ provider.go            模型配置、Key、代理
│    ├─ chat.go / mock.go      SSE 转发、流式 Channel、agent 工具循环
│    ├─ mcp.go / sciverse.go   MCP 配置、Streamable HTTP 客户端、Sciverse
│    ├─ ocr.go / internal/ocr  纯 Go OCR 管线、模型与运行时管理、识别队列
│    ├─ internal/ort           purego 调用 ONNX Runtime C API
│    └─ desktop.go / assoc.go  窗口、更新检查、PDF 文件关联
├─ WebView2 渲染层：React + pdf.js（前端构建产物内嵌于二进制）
│    ├─ IndexedDB：文档、对话、高亮、OCR、摘要、最近文档
│    └─ localStorage：界面偏好
└─ 绑定层：src/mygo.ts（由 mygo generate 生成）
```

- 前端不再通过 HTTP `/api/*` 访问后端；普通请求走生成的类型安全绑定，聊天流走 `Chat.Stream` + MyGo `Channel<ChatEvent>`，PDF 文件通过 `Desktop` 的 `TakePendingPdf` / `openPdf` 事件送达。
- 桌面进程不监听固定端口，不包含 Node 运行时；模型请求、MCP 请求与 OCR 组件下载都由 Go 的 HTTP 客户端发出（使用 MyGo `netproxy` 的系统代理）。

## 阅读器

- pdf.js 6.5.438，自绘虚拟列表；只挂载可视区附近的页面。
- 每页尺寸写入 IndexedDB（`metrics:<hash>`），首屏后用缓存避免跳动。
- 画布按真实 DPR 与 2²⁵ 像素预算渲染；`--total-scale-factor` 驱动文字层对齐。
- 色彩模式在画布像素上完成，不用 CSS 滤镜；智能暗色使用 48px 亮度蒙版。
- 搜索命中、高亮、OCR 行框都是绝对定位覆盖层。

## 助手

- 上下文：当前页、页码范围、目录章节、选中文字、截图、附件、对话引用。
- 长文档在前端本地做 800 字切块与中文 bigram BM25，只发送高分段落。
- 整本总结走 map-reduce：按约 3 万字分段摘要，再合并；结果按文档/模型缓存。
- `Chat.Stream` 把上游 SSE 解析为 `delta` / `reasoning` / `usage` / `tool` / `done` 事件；provider usage 锚点 + 增量估算驱动 TokenMeter。
- 消息、思考流、引用和 KaTeX 统一由 `MessageView` 渲染。

## 本地存储

| Key                                        | 内容                                          |
| ------------------------------------------ | --------------------------------------------- |
| `doc:<hash>`                               | 阅读位置、缩放、页码                          |
| `chat:<hash>`                              | 多会话消息、模型、token 锚点                  |
| `highlights:<hash>`                        | 高亮矩形与文本                                |
| `ocr:<hash>` / `ocrpage:<hash>:<page>`     | OCR 文本与行框                                |
| `ocrindex:<hash>`                          | 已识别页码                                    |
| `metrics:<hash>`                           | 页面尺寸                                      |
| `summary:<hash>`                           | 分段摘要缓存                                  |
| `recent:documents:v1`                      | 最近文档（≤8 条，单文件 ≤24MB，总缓存 ≤64MB） |
| `meta:db`                                  | IndexedDB schema 版本；当前为 2               |
| `pdf-ai-reader:settings:v1` (localStorage) | 界面偏好（键名保留旧前缀以兼容历史数据）      |

Go 侧的持久化文件位于 `%APPDATA%\Wenshu`（开发态 `Wenshu Dev`，可用 `WENSHU_DATA_DIR` 覆盖）：`provider.json`、`mcp.json`、`ocr-source.json`、`ocr-models/`、`ocr-runtime/`。

## OCR

- 页面无文字层时进入前端队列，按优先级调用 `Ocr.Recognize`；Go 侧单一 worker 串行识别，支持排队取消与模型切换重置。
- OCR 管线为纯 Go 实现：JPEG/PNG/WebP 解码、DBNet 检测预处理与连通域后处理、框合并、竖排裁剪、识别批处理、CTC 解码与字典对齐、行分组；通过 `internal/ort`（purego）调用下载的 `onnxruntime.dll` 执行 `.onnx` / `.ort` 模型。
- tiny 模型内嵌在 `resources/ocr-models/ppocrv6` 并随二进制编译；运行时组件（仅 `onnxruntime.dll`）首次在设置页显式下载并校验 `SHA256SUMS.txt`；small / medium 模型按需下载，支持自定义镜像根地址与测速。
- 切换未下载模型会先询问；下载成功后切换 active model，失败保留旧模型。
- 后台识别不会自动下载运行时组件；组件缺失时停在设置页引导，避免打开扫描件就产生大流量。
- 识别结果写入 IndexedDB，生成行级文本层，参与搜索、引用、BM25 与整本总结。

## 更新

- 只手动触发，只查 GitHub Releases。
- 点击“检查更新”时由 Go 请求 GitHub API（8 秒超时）并比较版本；结果由前端缓存 5 分钟，不后台轮询、不自动下载。发现新版本只提供打开发布页。
