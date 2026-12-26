import { expect } from "@playwright/test";
import { link, openAgents } from "./agentPages";
import { agentTeam, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { main, openProject, startProject, title, ways } from "./ticketing";

const list = (person: Person, name: string) =>
  person.page.getByRole("region", { name, exact: true });
const blocked = (person: Person) =>
  main(person).getByText("Blocked", { exact: true });

async function create(ana: Person, text: string) {
  await openProject(ana);
  await title(ana).fill(text);
  await ana.button("Create ticket").click();
  await expect(ana.heading(text)).toBeVisible();
}

/** Finds a ticket for a link of this kind. */
async function find(person: Person, kind: string, words: string) {
  await person.button("Link a ticket").click();
  await person.page.getByLabel("This ticket").selectOption(kind);
  await person.page.getByLabel("Which ticket").fill(words);
  await person.button("Find").click();
}

test("Ana says what blocks a ticket, and Bo sees when it can go on", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await create(ana, "Paying fails");
  await create(ana, "New card reader");
  await openProject(bo);
  const row = main(bo).getByRole("listitem").filter({ hasText: "New card" });
  await expect(row).toBeVisible();

  await find(ana, "is blocked by", "PAY-1");
  await ana.button("Link Paying fails").click();
  await expect(
    list(ana, "Blocked by").getByRole("link", { name: "PAY-1 Paying fails" }),
  ).toBeVisible();
  await expect(row).toContainText("Blocked");
  await bo.page.getByRole("link", { name: "Board", exact: true }).click();
  await expect(
    bo.page.locator("[data-ticket]", { hasText: "New card reader" }),
  ).toContainText("Blocked");

  // The other way round, they would wait for each other.
  await list(ana, "Blocked by").getByRole("link").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await expect(list(ana, "Blocks")).toContainText("New card reader");
  await find(ana, "is blocked by", "reader");
  await ana.button("Link New card reader").click();
  await expect(main(ana)).toContainText("would wait for each other");

  // Once it's done, the other one can go on.
  await ana.page.getByLabel("Status").selectOption("Done");
  await expect(blocked(bo)).toHaveCount(0);
  await ana.button("Close").click();
  let resume!: () => void;
  const wait = new Promise<void>((resolve) => {
    resume = resolve;
  });
  await ana.page.route("**/tickets/*/links/blocks/*", async (route) => {
    await wait;
    await route.continue();
  });
  await ana.button("Remove the link to PAY-2").click();
  await expect(
    list(ana, "Blocks").getByRole("listitem").filter({ hasText: "PAY-2" }),
  ).toContainText("Removing…");
  resume();
  await expect(list(ana, "Blocks")).toHaveCount(0);
  await ana.page.getByText("History").click();
  await expect(main(ana)).toContainText("removed that this blocks PAY-2");
});

test("a new sub-ticket is made on the page of its parent", async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await create(ana, "Paying fails");
  await find(ana, "has the sub-ticket", "Ask the bank");
  await expect(main(ana)).toContainText("No tickets found that you can link.");
  await ana.button("Create “Ask the bank” as a new sub-ticket").click();
  await expect(list(ana, "Sub-tickets")).toContainText("Todo");
  await ana.page.getByLabel("Status").selectOption("Done");
  await expect(ana.page.getByLabel("Status")).toHaveAttribute(
    "aria-busy",
    "false",
  );
  await list(ana, "Sub-tickets").getByRole("link").click();
  await expect(ana.heading("Ask the bank")).toBeVisible();
  await expect(ana.page.getByLabel("Status")).toHaveValue("todo");
  await expect(list(ana, "Parent")).toContainText("Done");
  await expect(
    list(ana, "Parent").getByRole("link", { name: "PAY-1 Paying fails" }),
  ).toBeVisible();
});

test("a third ticket cannot close a blocking loop", async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await create(ana, "First");
  await create(ana, "Second");
  await find(ana, "is blocked by", "PAY-1");
  await ana.button("Link First").click();
  await expect(list(ana, "Blocked by")).toContainText("First");
  await create(ana, "Third");
  await find(ana, "is blocked by", "PAY-2");
  await ana.button("Link Second").click();
  await expect(list(ana, "Blocked by")).toContainText("Second");
  await find(ana, "blocks", "PAY-1");
  await ana.button("Link First").click();
  await expect(main(ana)).toContainText("would wait for each other");
  await expect(list(ana, "Blocks")).toHaveCount(0);
});

test("Bo learns nothing about a hidden ticket but that it blocks", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await create(ana, "Secret deal");
  const { page } = ana;
  await page.getByRole("link", { name: "All projects" }).click();
  await ana.button("Create project").click();
  await page.getByLabel("Name").fill("Website");
  await page.getByLabel("Prefix").fill("WEB");
  await page.getByLabel("Home channel").selectOption("# general");
  await ana.button("Create project").click();
  await expect(ana.heading("Website")).toBeVisible();
  await page.locator("button", { hasText: "Create ticket" }).first().click();
  await title(ana).fill("New prices");
  await ana.button("Create ticket").click();
  await expect(ana.heading("New prices")).toBeVisible();
  await find(ana, "is blocked by", "secret");
  await ana.button("Link Secret deal").click();
  await expect(list(ana, "Blocked by")).toBeVisible();

  await ways(bo, "Projects")
    .getByRole("link", { name: /Website/ })
    .click();
  await main(bo)
    .getByRole("link", { name: /New prices/ })
    .click();
  await expect(list(bo, "Blocked by")).toContainText("Secret deal");
  await ways(ana, "Channels").getByRole("link", { name: "# shop" }).click();
  await page.getByRole("link", { name: "Show people" }).click();
  await ana.button("Make channel private").click();
  await ana.button("Make channel private").click(); // the question
  await expect(main(bo)).toContainText("A ticket you can't see");
  await expect(blocked(bo)).toBeVisible();
  await bo.page.getByText("History").click();
  await expect(main(bo)).toContainText("Nobody has changed this ticket.");
  await expect(bo.page.getByText(/Secret|PAY-/)).toHaveCount(0);
});

test("a new sub-ticket keeps all 200 characters of its title", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await create(ana, "Choose a name");
  const name = `${"a".repeat(199)}🙂`;
  await find(ana, "has the sub-ticket", name);
  await ana.button(`Create “${name}” as a new sub-ticket`).click();
  await expect(list(ana, "Sub-tickets")).toContainText(name);
});

test("two people follow seven tickets through a start, reopening and archive", async ({
  open,
  newRunner,
}) => {
  test.slow();
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(open, laptop);
  const names = [
    "Agree on prices",
    "Show prices",
    "Store prices",
    "Check prices",
    "Print receipts",
    "Choose paper",
    "Order paper",
  ];
  const urls: string[] = [];
  for (const name of names) {
    await create(ana, name);
    urls.push(ana.page.url());
  }
  const ticketAt = (n: number) => {
    const url = urls[n - 1];
    const name = names[n - 1];
    if (!url || !name) throw new Error(`Missing PAY-${n}`);
    return { url, name };
  };
  const visit = async (n: number) => {
    const { url, name } = ticketAt(n);
    await ana.page.goto(url);
    await expect(ana.heading(name)).toBeVisible();
  };
  const blockBy = async (n: number) => {
    await find(ana, "is blocked by", `PAY-${n}`);
    await ana.button(`Link ${ticketAt(n).name}`).click();
    await expect(list(ana, "Blocked by")).toContainText(`PAY-${n}`);
  };
  for (const n of [2, 3, 4]) {
    await visit(n);
    if (n === 4) {
      await blockBy(2);
      await blockBy(3);
    } else await blockBy(1);
    await ana.page.getByLabel("Assignee").selectOption("Claude");
    const question = ana.page.getByRole("group", {
      name: `Start Claude on PAY-${n}?`,
    });
    const by = n === 4 ? "PAY-2 and PAY-3" : "PAY-1";
    await expect(question).toContainText(`blocked by ${by}`);
    await expect(question).toContainText("It starts by itself");
    await ana.button("Start Claude").click();
    await expect(work(ana)).toContainText(`blocked by ${by}`);
  }
  for (const n of [5, 7]) {
    await visit(n);
    await blockBy(6);
    const assignee = ana.page.getByLabel("Assignee");
    await assignee.selectOption(n === 5 ? "Bo" : "Ana");
    await expect(assignee).toHaveAttribute("aria-busy", "false");
  }

  // Keep both people's pages open while Ana changes the tickets.
  const watch = async (person: Person) => {
    await openProject(person);
    const tab = async (url: string) => {
      const page = await person.page.context().newPage();
      await page.goto(url);
      return page.getByRole("main");
    };
    const rows = await tab(person.page.url());
    const board = await tab(person.page.url());
    await board
      .page()
      .getByRole("link", { name: "Board", exact: true })
      .click();
    const ticket = await tab(ticketAt(2).url);
    const mine = await tab(person.page.url());
    const inbox = await tab(person.page.url());
    await mine.page().getByRole("link", { name: "My work" }).click();
    await inbox
      .page()
      .getByRole("link", { name: /^Inbox/ })
      .click();
    await expect(inbox.getByRole("heading", { name: "Inbox" })).toBeVisible();
    return { rows, board, ticket, mine, inbox };
  };
  const [hers, his] = await Promise.all([watch(ana), watch(bo)]);
  const check = async (numbers: number[]) => {
    for (const { rows, board, ticket, mine, inbox } of [hers, his]) {
      for (const view of [rows, board]) {
        const items =
          view === rows
            ? view.getByRole("listitem")
            : view.locator("[data-ticket]");
        const waiting = items.filter({ hasText: "Blocked" });
        await expect(waiting).toHaveCount(numbers.length);
        for (const n of numbers)
          await expect(
            waiting.filter({ hasText: ticketAt(n).name }),
          ).toHaveCount(1);
      }
      await expect(ticket.getByText("Blocked", { exact: true })).toHaveCount(
        numbers.includes(2) ? 1 : 0,
      );
      const own = mine === hers.mine ? 7 : 5;
      const row = mine.getByRole("listitem").filter({ hasText: `PAY-${own}` });
      await expect(row).toContainText(
        numbers.includes(own) ? "Blocked" : "Unblocked",
      );
      await expect(inbox).not.toContainText("Unblocked");
    }
  };
  await check([2, 3, 4, 5, 7]);
  await his.mine.page().setViewportSize({ width: 375, height: 800 });
  await visit(1);
  for (const n of [2, 3])
    await expect(main(ana)).toContainText(
      `Claude can start by itself on PAY-${n}`,
    );
  await laptop.run();
  await ana.page.getByLabel("Status").selectOption("Done");
  await check([4, 5, 7]);
  for (const { ticket } of [hers, his])
    await expect(ticket).toContainText("It works on this ticket now.", {
      timeout: 30_000,
    });
  await ana.page.getByLabel("Status").selectOption("Todo");
  await check([2, 3, 4, 5, 7]);
  for (const { ticket } of [hers, his])
    await expect(ticket).toContainText("It works on this ticket now.");
  await visit(3);
  await expect(work(ana)).toContainText("blocked by PAY-1");
  await ana.page.getByLabel("Status").selectOption("Cancelled");
  await ana.page
    .getByRole("group", { name: "Stop Claude on PAY-3?" })
    .getByRole("button", { name: "Stop Claude", exact: true })
    .click();
  await check([2, 4, 5, 7]);
  await visit(6);
  await ana.button("Remove the link to PAY-5").press("Enter");
  await check([2, 4, 7]);
  await visit(1);
  await find(ana, "is blocked by", "PAY-4");
  await ana.button("Link Check prices").click();
  await expect(main(ana)).toContainText("would wait for each other");
  await check([2, 4, 7]);
  laptop.letAgentFinish();
  await expect(hers.mine).toContainText("Finished by Claude");
  await expect(hers.inbox).toContainText("Claude finished PAY-2");
  await expect(his.inbox).not.toContainText("Claude finished PAY-2");
  await visit(4);
  await expect(work(ana)).toContainText("blocked by PAY-2.");
  await bo.page.goto(ticketAt(4).url);
  await expect(work(bo)).toContainText("blocked by PAY-2.");
  await ways(ana, "Channels").getByRole("link", { name: "# shop" }).click();
  await ana.page.getByText("Channel settings").click();
  await ana.button("Archive channel").click();
  await ana.button("Archive channel").click();
  await expect(work(bo)).toContainText("the project was archived");
  for (const { mine } of [hers, his])
    await expect(mine).not.toContainText("PAY-");
});

test("a changed ticket and lost permission each explain why Claude cannot start", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await agentTeam(open, newRunner());
  await openAgents(ana);
  await link(ana, "Claude").click();
  await ana.page.getByLabel("Share with").selectOption("Bo");
  await ana.button("Share agent").click();
  await expect(main(ana)).toContainText("Bo can use Claude now.");
  await create(bo, "Agree on prices");
  await create(bo, "Show prices");
  await find(bo, "is blocked by", "PAY-1");
  await bo.button("Link Agree on prices").click();
  await expect(blocked(bo)).toBeVisible();
  await bo.page.getByLabel("Assignee").selectOption("Claude");
  await bo.button("Start Claude").click();
  await expect(work(bo)).toContainText("blocked by PAY-1");
  await bo.button("Edit title and description").click();
  await title(bo).fill("Show prices with tax");
  await bo.button("Save changes").click();
  await expect(work(bo)).toContainText(
    "The ticket changed since Bo said yes. Stop this run. The ticket goes back to Backlog. Move it to Todo to start again.",
  );
  await ana.button("Stop sharing with Bo").click();
  await expect(work(bo)).toContainText(
    "you may no longer use Claude. Ana can move the ticket to Backlog and then to Todo to start again.",
  );
});
