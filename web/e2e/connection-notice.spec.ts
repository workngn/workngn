import { expect, type Locator } from "@playwright/test";
import { test } from "./journey";
import { threadsOf } from "./thread";

test("Connection news leaves room for the channel and thread titles", {
  tag: "@webkit",
}, async ({ open }) => {
  const ana = await open("Ana");
  const { page } = ana;
  const health = "**/api/v1/health";
  let version = "1.0.0";
  await page.route(health, (route) =>
    version
      ? route.fulfill({ json: { database: "ok", version } })
      : route.abort(),
  );
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.say("Lunch?");
  await page.waitForResponse(health);
  const status = page.locator('main > [role="status"]');
  const title = page.locator(".channel > header h1");
  const top = (item: Locator) =>
    item.evaluate((element) => element.getBoundingClientRect().top);
  const before = await top(title);
  version = "";
  await expect(status).toContainText("Trying again");
  expect(await top(title)).toBe(before);
  version = "1.0.0";
  await expect(status).toBeEmpty();
  expect(await top(title)).toBe(before);

  version = "";
  await expect(status).toContainText("Trying again");
  await page.setViewportSize({ width: 400, height: 900 });
  await page.addStyleTag({ content: "html { font-size: 32px }" });
  async function belowNotice(heading: Locator) {
    const content = status.locator(":scope > *");
    await expect(content).toBeInViewport({ ratio: 1 });
    await expect
      .poll(async () => {
        const bottom = await content.evaluate(
          (element) => element.getBoundingClientRect().bottom,
        );
        return (await top(heading)) - bottom;
      })
      .toBeGreaterThanOrEqual(0);
  }
  expect(
    await status.locator("p").evaluate((p) => p.clientHeight),
  ).toBeGreaterThan(48);
  await belowNotice(page.locator(".channel > header a.narrow"));
  await belowNotice(title);

  const thread = threadsOf(ana);
  await page.setViewportSize({ width: 1280, height: 900 });
  await thread.open("Lunch?");
  await page.setViewportSize({ width: 400, height: 900 });
  const threadTitle = thread.panel.locator("h2.w-panel-title");
  await belowNotice(threadTitle);
  version = "1.0.1";
  await expect(status).toContainText("Workngn was updated.");
  await belowNotice(threadTitle);
  await ana.button("Reload page").click({ trial: true });
  await ana.button("Dismiss").click();
  await expect(status).toBeEmpty();
});
