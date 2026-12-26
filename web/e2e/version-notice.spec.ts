import { expect } from "@playwright/test";
import { test } from "./journey";
import { leaveOut } from "./keys";

test("Ana can keep writing after an update and choose when to reload", {
  tag: "@webkit",
}, async ({ open }) => {
  leaveOut(
    "firefox",
    "after a no, it ignores every reload that a page asks for",
  );
  const ana = await open("Ana");
  const { page } = ana;
  let version = "1.0.0";
  const health = "**/api/v1/health";
  await page.route(health, (route) =>
    route.fulfill({ json: { database: "ok", version } }),
  );
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.writeBox.fill("Half a thought");
  const notice = page
    .getByRole("status")
    .filter({ hasText: "Workngn was updated." });
  await page.waitForResponse(health);
  await expect(notice).toHaveCount(0);

  version = "1.0.1";
  await expect(notice).toBeVisible();
  await expect(ana.writeBox).toBeFocused();
  await ana.button("Dismiss").press("Enter");
  await expect(notice).toHaveCount(0);
  await page.waitForResponse(health);
  await expect(notice).toHaveCount(0);

  await page.setViewportSize({ width: 360, height: 740 });
  version = "1.0.2";
  await expect(notice).toBeVisible();
  const reload = ana.button("Reload page");
  await expect(reload).toBeInViewport();
  let asked = false;
  page.once("dialog", async (dialog) => {
    asked = dialog.type() === "beforeunload";
    await dialog.dismiss();
  });
  await reload.press("Enter");
  await expect.poll(() => asked).toBe(true);
  await expect(ana.writeBox).toHaveValue("Half a thought");
  await ana.writeBox.fill("");
  await Promise.all([page.waitForEvent("load"), reload.press("Enter")]);
  await expect(ana.writeBox).toBeVisible();
  await page.waitForResponse(health);
  await expect(notice).toHaveCount(0);
});

test("a request the server no longer knows offers a reload", async ({
  open,
  server,
}) => {
  const ana = await open("Ana");
  const { page } = ana;
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await expect(ana.writeBox).toBeVisible();
  await ana.writeBox.fill("Still working");
  await server.kill();
  await server.start();
  await expect(ana.writeBox).toHaveValue("Still working");
  const messages = /\/channels\/[^/]+\/messages$/;
  await page.route(messages, (route) => {
    if (route.request().method() !== "POST") return route.continue();
    return route.continue({ url: new URL("/api/v1/retired", page.url()).href });
  });
  await ana.writeBox.press("Enter");
  const reload = ana.button("Reload page");
  await expect(page.getByText(/This page is out of date\./)).toBeVisible();
  await expect(reload).toBeInViewport();
  await page.setViewportSize({ width: 360, height: 740 });
  await expect(reload).toBeInViewport();
  await page.unroute(messages);
  page.once("dialog", (dialog) => dialog.accept());
  await Promise.all([page.waitForEvent("load"), reload.press("Enter")]);
  await expect(ana.writeBox).toBeVisible();
  await expect(reload).toHaveCount(0);
});
