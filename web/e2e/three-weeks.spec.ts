import { expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";

const health = "**/api/v1/health";
const code =
  /\/(?:src\/MyWorkPage\.tsx|assets\/MyWorkPage-[^/]+\.js)(?:\?.*)?$/;

async function startApp(page: Page) {
  await page.setViewportSize({ width: 1200, height: 800 });
  await page.addInitScript(() => {
    Object.assign(window, {
      __TAURI_INTERNALS__: {
        invoke: async (request: string) =>
          request === "about" ? { connected: true } : null,
      },
    });
    // Leave My work on the server until Bo asks for it.
    Object.defineProperty(navigator, "connection", {
      value: { saveData: true },
    });
  });
  await page.reload();
}

async function visible(page: Page, show: boolean) {
  await page.evaluate((show) => {
    Object.defineProperty(document, "visibilityState", {
      configurable: true,
      value: show ? "visible" : "hidden",
    });
    document.dispatchEvent(new Event("visibilitychange"));
    if (show) window.dispatchEvent(new Event("focus"));
  }, show);
}

test("Bo opens My work after three weeks asleep and two updates", {
  tag: "@webkit",
}, async ({ open, server }) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  const { page, writeBox } = bo;
  await ana.say("Before the updates");
  await bo.sees("Before the updates");
  const time = bo.message("Before the updates").locator("time");
  const noon = await time.evaluate((element: HTMLTimeElement) =>
    new Date(element.dateTime).setHours(12, 0, 0, 0),
  );
  await page.clock.install({ time: noon });
  let version = "1.0.0";
  await page.route(health, (route) =>
    route.fulfill({ json: { database: "ok", version } }),
  );
  await startApp(page);
  await expect(bo.heading("# general")).toBeVisible();
  async function pollHealth(elapsed = 3100) {
    const check = page.waitForResponse(health);
    await page.clock.fastForward(elapsed);
    const answer = await check;
    expect((await answer.json()).version).toBe(version);
  }
  await pollHealth();
  await expect(time).toHaveText(
    await time.evaluate((element: HTMLTimeElement) =>
      new Date(element.dateTime).toLocaleTimeString(undefined, {
        timeStyle: "short",
      }),
    ),
  );
  const notice = page.getByText("Workngn was updated.", { exact: true });
  await expect(notice).toHaveCount(0);
  const draft = "Still thinking about Friday";
  await writeBox.fill(draft);
  let loads = 0;
  page.on("load", () => {
    loads++;
  });
  let prompts = 0;
  page.on("dialog", async (dialog) => {
    expect(dialog.type()).toBe("beforeunload");
    prompts++;
    await dialog.accept();
  });

  async function week() {
    await pollHealth(7 * 86_400_000);
    await expect(time).toHaveText(
      await time.evaluate((element: HTMLTimeElement) => {
        const at = new Date(element.dateTime);
        return at.toLocaleString(undefined, {
          day: "numeric",
          month: "short",
          year:
            at.getFullYear() === new Date().getFullYear()
              ? undefined
              : "numeric",
          hour: "numeric",
          minute: "2-digit",
        });
      }),
    );
  }

  await visible(page, false);
  await ana.say("After closing");
  await bo.sees("After closing");
  await expect(page.getByRole("link", { name: "# general New" })).toBeVisible();
  for (const number of [1, 2]) {
    await server.kill();
    version = `1.0.${number}`;
    await server.start();
    await week();
    await expect(notice).toHaveCount(1);
    await expect(writeBox).toHaveValue(draft);
  }

  await week();
  await bo.loseConnection("now", false);
  await ana.say("While you were away");
  await ana.hasSentAll();
  await expect(bo.message("While you were away")).toHaveCount(0);
  await bo.getConnectionBack();
  await visible(page, true);
  await expect(bo.message("While you were away")).toBeVisible({
    timeout: 3000,
  });
  await expect(writeBox).toHaveValue(draft);
  await expect(notice).toBeVisible();

  await page.route(code, (route) =>
    route.fulfill({ status: 404, body: "Gone" }),
  );
  const menu = page.getByRole("banner");
  await menu.getByRole("link", { name: "My work" }).click();
  await expect(bo.heading("This page couldn't load")).toBeVisible();
  await expect(bo.button("Reload")).toBeVisible();
  expect(loads).toBe(0);
  expect(prompts).toBe(0);
  await page.unroute(code);
  await Promise.all([page.waitForEvent("load"), bo.button("Reload").click()]);
  await expect(bo.heading("My work")).toBeVisible();
  expect(loads).toBe(1);
  expect(prompts).toBe(1);
  await menu.getByRole("link", { name: /^# general/ }).click();
  await expect(bo.heading("# general")).toBeVisible();
  await expect(writeBox).toHaveValue(draft);
  await pollHealth();
  await expect(notice).toHaveCount(0);
  await expect(bo.button("Reload page")).toHaveCount(0);
});
