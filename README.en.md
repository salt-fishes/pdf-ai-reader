# Wenshu · PDF × AI

Wenshu is a local-first PDF reader that keeps reading and conversation on the same page. The PDF itself stays on your machine; only the pages, text, screenshots and attachments you explicitly select are sent to the model you configure.

[中文说明](README.md) · [Architecture](docs/ARCHITECTURE.md) · [Privacy](docs/PRIVACY.md) · [Release](docs/RELEASE.md)

![Reading](docs/screenshots/reading.png)

## Why Wenshu

- **The PDF never leaves the machine.** pdf.js parses locally; the model only receives the context you select.
- **Citations jump to the line.** Each citation carries a short quote and returns to the exact line with a brief highlight.
- **Scanned pages work too.** A pure-Go OCR pipeline builds a line-level text layer locally for selection, search, highlights and questions.
- **Long documents stay cheap.** Local BM25 sends only relevant chunks; whole-document summaries run map-reduce.

## Overview

| Assistant                                    | Context                                  |
| -------------------------------------------- | ---------------------------------------- |
| ![Assistant](docs/screenshots/assistant.png) | ![Context](docs/screenshots/context.png) |

| Sidebar                                  | OCR                              |
| ---------------------------------------- | -------------------------------- |
| ![Sidebar](docs/screenshots/sidebar.png) | ![OCR](docs/screenshots/ocr.png) |

## Features

- Virtualized pages, true-DPR canvas, 100% = 96dpi, fit width / fit page.
- Ctrl + wheel zooms around the pointer without moving the current reading position.
- Every shortcut can be re-recorded in the shortcuts panel with conflict checks and reset-to-default.
- Color modes: original / follow system / invert / smart dark / grayscale / eye-care with intensity; follow system switches between original and smart dark with the OS theme.
- Password PDFs, recent documents, thumbnails, outline, internal and external links.
- Multi-tab reading with per-document page, zoom and color state; overflowing tabs scroll, and each tab closes by button, middle click or Delete.
- Side-by-side comparison: More menu → Open in new window, then tile the two windows.
- Full-text search with text-layer highlights, persistent highlights and Markdown/JSON export.
- Context: current page, all pages, ranges, TOC chapters, selection, page/region screenshots, attachments and quoted messages.
- Local BM25 filtering and map-reduce summaries with progress and cancellation.
- Streaming answers, reasoning stream, line-level citations with jump-and-flash, Markdown + KaTeX, token meter and configurable pricing.
- Icon-first assistant panel: one-row header, 2×2 quick actions, compact source badges, jump-to-latest and follow-current-page.
- Document-first answer policy with general knowledge and enabled external tools; source icons distinguish `▤` / `✦` / `⚙`, and a document-only switch turns the latter two off.
- Multiple chat sessions, history window, per-message quote/exclude.
- Local PP-OCRv6 tiny/small/medium OCR with a pure-Go pipeline and ONNX Runtime inference; custom mirror root supported.
- Single-binary MyGo desktop app (Go + WebView2), no Electron or Node runtime, manual update check, no telemetry.

## Quick start

Requires Node.js 24+, Go 1.27.3+, and the MyGo CLI v1.0.0-beta.12:

```bash
go install github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.12
# make sure $(go env GOPATH)/bin (on Windows usually %USERPROFILE%\go\bin) is in PATH
```

Development:

```bash
npm install
MOCK_AI=1 npm run dev   # PowerShell: $env:MOCK_AI="1"; npm run dev
```

`npm run dev` starts the Vite dev server and builds/runs the MyGo desktop app. Go services in the same process handle model configuration, streaming chat, MCP/Sciverse tools and OCR. Configure Base URL, model and API key in Settings → Model Service, or set `MOCK_AI=1` to stream a local mock answer without calling a real model.

Build:

```bash
npm run build              # mygo build: frontend + Wenshu.exe + NSIS installer in release/windows-amd64/
npm run build:win          # windows/amd64 + integrity-label fix for sandboxed workspaces
npm run package:ocr-pack   # release/ocr-pack for the OCR runtime component
```

Release artifacts are `wenshu-setup-<version>-amd64.exe`, `wenshu-<version>-win-x64.zip`, `wenshu-ocr-v<version>-win-x64.zip` and `SHA256SUMS.txt`; no MSI is produced. The installer installs per-user in `%LOCALAPPDATA%\Programs\Wenshu` and registers `.pdf` as an opener by default.

## Privacy

- The main PDF is parsed locally and never uploaded as a file.
- Only selected page text, selection, screenshots, attachments and questions are sent to the configured provider.
- Keys live in `%APPDATA%\Wenshu\provider.json` (development: `%APPDATA%\Wenshu Dev`; override with `WENSHU_DATA_DIR`), not in the frontend bundle.
- Chats, reading position, highlights, OCR text and recent documents live in local WebView2 storage.
- Recent document cache: ≤24MB per file, ≤64MB total, 8 entries.
- OCR inference runs locally; page images are never sent to a cloud OCR service.
- The tiny PP-OCRv6 model is embedded in the executable. The optional ONNX Runtime component (~12 MB compressed, Windows x64 CPU only) is downloaded and verified against `SHA256SUMS.txt` when OCR is first installed; small/medium models are downloaded on demand.
- Update checks run only when you click the button, and only against GitHub Releases.
- Settings → About can register Wenshu as a PDF opener. It never changes the default silently; Windows Settings asks you to confirm.

See [docs/PRIVACY.md](docs/PRIVACY.md) for details.

## Development

```bash
npm run typecheck
npm run lint
npm run format:check
npm test              # Vitest unit tests
npm run test:coverage # v8 coverage with src/lib thresholds
npm run test:go       # Go service, OCR and ONNX Runtime binding tests
npm run build:web
npm run build:win
npm run package:ocr-pack
npm run test:e2e      # drives release/windows-amd64/Wenshu.exe over WebView2 CDP
```

## Docs

[Documentation index](docs/README.md) · [Desktop (MyGo)](docs/DESKTOP.md) · [Architecture](docs/ARCHITECTURE.md) · [Brand](docs/BRAND.md) · [Brand system v3](docs/brand/v3/brand-system.png) · [Icon directions](docs/brand/v3/brand-v3.png) · [OCR mirror](docs/OCR-MIRROR.md) · [Roadmap](docs/ROADMAP.md)

## License

MIT. See [LICENSE](LICENSE), [CONTRIBUTING.md](CONTRIBUTING.md), [SECURITY.md](SECURITY.md) and [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
