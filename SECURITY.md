# 安全策略

## 报告漏洞

请不要在公开 issue 中披露安全漏洞、真实 API Key、真实 PDF 或用户对话。

请通过仓库维护者的私密联系方式报告，并包含：

- 影响版本 / 提交
- 复现步骤
- 影响范围（本地、局域网、云端 provider）
- 可能的修复建议

## 安全边界

文疏默认按**单用户、本机使用**设计：

- 桌面应用是 MyGo + Go + WebView2 的单二进制程序，不监听本地 HTTP 端口；前端通过类型安全绑定调用 Go 服务；密钥与隐私边界见 [docs/PRIVACY.md](docs/PRIVACY.md)。
- 主 PDF 在本地解析，不上传。
- 只有用户明确选择的页码、文字、截图、附件与问题会发给模型。
- API Key 只保存在本机数据目录 `%APPDATA%\Wenshu\provider.json`（开发态 `%APPDATA%\Wenshu Dev`；可用 `WENSHU_DATA_DIR` 覆盖），权限 0600，不返回给页面。
- OCR 运行时与模型放在同一数据目录的 `ocr-runtime` 与 `ocr-models`；
  运行时目录被安全软件拦截时回退到 `%TEMP%/wenshu-ocr/runtime-v1`。
- PDF 打开方式默认只写当前用户 `HKCU`；选择“注册到系统”时会请求一次 UAC 写入 `HKLM`，
  注册和移除都由用户显式触发，不会自动修改默认应用（安装器按当前用户写入 `OpenWithProgids`）。
- 自定义 OCR 镜像只允许 http(s)，目录结构与限制见 [docs/OCR-MIRROR.md](docs/OCR-MIRROR.md)。

## 部署提醒

当前版本不提供多用户服务、认证、配额、审计或团队权限。如果把模型服务配置到其他主机或自建代理，请自行确保传输安全与访问控制。

## 依赖与模型

- OCR 运行时组件（`onnxruntime.dll`）从本仓库 Release 下载，安装前用发布页 `SHA256SUMS.txt` 校验 SHA-256，并校验 zip 路径安全；解压前拒绝包含 `..` 的条目。
- tiny 模型内嵌在可执行文件中（来自 `ppu-paddle-ocr` 生态的 PP-OCRv6 tiny 模型）；small / medium 模型从 oar-ocr / HuggingFace 下载，当前只校验文件大小，生产环境建议再加 SHA-256 校验与镜像白名单。
- 第三方模型服务（DeepSeek、OpenAI 兼容端点等）的隐私与合规由其各自条款约束。
- 发现依赖漏洞时，请附上相关依赖清单与影响路径。
