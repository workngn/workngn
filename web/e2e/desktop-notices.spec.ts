import { expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";
import { signOut } from "./signing";

type Call = {
  request: string;
  values: { count?: number; page?: string };
};
type InApp = Window & {
  calls: Call[];
  most: number;
  browser: number;
  release: () => void;
};

/**
 * Pretends that the page runs inside the desktop app, and writes down what it asks for. Nothing
 * reaches the computer. "most" counts how many numbers were on their way at once.
 */
async function startApp(page: Page) {
  await page.addInitScript(() => {
    const own = window as unknown as InApp;
    own.calls = [];
    own.most = 0;
    own.browser = 0;
    let waiting = 0;
    const second = new Promise<void>((done) => {
      own.release = done;
    });
    Object.assign(window, {
      __TAURI_INTERNALS__: {
        invoke: async (request: string, values: Call["values"]) => {
          if (request === "about") return { connected: true };
          own.calls.push({ request, values });
          if (request !== "unread") return null;
          own.most = Math.max(own.most, ++waiting);
          if (values.count === 2) await second;
          waiting--;
          return null;
        },
      },
      Notification: class {
        static permission = "granted";
        constructor() {
          own.browser++;
        }
        close() {}
      },
    });
  });
  await page.reload();
  const calls = () => page.evaluate(() => (window as unknown as InApp).calls);
  return {
    told: async () =>
      (await calls())
        .filter(({ request }) => request === "notify")
        .map(({ values }) => values),
    numbers: async () =>
      (await calls())
        .filter(({ request }) => request === "unread")
        .map(({ values }) => values.count),
    counts: () =>
      page.evaluate(() => {
        const { most, browser } = window as unknown as InApp;
        return { most, browser };
      }),
  };
}

test("inside the app, Bo gets notifications and the icon's number from the page", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  const link = (name: string | RegExp) =>
    page.getByRole("navigation").getByRole("link", { name });
  await link("All channels").click();
  const app = await startApp(page);
  await expect.poll(app.numbers).toEqual([0]);

  // Ana's private channel, with Bo in it.
  await ana.page.getByRole("link", { name: "All channels" }).click();
  await ana.button("Create channel").click();
  await ana.page.getByLabel("Name").fill("plans");
  await ana.page
    .getByLabel("Who can see it")
    .selectOption("Only you and people who are added");
  await ana.button("Create channel").click();
  await ana.page.getByRole("link", { name: "Show people" }).click();
  await ana.page
    .getByLabel("Add someone from the workspace")
    .selectOption("Bo");
  await ana.button("Add person").click();
  await expect(link(/^# plans/)).toBeVisible();
  const write = async (channel: string, text: string) => {
    const box = ana.page.getByRole("textbox", { name: `Message #${channel}` });
    await box.fill(text);
    await box.press("Enter");
    if (text.includes("<@channel>")) await ana.button("Tell everyone").click();
    await ana.sees(text.replace("<@channel>", "@channel"));
  };
  await write("plans", "<@channel> Secret");
  await expect.poll(app.told).toHaveLength(1);
  expect(await app.told()).toEqual([
    {
      title: "Ana mentioned you in #plans",
      text: "@channel Secret",
      page: expect.stringMatching(/^\/w\/[^/]+\/c\/[^/]+\/t\/[^/]+$/),
    },
  ]);
  await expect.poll(app.numbers).toEqual([0, 1]);

  // A click: the app changes the address, and the page follows without loading again.
  const [first] = await app.told();
  await page.evaluate((address) => {
    history.pushState(null, "", address);
    dispatchEvent(new PopStateEvent("popstate"));
  }, String(first?.page));
  await expect(
    page.getByRole("complementary").getByText("@channel Secret"),
  ).toBeVisible();
  expect(await app.numbers()).toEqual([0, 1]); // a mention waits until it is done

  // Whoever loses a channel loses its notifications too. The others count again afterwards.
  await link("All channels").click();
  await write("plans", "<@channel> More");
  await expect.poll(app.told).toHaveLength(2);
  await expect.poll(app.numbers).toEqual([0, 1, 2]);
  await ana.page.getByRole("link", { name: "# general" }).click();
  await write("general", "<@channel> For all");
  await expect.poll(app.told).toHaveLength(3);
  // The third notice came while the second count was still on its way.
  await page.evaluate(() => (window as unknown as InApp).release());
  await expect.poll(app.numbers).toEqual([0, 1, 2, 3]);
  await ana.page.getByRole("link", { name: /^# plans/ }).click();
  await ana.page.getByRole("link", { name: "Show people" }).click();
  await ana.button("Remove Bo").click();
  await ana.button("Remove Bo").click(); // the question
  await expect(link(/^# plans/)).toHaveCount(0);
  // The 0 can come after the count of the general mention and the removal.
  await expect.poll(async () => (await app.numbers()).slice(4)).toContain(0);
  await expect.poll(async () => (await app.numbers()).at(-1)).toBe(2);
  expect(await app.told()).toHaveLength(3); // the removal is only in the inbox
  await link(/^Inbox/).click();
  await bo
    .button(
      "Mark as done: You were removed from #plans. Anyone in the channel can add you again.",
    )
    .click();
  await expect.poll(async () => (await app.numbers()).at(-1)).toBe(1);

  await link(/^Inbox/).click();
  await page.getByRole("link", { name: "Notification settings" }).click();
  await expect(bo.heading("In this app")).toBeVisible();
  await expect(bo.button("Allow notifications")).toHaveCount(0);

  await signOut(page);
  await expect.poll(async () => (await app.numbers()).at(-1)).toBe(0);
  expect(await app.counts()).toEqual({ most: 1, browser: 0 });
});
