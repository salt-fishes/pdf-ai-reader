import { defineConfig } from "@playwright/test";

// E2E drives the production MyGo app (release/windows-amd64/Wenshu.exe) through
// WebView2's DevTools endpoint. Run `npm run build:win && npm run package:ocr-pack`
// first; tests launch and close one app instance at a time.
export default defineConfig({
  testDir: "tests/e2e",
  timeout: 90_000,
  expect: { timeout: 12_000 },
  fullyParallel: false,
  workers: 1,
  reporter: [["list"]],
  use: {
    baseURL: "http://mygo.localhost/",
    screenshot: "only-on-failure",
    viewport: { width: 1440, height: 900 },
  },
});
