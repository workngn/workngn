import { expect, type Page, type WebSocketRoute } from "@playwright/test";
import { startTeam, test } from "./journey";

const messages = /\/channels\/[^/]+\/messages$/;

async function controlUpdates(page: Page) {
  let socket: WebSocketRoute | undefined;
  let number = 0;
  function send(kind: string, message?: unknown) {
    socket?.send(
      JSON.stringify({
        kind,
        number: ++number,
        channelId: new URL(page.url()).pathname.split("/").at(-1),
        message,
      }),
    );
  }
  await page.routeWebSocket(/\/live/, (connection) => {
    socket = connection;
    send("ready");
  });
  const history = page.waitForResponse(messages);
  await page.reload();
  await history;
  await expect.poll(() => number).toBeGreaterThan(0);
  return send;
}

test("a live message without its time arrives through channel history", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const send = await controlUpdates(ana.page);
  const saved = bo.page.waitForResponse(
    (response) =>
      messages.test(response.url()) && response.request().method() === "POST",
  );
  await bo.say("See you soon");
  const message = await (await saved).json();
  send("message_sent", { ...message, sentAt: undefined });
  await expect(ana.message("See you soon")).toBeVisible();
  await expect(ana.button("Reload page")).toHaveCount(0);
});

test("a failed recovery explains the update and reloading keeps the draft", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  let version = "1";
  const health = "**/api/v1/health";
  await page.route(health, (route) =>
    route.fulfill({ json: { database: "ok", version } }),
  );
  const send = await controlUpdates(page);
  await page.waitForResponse(health);
  version = "2";
  await ana.button("Dismiss").click();
  await page.setViewportSize({ width: 360, height: 740 });
  await ana.writeBox.fill("Still thinking");
  await page.route(messages, (route) =>
    route.fulfill({ json: { messages: [{}], earlier: false } }),
  );
  send("message_sent", { id: "new" });
  const notice = page
    .getByRole("status")
    .filter({ hasText: "Workngn was updated." });
  await expect(notice).toContainText("Messages may be missing.");
  await expect(ana.writeBox).toHaveValue("Still thinking");
  await page.unroute(messages);
  page.once("dialog", (dialog) => dialog.accept());
  await Promise.all([
    page.waitForEvent("load"),
    ana.button("Reload page").press("Enter"),
  ]);
  await expect(ana.writeBox).toHaveValue("Still thinking");
});

test("an unreadable send confirmation checks history without posting again", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await controlUpdates(page);
  let posts = 0;
  let reads = 0;
  await page.route(messages, async (route) => {
    if (route.request().method() === "GET") {
      reads++;
      return route.continue();
    }
    posts++;
    const response = await route.fetch();
    await route.fulfill({
      response,
      json: { ...(await response.json()), sentAt: undefined },
    });
  });
  await ana.say("Just once");
  await expect.poll(() => reads).toBeGreaterThan(0);
  await expect(ana.message("Just once")).toBeVisible();
  await expect(ana.button("Try again")).toHaveCount(0);
  expect(posts).toBe(1);
});

test("the warning stays with the old channel list until a good answer", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const send = await controlUpdates(page);
  const channels = /\/channels$/;
  await page.route(channels, (route) =>
    route.fulfill({ json: { channels: [{}] } }),
  );
  send("channels_changed");
  const warning = page.getByText(/A list could not be refreshed/);
  await expect(warning).toBeVisible();
  await expect(ana.heading("# general")).toBeVisible();
  await page.unroute(channels);
  send("channels_changed");
  await expect(warning).toHaveCount(0);
});

test("a missing picture leaves the welcome page usable without a gap", async ({
  open,
}) => {
  const ana = await open("Ana");
  const { page } = ana;
  const picture = /desk-by-window[^/]*\.webp$/;
  await page.route(picture, (route) => route.fulfill({ status: 404 }));
  const missing = page.waitForResponse(picture);
  await ana.signUp();
  expect((await missing).status()).toBe(404);
  await expect(page.locator("main img.w-scene")).toHaveCount(0);
  await expect(ana.button("Create workspace")).toBeVisible();
});

test("a message goes out again by itself, and once, when the database restarts after saving", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await controlUpdates(ana.page);
  const text = "Meet at the station";
  const notice = "The server can't reach its database. Try again in a moment.";
  const ids: string[] = [];
  let back = () => {};
  const isBack = new Promise<void>((resolve) => {
    back = resolve;
  });
  await ana.page.route(messages, async (route) => {
    if (route.request().method() !== "POST") return route.continue();
    ids.push(route.request().postDataJSON().id);
    if (ids.length > 1) {
      await isBack;
      return route.continue();
    }
    const saved = await route.fetch();
    expect(saved.status()).toBe(201);
    await route.fulfill({
      status: 503,
      json: { code: "server_error", message: notice },
    });
  });
  await ana.say(text);
  await expect.poll(() => ids.length).toBe(2);
  await expect(bo.message(text)).toHaveCount(1);
  back();
  await ana.hasSentAll();
  expect(ids).toHaveLength(2);
  expect(ids[1]).toBe(ids[0]);
  await ana.page.reload();
  await expect(ana.message(text)).toHaveCount(1);
  await expect(bo.message(text)).toHaveCount(1);
});
