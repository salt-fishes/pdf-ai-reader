# 发版规范

## 版本策略

- 当前目标版本：`0.16.2`；下一版继续处理 `[Unreleased]` 中的产品化项。
- SemVer：`MAJOR.MINOR.PATCH`。0.x 阶段 minor 加功能，patch 修问题。
- `package.json` 与 `mygo.config.ts` 的 `version` 必须一致，`package-lock.json` 跟着 `package.json` 更新；`npm run check:version -- X.Y.Z` 会同时校验两处。
- tag 格式 `vX.Y.Z`，使用 annotated tag；预发布用 `vX.Y.Z-rc.1` 并标记 pre-release。
- CHANGELOG 采用 Keep a Changelog：`新增 / 变更 / 修复 / 移除 / 安全 / 已知问题`。

## 发布前检查

```bash
git status                     # 干净
npm ci
npm run typecheck
npm run lint
npm run format:check
npm run check:docs
npm run check:motion
npm test
npm run test:go
go vet . ./internal/ort ./internal/ocr
npm run build:win
npm run package:ocr-pack
npm run test:e2e
```

手工回归：

- 打开 `sample-cn.pdf`：文字层、搜索、高亮、引用回跳。
- 混合尺寸文档翻到不同页面后，画布分辨率与显示尺寸一致，文字不发虚。
- 密码 PDF、最近文档、混合页面。
- OCR：首次下载运行时组件（`wenshu-ocr-v<version>-win-x64.zip` + `SHA256SUMS.txt`）、tiny 直接可用、small/medium 切换先询问、取消后 active model 不变、自定义镜像可测试/保存/恢复默认、修复组件后仍可识别。
- 隐私/关于：版本、commit、构建日期来自构建注入；运行状态可重新检测；“复制运行信息”不含 Key。
- 检查更新：点一次才发请求；离线/限流有可读错误；不自动下载。
- 外部工具：Sciverse token 测试、MCP 测试连接、工具卡片状态与失败提示正常；关闭总开关后聊天行为与旧版一致。
- 外链走系统浏览器。
- 体积预算：便携 zip <160MB，OCR 组件 zip <60MB，两者合计 <185MB，安装器 <160MB（当前本地构建约为 15MB / 11.4MB / 12.6MB）。
- 仓库不提交 `dist/`、`release/`、`.mygo/`、`node_modules/` 与测试报告。
- 安装包验证：静默/交互安装到 `%LOCALAPPDATA%\Programs\Wenshu`，开始菜单显示“文疏”，设置 > 应用显示“文疏”；默认注册 `.pdf` 打开方式（`cn.paperreader.app.wenshu.pdf`），不再出现 PDF 关联勾选页；卸载后目录、快捷方式、ProgID 与 OpenWith 项消失；旧 Electron 版 `Wenshu.pdf` / `PaperReader` 残留会被清理且不产生重复快捷方式；在已有 Electron 0.14.x 安装上升级后，安装目录只保留 MyGo 的 `Wenshu.exe`、`Uninstall.exe`、`icon.png`、`pdf-file.ico` 与 `.mygo-files`，旧 Electron 卸载项和运行时文件不残留，卸载仍保留 `%APPDATA%\Wenshu` 用户数据。
- 图标：安装器、`Wenshu.exe`、桌面/开始菜单快捷方式与文件属性显示文疏图标；`pdf-file.ico` 与 exe 同目录；设置 → 关于 注册默认 PDF 应用后 `.pdf` 文件显示白底文档图标，缺失时回退到 exe 图标。
- 标题栏：无第二层系统标题栏；拖动、双击最大化、最小化/最大化/关闭按钮正常；夜间主题按钮颜色正确。
- 双击 PDF：从“打开方式”选择文疏能直接打开；应用已运行时再次双击会复用窗口并打开文件。

## 发布

```bash
npm version 0.16.2 --no-git-tag-version
# 同步 mygo.config.ts 的 version，并更新 CHANGELOG 的 [0.16.2] 段
npm run check:version -- 0.16.2
git add -A && git commit -m "release: v0.16.2"
git tag -a v0.16.2 -m "文疏 v0.16.2"
git push origin main --tags
```

`.github/workflows/release.yml` 会：

1. 校验 tag 与 `package.json` / `mygo.config.ts` 版本一致。
2. 跑 typecheck / lint / 前端单测 / Go 测试与 vet。生产版 E2E 需要可用的交互式 Windows 桌面会话（GitHub 托管的 Windows runner 创建 WebView2 控制器会返回 `0x80070005`），因此在本地或自托管 Windows runner 上按上面的“发布前检查”执行，不放进 GitHub 托管工作流。
3. 安装 MyGo CLI 并运行 `npm run build:win`（`mygo build -platform windows/amd64` + 完整性标签修正），生成 `Wenshu.exe` 与 NSIS 安装器 `wenshu-setup-<version>-amd64.exe`。
4. 运行 `npm run package:ocr-pack` 生成运行时组件（`onnxruntime.dll` + `runtime.json`），并压缩便携版 `wenshu-<version>-win-x64.zip` 与组件包 `wenshu-ocr-v<version>-win-x64.zip`。
5. 生成包含便携 zip、OCR zip、安装器的 `SHA256SUMS.txt` 与 CHANGELOG 对应的 release notes。
6. 上传便携 zip、OCR zip、安装器、checksum 与 notes；任一包超出预算直接失败。

发布物文件名为 `wenshu-setup-<version>-amd64.exe`、`wenshu-<version>-win-x64.zip`、`wenshu-ocr-v<version>-win-x64.zip`、`SHA256SUMS.txt`，不提供 `.msi`。

## 预发布与干跑

- `workflow_dispatch` 可手动干跑，不创建 release。
- rc tag 必须标记 pre-release，避免 GitHub 的 `latest` 把 rc 当正式版。
- 发布后确认 `latest` 指向正式版，Release 页面包含 zip、安装器、校验和与已知问题。

## 回滚与热修

- 不移动已发布 tag；发布 patch 版本。
- 严重问题可把 release 标记为 pre-release，并尽快发布修复版。
- 热修从 release 分支 cherry-pick，保持 `main` 不回退。

## 代码签名

当前未做代码签名与自动更新，Windows SmartScreen 会提示未知发布者；文档中明确说明，不假装已签名。
