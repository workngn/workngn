import { expect, test } from "@playwright/test";

test("the app shows network advice even during a run", async ({ page }) => {
  const advice =
    "Ask your network administrator to allow WebSocket connections.";
  await page.addInitScript((text) => {
    Object.assign(window, {
      __TAURI_INTERNALS__: {
        invoke: async () => ({
          page: "computer",
          computer: { state: "offline", text, work: ["APP-1"] },
        }),
      },
    });
  }, advice);
  await page.route("https://example.com/**", (route) => {
    const file = new URL(route.request().url()).pathname;
    if (["/index.html", "/own.js", "/own.css"].includes(file))
      return route.fulfill({ path: `../desktop/pages${file}` });
    return route.fulfill({ body: "" });
  });
  await page.goto("https://example.com/index.html");
  const status = page.locator("#c-text");
  await expect(status).toBeVisible();
  await expect(status).toContainText("APP-1");
  await expect(status).toContainText(advice);
  const heading = page.locator("#c-state");
  await expect(heading).toHaveText("No connection to the server");
  await page.evaluate(() => {
    const app = window as unknown as { show: (view: unknown) => void };
    app.show({ page: "computer", computer: { state: "online", work: [] } });
  });
  await expect(status).not.toContainText(advice);
  await expect(heading).toHaveText("This computer is online");
  await page.evaluate(() => {
    const app = window as unknown as { show: (view: unknown) => void };
    app.show({ page: "computer", computer: { state: "waiting", work: [] } });
  });
  await expect(heading).toHaveText("Waiting for the other runner");
  await expect(status).toContainText("The app keeps trying.");
});
