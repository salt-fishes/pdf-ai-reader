import { expect, test } from "./fixtures";
import { streamChatText, streamChatToolCall } from "./fixtures";
import { openSample } from "./helpers";

test("tool settings expose Sciverse and MCP configuration", async ({ page }) => {
  await openSample(page);
  await page.locator('button[aria-label="设置"]').first().click();
  const settings = page.getByRole("dialog", { name: "设置" });
  await settings.getByRole("button", { name: "外部工具", exact: true }).click();

  await expect(settings.getByText("外部工具（MCP / Skills）")).toBeVisible();
  await expect(settings.getByText("学术检索 · Sciverse")).toBeVisible();
  await expect(settings.getByRole("switch", { name: "允许 AI 调用外部工具" })).toBeVisible();
  await expect(settings.getByText("添加 MCP 服务器", { exact: true })).toBeVisible();
});

test("renders external tool cards from the chat stream", async ({ page, appServer }) => {
  const config = (await page.evaluate(
    (url) =>
      (
        window as unknown as {
          mygo: { call: (method: string, ...args: unknown[]) => Promise<unknown> };
        }
      ).mygo.call("Mcp.Save", {
        enabled: true,
        servers: [{ name: "E2E 工具", url, enabled: true }],
      }),
    `${appServer.url}/mcp`,
  )) as { servers?: Array<{ id: string }> };
  const serverId = config.servers?.[0]?.id;
  expect(serverId).toBeTruthy();
  const toolName = `mcp_${String(serverId).replace(/[^a-zA-Z0-9]/g, "")}_semantic_search`;

  let round = 0;
  appServer.setChatHandler(async (_body, res) => {
    round += 1;
    if (round === 1) {
      await streamChatToolCall(res, {
        id: "call_1",
        name: toolName,
        arguments: JSON.stringify({ query: "graphene battery" }),
      });
      return;
    }
    await streamChatText(res, "检索完成。");
  });

  await openSample(page);
  await page.locator("[data-assistant-fab]").click();
  const panel = page.locator("[data-assistant-panel]");
  await panel.locator("textarea").fill("查一下石墨烯电池的循环稳定性");
  await panel.locator('button[aria-label="发送"]').click();

  await expect(panel.getByLabel("外部工具调用")).toBeVisible({ timeout: 20_000 });
  await expect(panel).toContainText("Sciverse 学术检索");
  await expect(panel).toContainText("检索完成。");
  await expect.poll(() => appServer.mcpCalls.length).toBe(1);
  expect(appServer.mcpCalls[0]?.name).toBe("semantic_search");
});
