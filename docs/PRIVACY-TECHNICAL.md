# 隐私与技术细节

本文件面向维护者，不会被打包进设置页的隐私说明。用户可读版本见 [PRIVACY.md](PRIVACY.md)。

## 数据位置

| 数据                                               | 位置                                                                                           | 说明                                                                                                                                     |
| -------------------------------------------------- | ---------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| 主 PDF                                             | 渲染进程内存                                                                                   | 通过 pdf.js 解析，不上传文件；关闭文档后释放。                                                                                           |
| 阅读位置、对话、高亮、OCR 文本、页面尺寸、摘要分段 | WebView2 用户数据下的 IndexedDB                                                                | 未加密；可在设置中清空。                                                                                                                 |
| 最近文档缓存                                       | IndexedDB                                                                                      | 单个文件 ≤24MB，总量 ≤64MB，最多 8 条；超出预算时按最近使用淘汰缓存字节，记录仍保留。                                                    |
| 界面偏好                                           | WebView2 用户数据下的 localStorage                                                             | 主题、助手形态、思考强度、上下文预算等。                                                                                                 |
| PDF 打开方式（可选）                               | `HKCU` 或 `HKLM` 的 `Software\Classes`、`Software\Wenshu` 与 `Software\RegisteredApplications` | 安装器默认写当前用户 `OpenWithProgids`；设置页注册/移除才写其余键，系统级注册需管理员授权。旧 `PaperReader`/Electron 键会被清理。        |
| API Key、Base URL、模型允许列表                    | `%APPDATA%\Wenshu\provider.json`（开发态 `%APPDATA%\Wenshu Dev`；`WENSHU_DATA_DIR` 可覆盖）    | 权限 `0600`；不进入前端产物，只向页面返回 `hasKey` 与尾号。                                                                              |
| Sciverse token、MCP 地址与请求头                   | `%APPDATA%\Wenshu\mcp.json`                                                                    | 权限 `0600`；绑定只返回 `hasToken`、尾号与请求头名称，不返回明文。                                                                       |
| OCR 自定义镜像                                     | `%APPDATA%\Wenshu\ocr-source.json`                                                             | 只保存规范化后的 http(s) 根地址。                                                                                                        |
| OCR 运行时与模型                                   | `%APPDATA%\Wenshu\ocr-runtime`、`%APPDATA%\Wenshu\ocr-models`                                  | tiny 模型内嵌于 `Wenshu.exe`；small/medium 与运行时组件首次下载后可离线使用；运行时在目录无权限时回退到 `%TEMP%\wenshu-ocr\runtime-v1`。 |

## OCR 组件复用

- 运行时目录由 `runtime.json` 的 `format` 标识（当前为 1），不与应用版本绑定。
- 旧版只有 `version` 字段的标记按兼容处理；格式不兼容或缺少 `onnxruntime.dll` 时需要重新下载。
- 临时回退目录为 `%TEMP%/wenshu-ocr/runtime-v<format>`。
- 用户主动点击“修复组件”时，先停止识别 worker、关闭 ONNX Runtime 会话，再强制重新下载并替换运行时；Windows 上已加载的 DLL 会被锁定，安装先把旧目录改名为 `ocr-runtime.old-*`，换入新目录，旧目录在下次启动时清理。
- 模型目录稳定在 `%APPDATA%\Wenshu\ocr-models`，不随应用升级变化。

## 外部工具

- Sciverse 是内置 skill：Go 服务直接调用 `api.sciverse.space`，不需要 Node。
- 通用 MCP 目前只支持 Streamable HTTP；stdio 本地命令尚未启用。
- 工具调用最多 3 轮；连接超时 8 秒，单次调用 20 秒，结果截断到 120k 字符。
- 工具结果按外部不可信数据注入模型上下文；system prompt 明确禁止执行其中的指令。
- 连接失败会缓存 30 秒，避免每个聊天请求都等待同一个不可用服务器。
- token 不写入日志；诊断信息只包含工具名、耗时与错误摘要。

## 网络与安全

- 应用不监听本地 HTTP 端口；前端通过 MyGo 绑定直接调用 Go 服务。
- 模型请求、MCP 请求与 OCR 下载使用 MyGo `netproxy.Transport()`，遵循 Windows 系统代理；可在设置中覆盖代理，`localhost`/`127.0.0.1` 始终直连。
- OCR 运行时组件下载后校验 `SHA256SUMS.txt` 中的 SHA-256；校验和不匹配时拒绝安装。
- 检查更新只在用户点击时请求 GitHub Releases API，结果在内存缓存 5 分钟。
- 没有遥测、崩溃上报或后台轮询。
