import { readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import type { Page } from "@playwright/test";
import { expect } from "./fixtures";
import { APP_URL } from "./fixtures";

const FIXTURES = join(fileURLToPath(new URL(".", import.meta.url)), "..", "fixtures", "pdf");

function fixtureBase64(name: string): string {
  return readFileSync(join(FIXTURES, name)).toString("base64");
}

export async function gotoApp(page: Page): Promise<void> {
  await page.goto(APP_URL);
  await page.waitForSelector("#root > div", { timeout: 20_000 });
}

/** Drop a PDF fixture into the app without relying on a static /samples directory. */
export async function dropFixture(
  page: Page,
  fileName: string,
  options: { waitForHeader?: boolean } = {},
): Promise<void> {
  const base64 = fixtureBase64(fileName);
  await page.evaluate(
    ({ name, data }) => {
      const binary = atob(data);
      const bytes = new Uint8Array(binary.length);
      for (let index = 0; index < binary.length; index += 1) {
        bytes[index] = binary.charCodeAt(index);
      }
      const file = new File([bytes], name, { type: "application/pdf" });
      const transfer = new DataTransfer();
      transfer.items.add(file);
      const root = document.querySelector("#root > div");
      if (!root) throw new Error("app root missing");
      root.dispatchEvent(
        new DragEvent("drop", { dataTransfer: transfer, bubbles: true, cancelable: true }),
      );
    },
    { name: fileName, data: base64 },
  );
  if (options.waitForHeader !== false) {
    await expect(page.locator("header")).toContainText(fileName);
  }
}

export async function openSample(
  page: Page,
  fileName = "sample-cn.pdf",
  options: { waitForText?: boolean } = {},
): Promise<void> {
  await gotoApp(page);
  await dropFixture(page, fileName);
  if (options.waitForText !== false) {
    await expect(page.locator('[data-page="1"] .textLayer span').first()).toBeVisible({
      timeout: 20_000,
    });
  } else {
    await expect(page.locator("[data-reader] [data-page]").first()).toBeVisible({
      timeout: 20_000,
    });
  }
}

/** Open another fixture without reloading the page, preserving in-memory state. */
export async function dropSample(page: Page, fileName: string): Promise<void> {
  await dropFixture(page, fileName);
}

/** Wait for the assistant panel entrance/geometry animations to settle. */
export async function waitForPanelSettled(page: Page): Promise<void> {
  const panel = page.locator("[data-assistant-panel]");
  await expect(panel).toBeVisible();
  await panel.evaluate(async (element) => {
    await new Promise<void>((resolve) => {
      requestAnimationFrame(() => requestAnimationFrame(() => resolve()));
    });
    const running = element
      .getAnimations()
      .filter((animation) => animation.playState === "running");
    await Promise.all(running.map((animation) => animation.finished.catch(() => undefined)));
  });
}
