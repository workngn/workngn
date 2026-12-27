import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";

type Notice = { title: string; text: string; page: string };
type Desktop = Window & { asked: Notice[]; shown: Notice[]; count: number };

test("the sixth mention leads Bo to the inbox after the desktop limit", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  await page.clock.install();
  await page.addInitScript(() => {
    const app = window as unknown as Desktop;
    app.asked = [];
    app.shown = [];
    Object.assign(window, {
      __TAURI_INTERNALS__: {
        async invoke(request: string, values: Notice & { count: number }) {
          if (request === "about") return { connected: true };
          if (request === "unread") app.count = values.count;
          if (request === "notify") {
            app.asked.push(values);
            if (app.asked.length === 6)
              throw "Too many notifications. Wait a minute.";
            app.shown.push(values);
          }
        },
      },
    });
  });
  let heard = 0;
  page.on("websocket", (socket) => socket.on("framereceived", () => heard++));
  await page.reload();
  await page.getByRole("link", { name: "All channels" }).click();
  await expect(bo.heading("All channels")).toBeVisible();
  const state = () =>
    page.evaluate(() => {
      const { asked, shown, count } = window as unknown as Desktop;
      return { asked: asked.length, shown, count };
    });
  await expect.poll(async () => (await state()).count).toBe(0);
  for (let i = 1; i <= 6; i++) {
    await ana.say(`<@channel> Question ${i}`);
    await expect.poll(async () => (await state()).asked).toBe(i);
  }
  expect((await state()).shown).toHaveLength(5);
  await expect.poll(async () => (await state()).count).toBe(6);
  // After a silent minute, the page would connect again. So it hears something halfway.
  await page.clock.fastForward(31_000);
  const before = heard;
  await ana.say("It can wait until tomorrow");
  await expect.poll(() => heard).toBeGreaterThan(before);
  await page.clock.fastForward(31_000);
  await expect.poll(async () => (await state()).shown).toHaveLength(6);
  const { shown, count } = await state();
  expect(count).toBe(6);
  const summary = shown[5];
  expect(summary).toEqual({
    title: "1 new thing in your inbox",
    text: "",
    page: expect.stringMatching(/^\/w\/[^/]+\/inbox$/),
  });
  await page.evaluate((path) => {
    history.pushState(null, "", path);
    dispatchEvent(new PopStateEvent("popstate"));
  }, String(summary?.page));
  await expect(bo.heading("Inbox")).toBeVisible();
});
