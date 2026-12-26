import { expect, type Page } from "@playwright/test";
import { connectComputer, createAgent } from "./agentPages";
import { approve } from "./agentRuns";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import { threadsOf } from "./thread";
import { startProject, title } from "./ticketing";

type InApp = Window & { numbers: number[] };

async function startApp(page: Page) {
  await page.setViewportSize({ width: 1200, height: 800 });
  await page.addInitScript(() => {
    const app = window as unknown as InApp;
    app.numbers = [];
    Object.assign(window, {
      __TAURI_INTERNALS__: {
        async invoke(request: string, values: { count: number }) {
          if (request === "about") return { connected: true };
          if (request === "unread") app.numbers.push(values.count);
          return null;
        },
      },
    });
  });
  await page.reload();
  return () => page.evaluate(() => (window as unknown as InApp).numbers);
}

// Closing the app window leaves its page running.
async function hide(page: Page, hidden: boolean) {
  await page.evaluate((closed) => {
    Object.defineProperties(document, {
      hidden: { configurable: true, value: closed },
      visibilityState: {
        configurable: true,
        value: closed ? "hidden" : "visible",
      },
    });
    document.dispatchEvent(new Event("visibilitychange"));
  }, hidden);
}

test("Bo clears eleven entries and the app icon follows every step", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  test.slow();
  const { ana, bo } = await startTeam(open, { cable: true });
  const { page } = bo;
  const [, , workspace, , channel] = new URL(page.url()).pathname.split("/");
  const base = `/workspaces/${workspace}`;
  const { id: boId } = await bo.ask("GET", "/me");
  const mention = (text: string) => ana.saveAll([`<@person:${boId}> ${text}`]);
  const numbers = await startApp(page);
  await expect(bo.heading("# general")).toBeVisible();
  const inbox = page.getByRole("link", { name: /^Inbox/ });
  const rows = page.getByRole("list", { name: "Your inbox" }).locator("> li");
  const row = (hasText: string) => rows.filter({ hasText });
  const openRows = rows.filter({
    has: page.getByRole("button", { name: /^Mark as done/ }),
  });
  const history: number[] = [];
  async function count(n: number) {
    if (history.at(-1) !== n) history.push(n);
    await expect(inbox).toHaveAccessibleName(
      n ? `Inbox ${n} waiting for you` : "Inbox",
    );
    await expect.poll(numbers).toEqual(history);
  }
  async function list(n: number, pending = 0) {
    await expect(bo.heading("Inbox")).toBeVisible();
    await expect(openRows).toHaveCount(n - pending);
    const show = page.getByRole("button", { name: /^Show \d+ new$/ });
    if (pending) await expect(show).toHaveText(`Show ${pending} new`);
    else await expect(show).toHaveCount(0);
    await count(n);
  }
  async function arrived(n: number) {
    await list(n, 1);
    await bo.button("Show 1 new").click();
    await list(n);
  }

  await count(0);
  const root = crypto.randomUUID();
  const messages = `${base}/channels/${channel}/messages`;
  await bo.ask("POST", messages, { id: root, text: "When do we ship?" });
  const laptop = newRunner();
  laptop.installClaude("pretend");
  laptop.letAgentAsk();
  await connectComputer(bo, laptop);
  await createAgent(bo, "Claude");
  await startProject(bo);
  await approve(laptop);
  await title(bo).fill("Check the orders");
  await bo.button("Create ticket").click();
  await expect(bo.heading("Check the orders")).toBeVisible();
  await page.getByLabel("Assignee").selectOption("Claude");
  await bo.button("Start Claude").click();
  await expect(page.getByRole("main")).toContainText("Needs you", {
    timeout: 30_000,
  });
  await count(1);
  await inbox.click();
  await list(1);
  await expect(rows.getByRole("link", { name: "Open question" })).toBeVisible();

  const { projects } = await ana.ask("GET", `${base}/projects`);
  const tickets = `${base}/projects/${projects[0].id}/tickets`;
  const ticket = await ana.ask("POST", tickets, {
    id: crypto.randomUUID(),
    title: "Check the receipt",
  });
  await ana.ask("PATCH", `${base}/tickets/${ticket.id}`, { assigneeId: boId });
  await arrived(2);
  const receipt = row("Check the receipt");
  await receipt.getByRole("button", { name: /^Mark as done/ }).click();
  await list(1);
  await mention("Packing");
  await list(2, 1);
  await receipt.getByRole("button", { name: /^Take back/ }).click();
  await list(3, 1);
  await bo.button("Show 1 new").click();
  await list(3);
  await expect(receipt).toBeVisible();

  const talk = await ana.ask("POST", `${base}/direct-messages`, {
    people: [boId],
  });
  await ana.ask("POST", `${base}/channels/${talk.id}/messages`, {
    id: crypto.randomUUID(),
    text: "Private note",
  });
  await arrived(4);
  await ana.ask("POST", `${messages}/${root}/replies`, {
    id: crypto.randomUUID(),
    text: "On Friday",
  });
  await arrived(5);
  await mention("Labels");
  await arrived(6);
  await mention("Address");
  await arrived(7);
  await mention("Delivery");
  await arrived(8);

  const phone = await open("Bo", { phone: true });
  await phone.signIn("some other random words");
  await phone.page.getByText("Channel settings").click();
  const choice = phone.page.getByLabel("Notifications", { exact: true });
  const general = page.getByRole("link", { name: /^# general/ });
  await choice.selectOption("Muted");
  await expect(general).toHaveAccessibleName(/Muted/);
  await list(8);
  await ana.saveAll(["<@channel> Everyone", "Ordinary message"]);
  await list(8);

  await hide(page, true);
  await mention("While closed");
  await list(9, 1);
  await hide(page, false);
  await arrived(9);
  await expect(row("While closed")).toBeVisible();
  await expect(row("Everyone")).toHaveCount(0);

  await page.clock.install();
  await bo.loseConnection("now", true);
  await mention("While disconnected");
  await page.clock.fastForward(120_000);
  expect(await numbers()).toEqual(history);
  await bo.getConnectionBack();
  await arrived(10);
  await expect(row("While disconnected")).toBeVisible();

  await choice.selectOption("All messages");
  await expect(general).toHaveAccessibleName(/All messages/);
  await list(10);
  await openMenu(phone.page);
  await phone.page.getByRole("link", { name: /^Inbox/ }).click();
  await expect(phone.heading("Inbox")).toBeVisible();
  await ana.saveAll(["Ordinary delivery update"]);
  await arrived(11);
  await expect(row("Ordinary delivery update")).toBeVisible();

  // The phone removes the middle row. The next older one gets the keyboard.
  await row("Address").getByRole("link").focus();
  await expect(row("Address").getByRole("link")).toBeFocused();
  await phone.page
    .getByRole("button", { name: /^Mark as done.*Address/ })
    .click();
  await list(10);
  await expect(row("Address")).toHaveCount(0);
  await expect(row("Labels")).toBeFocused();

  await row("Private note").getByRole("link").click();
  await bo.sees("Private note");
  await count(9);
  await inbox.click();
  await list(9);
  await expect(row("Private note")).toHaveCount(0);

  // The channel and the thread each clear one row.
  await row("Ordinary delivery update").getByRole("link").click();
  await expect(bo.heading("# general")).toBeVisible();
  await bo.sees("Ordinary delivery update");
  await count(8);
  await inbox.click();
  await list(8);
  await row("On Friday").getByRole("link").click();
  const thread = threadsOf(bo);
  await expect(thread.inThread("On Friday")).toBeVisible();
  await count(7);
  await thread.reply("Friday works");
  await expect(thread.inThread("Friday works")).toBeVisible();
  await bo.hasSentAll();
  await count(7);
  await inbox.click();
  await list(7);
  await expect(row("On Friday")).toHaveCount(0);
  await bo.button("Mark all as done").click();
  await expect(bo.button("Undo")).toBeVisible();
  await list(0);
  await expect(rows.getByRole("button", { name: /^Take back/ })).toHaveCount(7);
  await general.click();
  await expect(bo.heading("# general")).toBeVisible();
  await inbox.click();
  await expect(bo.heading("Nothing waits for you")).toBeVisible();
  await list(0);
});
