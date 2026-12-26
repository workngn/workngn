import { expect } from "@playwright/test";
import { choose, text } from "./choosing";
import { startTeam, test } from "./journey";

test("a proxy refusal explains the upload limit", async ({ open }) => {
  const { ana } = await startTeam(open);
  await ana.page.route("**/files", (route) =>
    route.fulfill({
      status: 413,
      contentType: "text/html",
      body: "<h1>Request Entity Too Large</h1>",
    }),
  );
  await choose(ana, [text("report.txt")]);
  const files = ana.page.getByRole("list", { name: "Files of this message" });
  await expect(files).toContainText("allow uploads of up to 25 MB");
  await expect(files).not.toContainText("Request Entity Too Large");
});

test("a proxy page while starting gives way to the workspace", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  for (const path of ["**/api/v1/me", "**/api/v1/workspaces/*/channels"]) {
    await page.route(path, (route) =>
      route.fulfill({ contentType: "text/html", body: "<h1>Maintenance</h1>" }),
    );
    await page.reload();
    await expect(page.getByRole("alert")).toContainText(
      "server may still be starting",
    );
    await expect(page.locator("body")).not.toContainText("Maintenance");
    await page.unroute(path);
    await ana.button("Try again").click();
    await expect(ana.heading("# general")).toBeVisible();
  }
});

test("a proxy blocking live updates leaves a warning and pauses between attempts", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  let attempts = 0;
  await page.routeWebSocket(/\/live/, (socket) => {
    attempts++;
    return socket.close();
  });
  await page.reload();
  await expect(page.locator('main > [role="status"]')).toContainText(
    "let WebSocket connections through",
    { timeout: 16_000 },
  );
  expect(attempts).toBeGreaterThan(1);
  expect(attempts).toBeLessThan(12);
});
