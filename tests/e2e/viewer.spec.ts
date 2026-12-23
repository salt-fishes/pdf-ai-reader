import { expect, test } from "./fixtures";
import { dropFixture, openSample } from "./helpers";
test("page thumbnails load and jump", async ({ page }) => {
  await openSample(page, "sample-long.pdf");
  await expect(page.locator('header [class*="pager"]')).toContainText("/ 32");

  await page.locator('[aria-label="页面"]').click();
  const sidebar = page.locator('aside[aria-label="页面"]');
  await expect(sidebar).toBeVisible();
  await expect(sidebar.locator('button[aria-label="第 1 页"]')).toHaveAttribute(
    "aria-current",
    "page",
  );

  const thumbs = sidebar.locator('[class*="thumbFrame"] img');
  await expect(thumbs.first()).toBeVisible({ timeout: 15_000 });
  expect(await thumbs.count()).toBeGreaterThan(3);

  await sidebar.locator('button[aria-label="第 5 页"]').click();
  await expect(page.locator('header input[class*="pageInput"]')).toHaveValue("5");
});

test("virtualizes a long page sidebar", async ({ page }) => {
  await openSample(page, "sample-long.pdf");
  await page.locator('[aria-label="页面"]').click();
  const sidebar = page.locator('aside[aria-label="页面"]');
  const pageButtons = sidebar.locator('button[aria-label^="第 "]');
  expect(await pageButtons.count()).toBeLessThan(32);

  await sidebar.locator('[class*="sidebarBody"]').evaluate((element) => {
    element.scrollTop = element.scrollHeight;
  });
  await expect(sidebar.getByRole("button", { name: "第 32 页", exact: true })).toBeVisible();
  expect(await pageButtons.count()).toBeLessThan(32);
});

test("virtualizes pages and mounts the jump target", async ({ page }) => {
  await openSample(page, "sample-long.pdf");
  const mounted = await page.locator("[data-page]").count();
  expect(mounted).toBeLessThanOrEqual(6);
  expect(mounted).toBeGreaterThan(0);
  expect(
    await page
      .locator("[data-page] canvas")
      .evaluateAll((items) => items.filter((item) => (item as HTMLCanvasElement).width > 0).length),
  ).toBeLessThanOrEqual(3);

  const pageInput = page.locator('header input[class*="pageInput"]');
  await pageInput.fill("30");
  await pageInput.press("Enter");
  await expect(page.getByText("当前第 30 页，共 32 页")).toBeAttached({ timeout: 10_000 });
  await expect(page.locator('[data-page="30"]')).toBeVisible({ timeout: 10_000 });
  await expect(page.locator('[data-page="1"]')).toHaveCount(0);
  expect(await page.locator("[data-page]").count()).toBeLessThanOrEqual(6);
  expect(
    await page
      .locator("[data-page] canvas")
      .evaluateAll((items) => items.filter((item) => (item as HTMLCanvasElement).width > 0).length),
  ).toBeLessThanOrEqual(3);
});

test("PDF tabs keep independent reading state and release inactive pages", async ({ page }) => {
  await openSample(page, "sample-long.pdf");
  await dropFixture(page, "sample-small.pdf");
  await expect(page.getByRole("tab")).toHaveCount(2);

  const longTab = page.getByRole("tab", { name: /sample-long\.pdf/ });
  await longTab.click();
  await expect(page.locator('[data-page="1"] .textLayer span').first()).toBeVisible();
  const pageInput = page.locator('header input[class*="pageInput"]');
  await pageInput.fill("10");
  await pageInput.press("Enter");
  await expect(page.locator('[data-page="10"]')).toBeVisible();

  await page.getByRole("tab", { name: /sample-small\.pdf/ }).click();
  await expect(page.locator('[data-page="1"] .textLayer span').first()).toBeVisible();
  expect(
    await page
      .locator("[data-page] canvas")
      .evaluateAll((items) => items.filter((item) => (item as HTMLCanvasElement).width > 0).length),
  ).toBeLessThanOrEqual(3);

  await longTab.click();
  await expect(page.locator('[data-page="10"]')).toBeVisible();
  await expect(pageInput).toHaveValue("10");

  await longTab.focus();
  await page.keyboard.press("Delete");
  await expect(page.getByRole("tab")).toHaveCount(1);
  await expect(page.getByRole("tab", { name: /sample-small\.pdf/ })).toHaveAttribute(
    "aria-selected",
    "true",
  );
});

test("switching back to a loaded tab reuses the cached document", async ({ page }) => {
  await openSample(page, "sample-long.pdf");
  await dropFixture(page, "sample-small.pdf");
  await expect(page.getByRole("tab")).toHaveCount(2);
  await expect(page.locator('[data-page="1"] .textLayer span').first()).toBeVisible();

  await page.evaluate(() => {
    document.body.dataset.probeFileReads = "0";
    document.body.dataset.probeLoading = "0";
    const original = File.prototype.arrayBuffer;
    File.prototype.arrayBuffer = function () {
      document.body.dataset.probeFileReads = String(
        Number(document.body.dataset.probeFileReads || "0") + 1,
      );
      return original.call(this);
    };
    const observer = new MutationObserver(() => {
      if (document.body.textContent?.includes("正在解析文档")) {
        document.body.dataset.probeLoading = "1";
      }
    });
    observer.observe(document.body, { childList: true, subtree: true, characterData: true });
  });

  await page.getByRole("tab", { name: /sample-long\.pdf/ }).click();
  await expect(page.locator('[data-page="1"] .textLayer span').first()).toBeVisible();
  await expect(page.getByRole("tab", { name: /sample-long\.pdf/ })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  expect(await page.evaluate(() => document.body.dataset.probeFileReads)).toBe("0");
  expect(await page.evaluate(() => document.body.dataset.probeLoading)).toBe("0");
});

test("tab close buttons work and every open tab stays reachable", async ({ page }) => {
  await openSample(page, "sample-small.pdf");
  for (const file of [
    "sample-cn.pdf",
    "sample-mixed.pdf",
    "sample-links.pdf",
    "sample-cn.pdf",
    "sample-small.pdf",
    "sample-cn.pdf",
    "sample-mixed.pdf",
    "sample-links.pdf",
    "sample-small.pdf",
  ]) {
    await dropFixture(page, file);
  }
  await expect(page.getByRole("tab")).toHaveCount(10);
  await page.setViewportSize({ width: 1024, height: 800 });

  const pager = page.locator('header [class*="pager"]');
  const pagerBox = await pager.boundingBox();
  const pageInputBox = await page.locator('header input[class*="pageInput"]').boundingBox();
  expect(pagerBox?.width ?? 0).toBeGreaterThan(50);
  expect(pageInputBox?.width ?? 0).toBeGreaterThanOrEqual(34);

  const list = page.locator('header [role="tablist"]');
  const overflow = await list.evaluate((element) => element.scrollWidth > element.clientWidth + 1);
  expect(overflow).toBe(true);

  const close = page.locator('header [class*="tabClose"]').nth(1);
  await close.hover();
  await close.click();
  await expect(page.getByRole("tab")).toHaveCount(9);

  await page.getByRole("tab").first().focus();
  await page.keyboard.press("End");
  const last = page.getByRole("tab").last();
  await expect(last).toHaveAttribute("aria-selected", "true");
  await expect
    .poll(() =>
      last.evaluate((element) => {
        const listRect = element.closest('[role="tablist"]')?.getBoundingClientRect();
        const rect = element.getBoundingClientRect();
        return Boolean(
          listRect && rect.left >= listRect.left - 1 && rect.right <= listRect.right + 1,
        );
      }),
    )
    .toBe(true);
});

test("PDF tabs can be reordered by dragging", async ({ page }) => {
  await openSample(page, "sample-long.pdf");
  await dropFixture(page, "sample-small.pdf");
  await dropFixture(page, "sample-cn.pdf");
  await expect(page.getByRole("tab")).toHaveCount(3);

  await page.getByRole("tab").nth(2).dragTo(page.getByRole("tab").nth(0));
  await expect(page.getByRole("tab").nth(0)).toContainText("sample-cn.pdf");
  await expect(page.getByRole("tab").nth(1)).toContainText("sample-long.pdf");
  await expect(page.getByRole("tab").nth(2)).toContainText("sample-small.pdf");
});

test("PDF tabs and reading state restore after reload", async ({ page }) => {
  await openSample(page, "sample-long.pdf");
  const pageInput = page.locator('header input[class*="pageInput"]');
  await pageInput.fill("10");
  await pageInput.press("Enter");
  await expect(page.locator('[data-page="10"]')).toBeVisible();
  await dropFixture(page, "sample-small.pdf");
  await expect(page.getByRole("tab")).toHaveCount(2);
  await expect(page.locator('header [class*="pager"]')).toContainText("/ 3");
  await page.waitForTimeout(400);

  await page.reload();
  await expect(page.getByRole("tab")).toHaveCount(2, { timeout: 15_000 });
  await expect(page.getByRole("tab", { name: /sample-small\.pdf/ })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await expect(page.locator("header")).toContainText("sample-small.pdf");

  await page.getByRole("tab", { name: /sample-long\.pdf/ }).click();
  await expect(page.locator('[data-page="10"]')).toBeVisible({ timeout: 15_000 });
  await expect(pageInput).toHaveValue("10");
});

test("a slow stale tab open cannot overwrite the latest active tab", async ({ page }) => {
  await openSample(page, "sample-small.pdf");
  await page.evaluate(() => {
    const original = File.prototype.arrayBuffer;
    File.prototype.arrayBuffer = function () {
      if (this.name === "sample-long.pdf") {
        return new Promise((resolve, reject) => {
          setTimeout(() => original.call(this).then(resolve, reject), 900);
        });
      }
      return original.call(this);
    };
  });

  await dropFixture(page, "sample-long.pdf", { waitForHeader: false });
  await expect(page.getByRole("tab")).toHaveCount(2);
  await dropFixture(page, "sample-small.pdf");
  await expect(page.locator('header [class*="pager"]')).toContainText("/ 3");
  await page.waitForTimeout(1400);

  await expect(page.getByRole("tab", { name: /sample-small\.pdf/ }).last()).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await expect(page.locator('[data-page="1"]')).toContainText("三页测试文档");
  await expect(page.locator('header [class*="pager"]')).toContainText("/ 3");
});

test("same-page scroll offset is captured when reloading tabs", async ({ page }) => {
  await openSample(page, "sample-long.pdf");
  await page.locator('[data-page="2"]').scrollIntoViewIfNeeded();
  await expect(page.locator('[data-page="2"] .textLayer span').first()).toBeVisible();
  await page.locator("[data-reader]").evaluate((element) => {
    element.scrollTop = 1800;
  });
  await page.waitForTimeout(100);
  await page.reload();

  await expect(page.getByRole("tab", { name: /sample-long\.pdf/ })).toBeVisible();
  await expect
    .poll(
      () =>
        page.evaluate(() => document.querySelector<HTMLElement>("[data-reader]")?.scrollTop ?? 0),
      { timeout: 10_000 },
    )
    .toBeGreaterThan(1750);
});

test("virtualizes mixed page sizes without shifting the scroll height", async ({ page }) => {
  await openSample(page, "sample-mixed.pdf");
  const input = page.locator('header input[class*="pageInput"]');
  await input.fill("4");
  await input.press("Enter");
  await expect(page.getByText("当前第 4 页，共 40 页")).toBeAttached({ timeout: 10_000 });
  const tall = await page.locator('[data-page="4"]').evaluate((element) => {
    const viewport = document.querySelector<HTMLElement>("[data-reader]")!;
    return {
      height: element.getBoundingClientRect().height,
      scrollHeight: viewport.scrollHeight,
    };
  });

  await input.fill("5");
  await input.press("Enter");
  await expect(page.getByText("当前第 5 页，共 40 页")).toBeAttached({ timeout: 10_000 });
  const short = await page.locator('[data-page="5"]').evaluate((element) => {
    const viewport = document.querySelector<HTMLElement>("[data-reader]")!;
    return {
      height: element.getBoundingClientRect().height,
      scrollHeight: viewport.scrollHeight,
    };
  });

  expect(tall.height).toBeGreaterThan(short.height * 2);
  expect(Math.abs(tall.scrollHeight - short.scrollHeight)).toBeLessThan(5);
});

test("reopens a recent document from the local cache", async ({ page }) => {
  await openSample(page, "sample-small.pdf");
  await page.locator('button[aria-label="更多"]').click();
  await page.getByRole("menuitem", { name: /关闭文档/ }).click();
  await expect(page.getByText("最近文档")).toBeVisible({ timeout: 15_000 });
  const recent = page.locator('[class*="recentItem"]').filter({ hasText: "sample-small.pdf" });
  await expect(recent).toBeVisible();
  await recent.click();
  await expect(page.locator("header")).toContainText("sample-small.pdf", { timeout: 15_000 });
  await expect(page.locator('header [class*="pager"]')).toContainText("/ 3");
});

test("search highlights matches in the text layer", async ({ page }) => {
  await openSample(page);
  await page.keyboard.press("Control+F");
  const search = page.getByRole("dialog", { name: "搜索文档" });
  await search.locator("input").fill("上下文");

  const result = search.locator('[class*="searchResult"]').filter({ hasText: "P2" }).first();
  await expect(result).toBeVisible({ timeout: 15_000 });
  await result.click();

  const hits = page.locator('[data-page="2"] span[class*="searchHit"]');
  await expect(hits.first()).toBeVisible({ timeout: 10_000 });
  expect(await hits.count()).toBeGreaterThan(0);

  // The clicked occurrence is scrolled into the upper-middle of the viewport,
  // not just the page top.
  await expect
    .poll(
      () =>
        page.evaluate(() => {
          const viewport = document.querySelector<HTMLElement>("[data-reader]");
          const hit = document.querySelector<HTMLElement>(
            '[data-page="2"] span[class*="searchHit"]',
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
  await expect(page.locator('[class*="searchHit"]')).toHaveCount(0);
});

test("inline PDF links navigate internally and expose external URLs", async ({ page }) => {
  await openSample(page, "sample-links.pdf");
  const external = page.locator('[data-page="1"] a[class*="link"]');
  await expect(external).toHaveCount(1);
  expect(await external.getAttribute("href")).toBe("https://openai.com/");

  await page.locator('[data-page="1"] button[class*="link"]').click();
  await expect(page.getByText("当前第 2 页，共 2 页")).toBeAttached({ timeout: 10_000 });
});

test("cross-page selection joins page ranges", async ({ page }) => {
  await openSample(page);
  await page.locator('[data-page="2"]').scrollIntoViewIfNeeded();
  await expect(page.locator('[data-page="2"] .textLayer span').first()).toBeVisible({
    timeout: 15_000,
  });
  const selected = await page.evaluate(() => {
    const first = document.querySelector<HTMLElement>('[data-page="1"] .textLayer span');
    const second = document.querySelector<HTMLElement>('[data-page="2"] .textLayer span');
    if (!first?.firstChild || !second?.firstChild) return "";
    const range = document.createRange();
    range.setStart(first.firstChild, 0);
    range.setEnd(second.firstChild, Math.min(6, second.firstChild.nodeValue?.length ?? 0));
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
    document
      .querySelector('[data-page="1"]')
      ?.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
    return selection?.toString() ?? "";
  });
  expect(selected.length).toBeGreaterThan(10);

  const toolbar = page.locator('[class*="selectionToolbar"]');
  await expect(toolbar).toBeVisible();
  await toolbar.getByRole("button", { name: /引用/ }).click();
  const panel = page.locator("[data-assistant-panel]");
  await panel.locator('button[aria-label="上下文来源"]').click();
  await expect(panel).toContainText("选中 · P1–P2");
});

test("highlights persist across reload and export as Markdown", async ({ page }) => {
  await openSample(page);
  const page2 = page.locator('[data-page="2"]');
  await page2.scrollIntoViewIfNeeded();
  await expect(page2.locator(".textLayer span").first()).toBeVisible({ timeout: 15_000 });

  const selectedText = await page.evaluate(() => {
    const pageElement = document.querySelector<HTMLElement>('[data-page="2"]');
    const target = [...(pageElement?.querySelectorAll<HTMLElement>(".textLayer span") ?? [])].find(
      (element) => (element.textContent ?? "").includes("阅读"),
    );
    if (!target) return "";
    const range = document.createRange();
    range.selectNodeContents(target);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
    pageElement?.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
    return selection?.toString() ?? "";
  });
  expect(selectedText.length).toBeGreaterThan(2);

  const toolbar = page.locator('[class*="selectionToolbar"]');
  await expect(toolbar).toBeVisible();
  await toolbar.getByRole("button", { name: /高亮/ }).click();

  await page.locator('[aria-label="高亮"]').first().click();
  const sidebar = page.locator('aside[aria-label="高亮"]');
  await expect(sidebar).toContainText(selectedText.slice(0, 4));

  const downloadPromise = page.waitForEvent("download");
  await sidebar.getByRole("button", { name: "Markdown" }).click();
  const download = await downloadPromise;
  expect(download.suggestedFilename()).toContain("highlights.md");

  await openSample(page);
  await page.locator('[aria-label="高亮"]').first().click();
  await expect(page.locator('aside[aria-label="高亮"]')).toContainText(selectedText.slice(0, 4));
});

test("highlight jump lands on the highlighted line, not the page top", async ({ page }) => {
  await openSample(page);
  const page2 = page.locator('[data-page="2"]');
  await page2.scrollIntoViewIfNeeded();
  await expect(page2.locator(".textLayer span").first()).toBeVisible({ timeout: 15_000 });

  const selectedText = await page.evaluate(() => {
    const pageElement = document.querySelector<HTMLElement>('[data-page="2"]');
    const spans = [...(pageElement?.querySelectorAll<HTMLElement>(".textLayer span") ?? [])];
    const target = spans.find((element) => (element.textContent ?? "").includes("阅读"));
    if (!target) return "";
    const range = document.createRange();
    range.selectNodeContents(target);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
    pageElement?.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
    return selection?.toString() ?? "";
  });
  expect(selectedText.length).toBeGreaterThan(2);

  const toolbar = page.locator('[class*="selectionToolbar"]');
  await toolbar.getByRole("button", { name: /高亮/ }).click();
  await page.locator('[aria-label="高亮"]').first().click();
  const sidebar = page.locator('aside[aria-label="高亮"]');
  await expect(sidebar).toContainText(selectedText.slice(0, 4));

  // Scroll far away, then jump from the sidebar.
  const viewport = page.locator("[data-reader]");
  await viewport.evaluate((element) => {
    element.scrollTop = element.scrollHeight * 0.8;
  });
  await page.waitForTimeout(300);
  await sidebar.locator('[class*="highlightItem"]').first().click();

  const highlightPosition = () =>
    page.evaluate(() => {
      const viewport = document.querySelector<HTMLElement>("[data-reader]");
      const highlight = document.querySelector<HTMLElement>('[data-page="2"] [class*="highlight"]');
      if (!viewport || !highlight) return -1;
      const viewportRect = viewport.getBoundingClientRect();
      const rect = highlight.getBoundingClientRect();
      return (rect.top - viewportRect.top) / viewportRect.height;
    });

  await expect
    .poll(
      async () => {
        const position = await highlightPosition();
        return position > 0.06 && position < 0.45;
      },
      { timeout: 6_000 },
    )
    .toBe(true);
});

test("restores the saved scroll offset, not just the page number", async ({ page }) => {
  await openSample(page, "sample-long.pdf");
  await page.evaluate(() => {
    const viewport = document.querySelector<HTMLElement>("[data-reader]");
    if (viewport) viewport.scrollTop = 1800;
  });
  await page.waitForTimeout(1000);

  await openSample(page, "sample-long.pdf", { waitForText: false });
  await expect
    .poll(
      () =>
        page.evaluate(() => document.querySelector<HTMLElement>("[data-reader]")?.scrollTop ?? 0),
      { timeout: 8_000 },
    )
    .toBeGreaterThan(1750);
});

test("Ctrl + wheel zooms around the pointer without shifting the page", async ({ page }) => {
  await openSample(page, "sample-long.pdf");
  const target = page.locator('[data-page="4"]');
  const pageInput = page.locator('header input[class*="pageInput"]');
  await pageInput.fill("4");
  await pageInput.press("Enter");
  await expect(target).toBeVisible();
  await page.waitForTimeout(400);

  const viewerBox = await page.locator("[data-reader]").boundingBox();
  const beforeBox = await target.boundingBox();
  if (!viewerBox || !beforeBox) throw new Error("viewer or page missing");

  const pointerX = Math.min(
    Math.max(beforeBox.x + beforeBox.width / 2, viewerBox.x + 20),
    viewerBox.x + viewerBox.width - 20,
  );
  const visibleTop = Math.max(beforeBox.y, viewerBox.y + 60);
  const visibleBottom = Math.min(
    beforeBox.y + beforeBox.height,
    viewerBox.y + viewerBox.height - 60,
  );
  const pointerY = (visibleTop + visibleBottom) / 2;
  const fractionBefore = (pointerY - beforeBox.y) / beforeBox.height;

  const zoom = page.locator('header button[aria-label^="缩放 "]');
  const beforeZoom = await zoom.innerText();

  await page.mouse.move(pointerX, pointerY);
  await page.keyboard.down("Control");
  await page.mouse.wheel(0, -180);
  await page.keyboard.up("Control");

  await expect.poll(async () => zoom.innerText(), { timeout: 6_000 }).not.toBe(beforeZoom);
  await expect
    .poll(
      () =>
        page.evaluate(
          ({ y, fraction }) => {
            const rect = document
              .querySelector<HTMLElement>('[data-page="4"]')
              ?.getBoundingClientRect();
            if (!rect) return 1;
            return Math.abs((y - rect.top) / rect.height - fraction);
          },
          { y: pointerY, fraction: fractionBefore },
        ),
      { timeout: 6_000 },
    )
    .toBeLessThan(0.08);
});

test("records a custom shortcut and uses it immediately", async ({ page }) => {
  await openSample(page);

  await page.getByRole("button", { name: "快捷键" }).click();
  const dialog = page.getByRole("dialog", { name: "快捷键" });
  await expect(dialog).toBeVisible();

  await dialog.getByRole("button", { name: "修改快捷键：放大" }).click();
  await page.keyboard.press("Control+Shift+E");
  const row = dialog.getByRole("button", { name: "修改快捷键：放大" });
  await expect(row).toContainText("Ctrl");
  await expect(row).toContainText("Shift");
  await expect(row).toContainText("E");

  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();

  const zoom = page.locator('header button[aria-label^="缩放 "]');
  const beforeZoom = await zoom.innerText();
  await page.keyboard.press("Control+Shift+E");
  await expect.poll(async () => zoom.innerText(), { timeout: 6_000 }).not.toBe(beforeZoom);

  // The default ? chord still opens the editor.
  await page.keyboard.press("?");
  await expect(dialog).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
});
