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

test("the computer shows preparation and its last failure as plain text", async ({
  page,
}) => {
  await page.addInitScript(() => {
    Object.assign(window, {
      __TAURI_INTERNALS__: {
        invoke: async () => ({
          page: "computer",
          computer: { state: "online", preparing: true, work: ["APP-1"] },
        }),
      },
    });
  });
  await page.route("https://example.com/**", (route) => {
    const file = new URL(route.request().url()).pathname;
    if (["/index.html", "/own.js", "/own.css"].includes(file))
      return route.fulfill({ path: `../desktop/pages${file}` });
    return route.fulfill({ body: "" });
  });
  await page.goto("https://example.com/index.html");
  const status = page.locator("#c-text");
  await expect(status).toHaveText("Preparing the project for APP-1.");
  const failure = page.locator("#c-failure");
  await expect(failure).toBeHidden();
  const message =
    "Couldn't prepare APP-1-1. The command was:\nmake install\nThe prepare command ended with the error 3.\nLast lines:\n    <b>registry unavailable</b>";
  await page.evaluate((text) => {
    const app = window as unknown as { show: (view: unknown) => void };
    app.show({
      page: "computer",
      computer: { state: "online", work: [], preparation_failure: text },
    });
  }, message);
  await expect(failure).toBeVisible();
  await expect(failure).toHaveText(message);
  await expect(failure.locator("b")).toHaveCount(0);
  await expect(status).not.toContainText("APP-1");
});
