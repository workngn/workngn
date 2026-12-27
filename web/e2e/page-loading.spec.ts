import { expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";

const code =
  /\/(?:src\/MyWorkPage\.tsx|assets\/MyWorkPage-[^/]+\.js)(?:\?.*)?$/;

async function saveData(page: Page) {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "connection", {
      value: { saveData: true },
    });
  });
  await page.reload();
  return page.getByRole("banner");
}

test("a slow page leaves the menu usable and announces the wait", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const menu = await saveData(page);
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(code, async (route) => {
    await hold;
    await route.continue();
  });
  try {
    await menu.getByRole("link", { name: "My work" }).press("Enter");
    await expect(
      page
        .getByRole("main")
        .getByRole("status")
        .filter({ hasText: "Loading page…" }),
    ).toBeVisible();
    await menu.getByRole("link", { name: "# general" }).press("Enter");
    await expect(ana.heading("# general")).toBeFocused();
  } finally {
    release();
  }
  await menu.getByRole("link", { name: "My work" }).press("Enter");
  await expect(ana.heading("My work")).toBeFocused();
  await expect(page).toHaveTitle(/My work.*Workngn/);
});

test("Try again fetches the missing page when the line comes back", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const menu = await saveData(page);
  await page.route(code, (route) => route.abort("internetdisconnected"));
  await menu.getByRole("link", { name: "My work" }).click();
  await expect(ana.button("Try again")).toBeVisible();
  await page.unroute(code);
  await ana.button("Try again").press("Enter");
  await expect(ana.heading("My work")).toBeFocused();
});

test("reloading after an update keeps what was typed in a channel", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const menu = await saveData(page);
  await ana.writeBox.fill("Still thinking");
  await page.route(code, (route) =>
    route.fulfill({ status: 404, body: "Gone" }),
  );
  await menu.getByRole("link", { name: "My work" }).click();
  await expect(ana.heading("This page couldn't load")).toBeVisible();
  await page.unroute(code);
  page.once("dialog", (dialog) => dialog.accept());
  await Promise.all([page.waitForEvent("load"), ana.button("Reload").click()]);
  await expect(ana.heading("My work")).toBeVisible();
  await menu.getByRole("link", { name: "# general" }).click();
  await expect(ana.writeBox).toHaveValue("Still thinking");
});

test("idle time loads other pages unless data saving is on", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const agent =
    /\/(?:src\/AgentForm\.tsx|assets\/AgentForm-[^/]+\.js)(?:\?.*)?$/;
  let requests = 0;
  page.on("request", (request) => {
    if (agent.test(request.url())) requests++;
  });
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "connection", {
      value: { saveData: location.hash === "#save" },
    });
    window.requestIdleCallback = (callback) =>
      window.setTimeout(
        () => callback({ didTimeout: false, timeRemaining: () => 20 }),
        1,
      );
    window.cancelIdleCallback = window.clearTimeout;
  });
  await page.evaluate(() => {
    location.hash = "save";
  });
  await page.reload();
  await expect(ana.writeBox).toBeVisible();
  expect(requests).toBe(0);
  await page.evaluate(() => {
    location.hash = "";
  });
  await page.reload();
  await expect.poll(() => requests).toBe(1);
});

test("a browser that can't say when it's idle loads other pages too", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.addInitScript(() => {
    Reflect.deleteProperty(window, "requestIdleCallback");
    Reflect.deleteProperty(window, "cancelIdleCallback");
  });
  const ahead = page.waitForRequest(code, { timeout: 20_000 });
  await page.reload();
  await ahead;
});
