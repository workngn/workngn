import { expect, type Locator } from "@playwright/test";
import { type Open, startTeam, test } from "./journey";
import type { Person } from "./person";

const pictures = process.env.PICTURES;
const notice = ({ page }: Person) => page.locator('main > [role="status"]');
const isOld = (person: Person) =>
  expect(notice(person)).toContainText(
    /The server can't be reached\. What you see is from .+ and may be old\. This page keeps trying\./,
  );
const side = ({ page }: Person, name: string | RegExp) =>
  page.getByRole("navigation").getByRole("link", { name });
const path = ({ page }: Person) => new URL(page.url()).pathname;

/** Goes to an address as a link in the page does, because a reload would forget everything. */
async function goTo({ page }: Person, address: string) {
  await page.evaluate((to) => {
    history.pushState(null, "", to);
    dispatchEvent(new PopStateEvent("popstate", { state: null }));
  }, address);
}

/** A channel with a project, a ticket with a comment, and a message with a reply. Bo has seen all of it. */
async function startShop(open: Open, hidden: boolean) {
  const { ana, bo } = await startTeam(open, { cable: true });
  const workspace = /\/w\/([^/]+)/.exec(ana.page.url())?.[1];
  const at = `/workspaces/${workspace}`;
  const { members } = await ana.ask("GET", `${at}/members`);
  const bos = members.find((one: { name: string }) => one.name === "Bo").id;
  const shop = await ana.ask("POST", `${at}/channels`, {
    name: "shop",
    private: hidden,
  });
  const inShop = `${at}/channels/${shop.id}`;
  if (hidden) await ana.ask("PUT", `${inShop}/members/${bos}`);
  const say = (text: string, to = "messages") =>
    ana.ask("POST", `${inShop}/${to}`, { id: crypto.randomUUID(), text });
  const first = await say("We raise the prices");
  await say("By how much?", `messages/${first.id}/replies`);
  const project = await ana.ask("POST", `${at}/projects`, {
    id: crypto.randomUUID(),
    name: "Checkout",
    prefix: "PAY",
    homeChannelId: shop.id,
  });
  const ticket = await ana.ask("POST", `${at}/projects/${project.id}/tickets`, {
    id: crypto.randomUUID(),
    title: "Prices with cents",
    description: "Only on the bill",
  });
  await say("Since March", `messages/${ticket.threadId}/replies`);
  const base = `/w/${workspace}`;
  const places = {
    channel: `${base}/c/${shop.id}`,
    thread: `${base}/c/${shop.id}/t/${first.id}`,
    ticket: `${base}/p/${project.id}/t/${ticket.id}`,
    list: `${base}/p/${project.id}`,
    board: `${base}/p/${project.id}/board`,
  };
  const main = bo.page.getByRole("main");
  const shows: Record<keyof typeof places, Locator> = {
    channel: main.getByText("We raise the prices"),
    thread: main.getByText("By how much?"),
    ticket: main.getByText("Only on the bill"),
    list: main.getByRole("link", { name: /Prices with cents/ }),
    board: main.getByText("Prices with cents"),
  };
  await expect(side(bo, "PAY Checkout")).toBeVisible();
  const names = Object.keys(places) as (keyof typeof places)[];
  for (const name of names) {
    await goTo(bo, places[name]);
    await expect(shows[name]).toBeVisible();
    if (name === "ticket")
      await expect(main.getByText("Since March")).toBeVisible();
  }
  return { ana, bo, at, bos, inShop, say, places, shows, names, main };
}

test("without a connection, Bo reads again what he had open, and goes on with the newest", {
  tag: "@webkit",
}, async ({ open }) => {
  const { bo, say, places, shows, names, main } = await startShop(open, false);
  const { page } = bo;
  await side(bo, "All channels").click();
  await bo.loseConnection("now", false);
  for (const name of names) {
    await goTo(bo, places[name]);
    await expect(shows[name]).toBeVisible();
    await isOld(bo);
    if (name === "ticket") {
      await expect(main.getByText("Since March")).toBeVisible();
      if (pictures)
        await page.screenshot({ path: `${pictures}/old-ticket.png` });
    }
    if (name === "board" && pictures)
      await page.screenshot({ path: `${pictures}/old-board.png` });
  }
  // What he never opened isn't there.
  await goTo(bo, places.channel.replace(/[^/]+$/, crypto.randomUUID()));
  await expect(bo.heading("This channel doesn't exist")).toBeVisible();
  await expect(notice(bo)).not.toContainText("may be old");

  await goTo(bo, places.channel);
  await isOld(bo);
  if (pictures) {
    const still = () =>
      page.evaluate(() =>
        Promise.all(document.getAnimations().map((one) => one.finished)),
      );
    await still();
    await page.screenshot({ path: `${pictures}/old-channel.png` });
    await page.setViewportSize({ width: 390, height: 800 });
    await still();
    await page.screenshot({ path: `${pictures}/old-phone.png` });
    await page.setViewportSize({ width: 1280, height: 720 });
  }
  await say("Two percent");
  const kept = main
    .getByRole("listitem")
    .filter({ hasText: "We raise the prices" })
    .getByRole("link")
    .first();
  await kept.focus();
  await bo.getConnectionBack();
  await bo.sees("Two percent");
  await expect(notice(bo)).toBeEmpty();
  await expect(kept).toBeFocused();
});

test("what Bo writes in a channel from memory waits and goes out, and he keeps his place", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  const { page } = bo;
  await ana.saveAll(Array.from({ length: 130 }, (_, n) => `Line ${n + 1}`));
  await bo.sees("Line 130");
  await bo.showAll();
  await side(bo, "All channels").click();
  await bo.loseConnection("now", false);
  await side(bo, /^# general/).click();
  await isOld(bo);
  await bo.say("From the tunnel");
  await expect(page.getByText(/goes out by itself/)).toBeVisible();
  const line = bo.message("Line 20");
  await line.scrollIntoViewIfNeeded();
  const link = line.getByRole("link", { name: "Reply", exact: true });
  await link.focus();
  const top = () => line.evaluate((row) => row.getBoundingClientRect().top);
  const before = await top();
  // Something far up changes while he can't hear of it.
  const [, id] =
    /data-message-id="([^"]+)"/.exec(
      await bo
        .message("Line 10")
        .evaluate((row) => (row.closest("[data-message-id]") ?? row).outerHTML),
    ) ?? [];
  const [, where] = /\/w\/(.+)$/.exec(path(ana)) ?? [];
  await ana.ask(
    "DELETE",
    `/workspaces/${where?.replace("/c/", "/channels/")}/messages/${id}`,
  );
  await bo.getConnectionBack();
  await ana.sees("From the tunnel");
  await expect(notice(bo)).toBeEmpty();
  await bo.doesNotSee("Line 10");
  await expect(link).toBeFocused();
  expect(Math.abs((await top()) - before)).toBeLessThan(40);
});

test("a private channel that Bo lost meanwhile is gone with the first answer, for good", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo, bos, inShop, places, shows, names } = await startShop(
    open,
    true,
  );
  await side(bo, /^# general/).click();
  await expect(bo.heading("# general")).toBeVisible();
  await bo.loseConnection("now", false);
  await ana.ask("DELETE", `${inShop}/members/${bos}`);
  // Nobody can know it yet.
  await goTo(bo, places.ticket);
  await expect(shows.ticket).toBeVisible();
  await isOld(bo);
  await bo.getConnectionBack();
  await expect(shows.ticket).toHaveCount(0);
  await expect(side(bo, /^# shop/)).toHaveCount(0);
  await expect(side(bo, "PAY Checkout")).toHaveCount(0);
  const nothing = async () => {
    for (const name of names) {
      await goTo(bo, places[name]);
      await expect(
        bo.page.getByRole("main").getByRole("heading").first(),
      ).toBeVisible();
      await expect(shows[name]).toHaveCount(0);
      await expect(notice(bo)).not.toContainText("may be old");
    }
  };
  await nothing();
  await bo.loseConnection("now", false);
  await nothing();
});

test("a server that answers with an error isn't a lost connection", async ({
  open,
}) => {
  const { bo, places, shows, main } = await startShop(open, false);
  await side(bo, "All channels").click();
  const messages = "**/channels/*/messages";
  await bo.page.route(messages, (route) =>
    route.fulfill({
      status: 500,
      json: { code: "internal", message: "Something went wrong." },
    }),
  );
  await goTo(bo, places.channel);
  await expect(main.getByRole("alert")).toContainText("Something went wrong.");
  await expect(shows.channel).toHaveCount(0);
  await expect(notice(bo)).not.toContainText("may be old");
});
