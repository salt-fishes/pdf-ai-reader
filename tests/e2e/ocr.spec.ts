import { expect, test } from "./fixtures";
import { openSample } from "./helpers";

test.describe("OCR with the runtime installed", () => {
  test.use({ e2eOptions: { seedRuntime: true } });

  test("recognizes a scanned page in the background and builds a selectable OCR layer", async ({
    page,
  }) => {
    await openSample(page);
    const pageInput = page.locator('header input[class*="pageInput"]');
    await pageInput.fill("6");
    await pageInput.press("Enter");
    await expect(page.getByText("当前第 6 页，共 6 页")).toBeAttached({ timeout: 15_000 });

    // No button and no dialog: the current scanned page is recognized in the
    // background, then a line-level transparent text layer appears.
    const ocrLayer = page.locator('[data-page="6"] [data-ocr-layer]');
    await expect(ocrLayer).toBeVisible({ timeout: 60_000 });
    await expect(ocrLayer).toContainText("附录");
    await expect(page.locator('[data-page="6"] [class*="ocrBadge"]')).toBeVisible();
    await expect(page.getByRole("dialog", { name: "扫描件 OCR" })).toHaveCount(0);

    // OCR text participates in full-text search and is labelled.
    await page.keyboard.press("Control+F");
    const search = page.getByRole("dialog", { name: "搜索文档" });
    await search.locator("input").fill("图A-1");
    const ocrResult = search.locator('[class*="searchResult"]').filter({ hasText: "P6" }).first();
    await expect(ocrResult).toBeVisible({ timeout: 15_000 });
    await expect(ocrResult.locator('[class*="searchOcr"]')).toBeVisible();
    await ocrResult.click();
    const ocrHit = page.locator('[data-page="6"] span[class*="searchHit"]').first();
    await expect(ocrHit).toBeVisible({ timeout: 10_000 });
    await expect
      .poll(
        () =>
          page.evaluate(() => {
            const viewport = document.querySelector<HTMLElement>("[data-reader]");
            const hit = document.querySelector<HTMLElement>(
              '[data-page="6"] span[class*="searchHit"]',
            );
            if (!viewport || !hit) return -1;
            const viewportRect = viewport.getBoundingClientRect();
            const rect = hit.getBoundingClientRect();
            const position = (rect.top - viewportRect.top) / viewportRect.height;
            return position > 0.02 && position < 0.45 ? 1 : 0;
          }),
        { timeout: 6_000 },
      )
      .toBe(1);
    await page.keyboard.press("Escape");

    // Select the first OCR line and quote it like native text.
    await page.evaluate(() => {
      const line = document.querySelector('[data-page="6"] [data-ocr-line]');
      if (!line) throw new Error("OCR line missing");
      const range = document.createRange();
      range.selectNodeContents(line);
      const selection = window.getSelection();
      selection?.removeAllRanges();
      selection?.addRange(range);
      document
        .querySelector("[data-reader]")
        ?.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
    });
    const toolbar = page.getByRole("toolbar", { name: "选中文字操作" });
    await expect(toolbar).toBeVisible();
    await expect(toolbar).toContainText("OCR");
    await toolbar.getByRole("button", { name: "引用" }).click();

    const panel = page.locator("[data-assistant-panel]");
    await panel.locator('button[aria-label="上下文来源"]').click();
    await expect(panel).toContainText("选中（OCR）", { timeout: 15_000 });
    await expect(panel).not.toContainText("没有文字层");

    // The line layer is restored from IndexedDB after reopening the document.
    await openSample(page, "sample-cn.pdf", { waitForText: false });
    await pageInput.fill("6");
    await pageInput.press("Enter");
    await expect(page.getByText("当前第 6 页，共 6 页")).toBeAttached({ timeout: 15_000 });
    await expect(page.locator('[data-page="6"] [data-ocr-layer]')).toBeVisible({
      timeout: 30_000,
    });
  });

  test("recognizes a scanned page automatically without a modal", async ({ page }) => {
    await openSample(page);
    const pageInput = page.locator('header input[class*="pageInput"]');
    await pageInput.fill("6");
    await pageInput.press("Enter");
    await expect(page.getByText("当前第 6 页，共 6 页")).toBeAttached({ timeout: 15_000 });
    await expect(page.getByRole("dialog", { name: "扫描件 OCR" })).toHaveCount(0);
    const layer = page.locator('[data-page="6"] [data-ocr-layer]');
    await expect(layer).toBeVisible({ timeout: 60_000 });
    await expect(layer).toContainText("扫描页示例");
  });

  test("switching to an uninstalled OCR model asks first and cancel keeps the active model", async ({
    page,
  }) => {
    await openSample(page);
    await page.locator('button[aria-label="设置"]').first().click();
    const settings = page.getByRole("dialog", { name: "设置" });
    await settings.getByRole("button", { name: "扫描件 OCR", exact: true }).click();
    const ocr = settings.locator('[data-settings-section="ocr"]');
    await expect(ocr).toContainText("PP-OCRv6 tiny · 已安装");
    await ocr.getByRole("button", { name: /^small 模型/ }).click();
    await expect(ocr).toContainText("尚未下载");
    await expect(ocr).toContainText("是否现在下载并切换");
    await ocr.getByRole("button", { name: "取消", exact: true }).click();
    await expect(ocr).toContainText("PP-OCRv6 tiny · 已安装");
    await expect(ocr).not.toContainText("是否现在下载并切换");
  });

  test("custom OCR mirror must be tested before saving and can be reset", async ({
    page,
    appServer,
  }) => {
    await openSample(page);
    await page.locator('button[aria-label="设置"]').first().click();
    const settings = page.getByRole("dialog", { name: "设置" });
    await settings.getByRole("button", { name: "扫描件 OCR", exact: true }).click();
    const ocr = settings.locator('[data-settings-section="ocr"]');
    await ocr.getByText("高级", { exact: true }).click();
    await ocr.getByRole("button", { name: "自定义镜像", exact: true }).click();
    const input = ocr.locator('input[placeholder*="mirror.example.com"]');
    const mirror = `${appServer.url}/ppocrv6`;
    await input.fill(mirror);
    const save = ocr.getByRole("button", { name: "保存", exact: true });
    await expect(save).toBeDisabled();
    await ocr.getByRole("button", { name: "测试连接", exact: true }).click();
    await expect(ocr).toContainText("3 个文件均可访问", { timeout: 15_000 });
    await expect(save).toBeEnabled();
    await save.click();
    await expect(ocr).toContainText("镜像已保存");
    const source = (await page.evaluate(() =>
      (
        window as unknown as {
          mygo: { call: (method: string, ...args: unknown[]) => Promise<unknown> };
        }
      ).mygo.call("Ocr.Source"),
    )) as { customBaseUrl: string | null };
    expect(source.customBaseUrl).toBe(mirror);
    await ocr.getByRole("button", { name: "恢复默认", exact: true }).click();
    await expect(ocr).toContainText("已恢复官方下载源");
    const reset = (await page.evaluate(() =>
      (
        window as unknown as {
          mygo: { call: (method: string, ...args: unknown[]) => Promise<unknown> };
        }
      ).mygo.call("Ocr.Source"),
    )) as { customBaseUrl: string | null };
    expect(reset.customBaseUrl).toBeNull();
  });
});

test.describe("OCR without the runtime installed", () => {
  test.use({ e2eOptions: { seedRuntime: false } });

  test("an uninstalled OCR runtime is a single explicit component download", async ({
    page,
    appServer,
  }) => {
    await openSample(page);
    await page.locator('button[aria-label="设置"]').first().click();
    const settings = page.getByRole("dialog", { name: "设置" });
    await settings.getByRole("button", { name: "扫描件 OCR", exact: true }).click();
    const ocr = settings.locator('[data-settings-section="ocr"]');
    await expect(ocr).toContainText("组件未安装");
    const tiny = ocr.getByRole("button", { name: /^tiny 模型/ });
    await expect(tiny).toBeDisabled();
    expect(appServer.runtimePackRequests).toBe(0);
    await ocr.getByRole("button", { name: /下载 OCR 组件/ }).click();
    await expect.poll(() => appServer.runtimePackRequests, { timeout: 30_000 }).toBe(1);
    await expect(ocr).toContainText("已就绪", { timeout: 30_000 });
    await expect(ocr).toContainText("PP-OCRv6 tiny · 已安装");
    const status = (await page.evaluate(() =>
      (
        window as unknown as {
          mygo: { call: (method: string, ...args: unknown[]) => Promise<unknown> };
        }
      ).mygo.call("Ocr.Status"),
    )) as { runtime?: { installed?: boolean } };
    expect(status.runtime?.installed).toBe(true);
  });
});
