import { expect, type Locator } from "@playwright/test";
import { agentTeam, work } from "./agentRuns";
import { type Open, startTeam, test } from "./journey";
import { accountButton } from "./menu";
import type { Person } from "./person";
import { title } from "./ticketing";

const pictures = process.env.PICTURES;
const notice = ({ page }: Person) => page.locator('main > [role="status"]');
const isOld = (person: Person) =>
  expect(notice(person)).toContainText(
    /The server can't be reached\. What you see is from .+ and may be old\. This page keeps trying\./,
  );
const side = ({ page }: Person, name: string | RegExp) =>
  page.getByRole("navigation").getByRole("link", { name });
const path = ({ page }: Person) => new URL(page.url()).pathname;

/** For pictures: until nothing moves any more. */
const still = ({ page }: Person) =>
  page.evaluate(() =>
    Promise.all(document.getAnimations().map((one) => one.finished)),
  );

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
  await pretendRun(bo);
  const names = Object.keys(places) as (keyof typeof places)[];
  for (const name of names) {
    await goTo(bo, places[name]);
    await expect(shows[name]).toBeVisible();
    if (name === "ticket") {
      await expect(main.getByText("Since March")).toBeVisible();
      await expect(work(bo)).toContainText("Ana stopped it.");
    }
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
    await still(bo);
    await page.screenshot({ path: `${pictures}/old-channel.png` });
    await page.setViewportSize({ width: 390, height: 800 });
    await still(bo);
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

test("without a connection, Bo reads what an agent did, but not as if it still worked", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(open, laptop, true, { cable: true });
  await laptop.run();
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  const slow = { timeout: 30_000 }; // the copy for an agent takes a while
  await expect(work(ana)).toContainText("It works on this ticket now.", slow);
  const ticket = path(ana);
  const leave = async () => {
    await side(bo, "All channels").click();
    await expect(work(bo)).toHaveCount(0);
  };
  await goTo(bo, ticket);
  await expect(work(bo)).toContainText("It works on this ticket now.");

  await leave();
  await bo.loseConnection("now", false);
  await goTo(bo, ticket);
  await isOld(bo);
  await expect(work(bo)).toContainText("There may be newer runs.");
  await expect(work(bo)).toContainText("Unknown");
  await expect(work(bo)).toContainText("It was working on this ticket.");
  await expect(work(bo)).not.toContainText("Working");
  await expect(work(bo).getByRole("alert")).toHaveCount(0);
  if (pictures) {
    await still(bo);
    await bo.page.screenshot({ path: `${pictures}/old-run-working.png` });
  }
  // Nobody is asked whether to stop a run that may be over.
  await bo.page.getByLabel("Status").selectOption("Backlog");
  await expect(
    bo.page
      .getByText("The server can't be reached. Try again in a moment.")
      .first(),
  ).toBeVisible();
  await expect(bo.button("Stop Claude")).toHaveCount(0);

  laptop.letAgentFinish();
  await expect(work(ana)).toContainText("Finished", slow);
  await expect(work(bo)).toContainText("Unknown"); // he can't know it yet
  await bo.getConnectionBack();
  await expect(work(bo)).toContainText("Finished");
  await expect(work(bo)).not.toContainText("There may be newer runs.");
  await expect(notice(bo)).toBeEmpty();

  await leave();
  await bo.loseConnection("now", false);
  await goTo(bo, ticket);
  await isOld(bo);
  await expect(work(bo)).toContainText("There may be newer runs.");
  await expect(work(bo)).toContainText("It says that it has finished.");
  await expect(work(bo).getByRole("alert")).toHaveCount(0);
  if (pictures) {
    await still(bo);
    await bo.page.screenshot({ path: `${pictures}/old-run.png` });
    await bo.page.setViewportSize({ width: 390, height: 800 });
    await expect(accountButton(bo.page)).not.toBeInViewport();
    await work(bo).evaluate((part) => part.scrollIntoView());
    await still(bo);
    await bo.page.screenshot({ path: `${pictures}/old-run-narrow.png` });
  }
});

/** Bo's page gets a finished run of the ticket, as long as the server shows him the ticket. */
const pretendRun = ({ page }: Person) =>
  page.route(/\/tickets\/[^/]+\/runs$/, async (route) => {
    const answer = await route.fetch().catch(() => undefined);
    if (!answer) return route.abort().catch(() => {});
    if (!answer.ok()) return route.fulfill({ response: answer });
    const at = new Date().toISOString();
    const run = {
      id: crypto.randomUUID(),
      number: 1,
      agent: { id: crypto.randomUUID(), name: "Claude" },
      starter: { id: crypto.randomUUID(), name: "Ana" },
      state: "stopped",
      reason: "person",
      detail: "",
      stoppedBy: "Ana",
      createdAt: at,
      endedAt: at,
    };
    return route.fulfill({ json: { runs: [run] } });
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
  await expect(work(bo)).toContainText("Ana stopped it.");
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
      await expect(work(bo)).toHaveCount(0);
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
  await bo.page.route(/\/tickets\/[^/]+\/runs$/, (route) =>
    route.fulfill({
      status: 500,
      json: { code: "internal", message: "Something went wrong." },
    }),
  );
  await goTo(bo, places.ticket);
  await expect(shows.ticket).toBeVisible();
  await expect(main.getByText("Runs can't be shown")).toBeVisible();
  await expect(work(bo)).toHaveCount(0);
});

test("an open ticket keeps an answer and catches up when an agent finishes offline", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(
    (name) => open(name, { cable: name === "Ana" }),
    laptop,
  );
  laptop.letAgentAsk();
  await laptop.run();
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  const runs = work(ana);
  const slow = { timeout: 30_000 };
  await expect(runs).toContainText("Needs you", slow);
  await runs.getByRole("radio", { name: "Another answer" }).check();
  const answer = runs.getByRole("textbox");
  await answer.fill("Keep the newest");
  await ana.loseConnection("now", false);
  await expect(runs).toContainText("It was waiting for an answer.");
  await expect(answer).toHaveValue("Keep the newest");
  await ana.getConnectionBack();
  await expect(runs).not.toContainText("There may be newer runs.");
  await expect(answer).toHaveValue("Keep the newest");
  await ana.button("Answer Claude").click();

  await expect(runs).toContainText("It works on this ticket now.", slow);
  await goTo(bo, path(ana));
  await expect(work(bo)).toContainText("It works on this ticket now.");
  const duration = /for (less than )?\d+ (min|h)/;
  await expect(runs).toContainText(duration);
  await ana.loseConnection("now", false);
  await expect(runs).toContainText(/As it was at the last contact, .+\./);
  await expect(runs.getByText("Unknown", { exact: true })).toBeVisible();
  await expect(runs).toContainText("It was working on this ticket.");
  await expect(runs).not.toContainText(
    /Working|It works on this ticket now|it works now/,
  );
  await expect(runs).not.toContainText(duration);
  laptop.letAgentFinish();
  await expect(work(bo)).toContainText("Finished", slow);
  await expect(runs).toContainText("Unknown");
  await ana.getConnectionBack();
  await expect(runs).toContainText("Finished");
  await expect(runs).not.toContainText("There may be newer runs.");
});
