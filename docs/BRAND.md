# 品牌与图标

## 标记

BrandMark 是文疏的唯一品牌几何：珊瑚书脊 + 米白纸页 + 星芒。源文件：

- `build/icon.svg`：完整标记，用于 48px 以上的应用图标。
- `build/icon-small.svg`：去掉文字线的小尺寸变体，用于 16/24/32px；16px 下星芒近似一个光点。
- `build/favicon.svg`：浏览器标签页，使用同一书脊几何。
- `public/favicon.svg`：由 `build/favicon.svg` 复制，不要手改生成物。
- `build/icon.png`：512×512。
- `public/icon.png`：由 `build/icon.png` 复制，供关于页与开发窗口图标使用。
- `build/icon.ico`：16/24/32/48/64/128/256。
- `build/pdf-file.svg` / `build/pdf-file-small.svg`：白底 PDF 文件图标；生成 `build/pdf-file.ico` 与 `build/pdf-file.png`，随安装包放在 exe 同目录，供 `.pdf` 的 `DefaultIcon` 使用。

运行 `npm run icons` 可重复生成 PNG、ICO、PDF 文件图标与 favicon；`prebuild` 会自动执行。不要手改生成物。

呼吸灯不使用实心按钮：`AssistantFab` 只渲染 54px 命中区里的透明星芒，暖光由 `.glow` 承担。星芒使用 `--accent`（浅色为深珊瑚、夜间为浅珊瑚），生成中只加强光晕，不换图形。

## 命名边界

用户可见层统一使用「文疏 / Wenshu」，内部兼容标识不要随手改：

| 标识                     | 当前值                                                            | 原因                                                   |
| ------------------------ | ----------------------------------------------------------------- | ------------------------------------------------------ |
| 可执行文件               | `Wenshu.exe`                                                      | 安装目录、快捷方式、任务管理器与文件属性都显示新品牌。 |
| 安装目录                 | `%LOCALAPPDATA%\Programs\Wenshu`                                  | 由 `windows.installDirName` 决定。                     |
| 安装包 / 便携包 / OCR 包 | `wenshu-setup-*`、`wenshu-*`、`wenshu-ocr-v*`                     | 发布物与 checksum 文件名同步。                         |
| PDF ProgID               | `Wenshu.pdf`（设置页）/ `cn.paperreader.app.wenshu.pdf`（安装器） | 资源管理器“打开方式”与 `DefaultIcon` 使用。            |
| Capabilities 根          | `Software\Wenshu`                                                 | 默认应用列表中的应用信息。                             |
| 安装身份                 | `cn.paperreader.app.wenshu`                                       | MyGo 安装器的卸载项与安装标识。                        |
| 用户数据目录             | `%APPDATA%\Wenshu`（开发 `%APPDATA%\Wenshu Dev`）                 | `WENSHU_DATA_DIR` 可覆盖；旧 Electron 目录不兼容。     |
| localStorage 键          | `pdf-ai-reader:*`                                                 | 保留历史偏好与数据兼容。                               |
| GitHub 仓库              | `salt-fishes/pdf-ai-reader`                                       | 远程仓库地址，重命名仓库后再统一。                     |

MyGo 安装器会在安装时清理旧的 Electron 版 `Wenshu.pdf` / `Applications\Wenshu.exe` / `Software\Wenshu` 与 `PaperReader` /「纸间」注册项及旧快捷方式。

## 桌面使用

- `resources/icon.png`（1024px，由 `build/icon.svg` 经 `npm run icons` 生成）被 MyGo 用于 exe 资源、NSIS 安装器/卸载器与快捷方式。
- `resources/windows-amd64/pdf-file.ico` 随应用放在 exe 同目录；`.pdf` 的 `DefaultIcon` 指向它，文件与应用图标分开。
- 窗口与标题栏由 MyGo 提供：隐藏系统标题栏，保留 52px 自绘栏与右侧 Windows 原生窗口按钮；品牌标记 22px，不要在这里放第二套自绘按钮。
- 关于页 Hero 使用 `public/icon.png`。

## 色板

| Token                    | 值                    | 用途                             |
| ------------------------ | --------------------- | -------------------------------- |
| `--brand-600`            | `#c2410c`             | 主按钮、active、聚焦、AI 入口    |
| `--brand-700`            | `#9a3412`             | 按下、链接、强调文字             |
| `--brand-100`            | `#fdece5`             | 柔和背景、选中底色               |
| `--brand-a{NN}`          | `color-mix(...)`      | 透明度阶梯，组件按需引用         |
| `--brand-coral`          | `#ff7a59`             | 应用图标书脊、星芒、PDF 标签     |
| `--brand-amber`          | `#ffb35c`             | 呼吸灯生成态、暖光               |
| `--accent-solid`         | `#c2410c`             | 实心主按钮（夜间不随文字色变浅） |
| `--teal`                 | `#0ea5b7`             | 信息、搜索命中                   |
| `--amber`                | `#f59e0b`             | 高亮、OCR 提示                   |
| `--success` / `--danger` | `#10b981` / `#dc4b4b` | 成功 / 危险                      |

品牌色只用于主操作、active、焦点环和 AI 入口；不要拿它表示成功或警告。

## 对比度

浅色主题：

- `--ink` `#1b1a22` 对 surface 16.97:1、paper 15.57:1、reading 13.85:1。
- `--muted` `#66626d` 对 surface 5.85:1、paper 5.37:1、reading 4.77:1，满足 AA。
- `--brand-600` `#c2410c` 对白 5.18:1；白字在 `--accent-solid` 上同为 5.18:1。
- `--faint` `#9b96a0` 只用于图标、边框与分隔线，不用于文本。

夜间主题：正文 `--ink` `#ece8e2` 对 surface 14.39:1、paper 15.48:1；
次要文字 `--muted` `#aaa4ad` 对 surface 7.21:1；`--accent` `#ff9a78` 对 surface 8.49:1。
`--faint` 同样只用于非文本元素。

## 尺寸与网格

- 品牌标记使用 24×24 viewBox：书脊 `3.2 → 7.6`，纸页 `9.4 → 20.8`，星芒落在纸页右下。
- 图标线宽在 24 viewBox 下为 2；14px 渲染约 1.17px，16px 约 1.33px。
- 界面图标四档：14（菜单/内联）、16（工具栏/设置导航）、18（对话框关闭）、20（空状态）。
- 品牌标记：22（顶栏）、64（关于）。
- 16px 下使用简化变体：书脊 + 纸页，不放星芒；32px 以上才出现星芒。
- 呼吸灯星芒 23px，命中区 54px；没有圆底、没有边框。

## 使用禁区

- 不要拉伸、旋转、描边或改变标记比例。
- 不要在标记上叠加文字或第二个星芒。
- 不要把品牌色替换成 provider 品牌色。
- 不要把 `--faint` 用于正文或元信息文字。
