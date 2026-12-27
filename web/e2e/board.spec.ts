import { expect, type Locator, type Route } from "@playwright/test";
import { agentTeam, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import { leaveOut, tabKey } from "./keys";
import type { Person } from "./person";
import { main, openProject, startProject, title, ways } from "./ticketing";

const column = (person: Person, name: string) =>
  person.page.getByRole("region", { name, exact: true });
const cards = (person: Person, name: string) =>
  column(person, name).locator("[data-ticket]");
const card = (person: Person, title: string) =>
  person.page.locator("[data-ticket]", { hasText: title });
const said = (person: Person) => person.page.locator(".board-said");

async function openBoard(person: Person) {
  await openProject(person);
  await person.page.getByRole("link", { name: "Board", exact: true }).click();
  await expect(
    person.page.getByRole("group", { name: /^Board of/ }),
  ).toBeVisible();
}

/** Adds tickets to a column. The last one ends up on top. */
async function add(person: Person, name: string, titles: string[]) {
  await person.button(`Add a ticket to ${name}`).click();
  const field = person.page.getByLabel(`New ticket in ${name}`);
  await expect(field).toBeFocused();
  for (const title of titles) {
    await field.fill(title);
    await field.press("Enter");
    await expect(card(person, title)).toBeVisible();
    await expect(field).toHaveValue("");
  }
  await field.press("Escape");
  await expect(field).toHaveCount(0);
}

/** Both have the board open, with Three, Two and One in Todo and Four in Done. */
async function start(ana: Person, bo: Person) {
  // Wide enough for all columns.
  for (const { page } of [ana, bo])
    await page.setViewportSize({ width: 1900, height: 900 });
  await startProject(ana);
  await openBoard(ana);
  await openBoard(bo);
  await add(ana, "Todo", ["One", "Two", "Three"]);
  await add(ana, "Done", ["Four"]);
  for (const person of [ana, bo]) {
    await expect(cards(person, "Todo")).toHaveText([/Three/, /Two/, /One/]);
    await expect(cards(person, "Done")).toHaveText([/Four/]);
  }
}

/** Drags with small steps, as a hand does. "down" is how far below the upper edge of "to" it ends. */
async function drag(person: Person, from: Locator, to: Locator, down = 5) {
  await grab(person, from, to, down);
  await person.page.mouse.up();
}

async function grab(person: Person, from: Locator, to: Locator, down = 5) {
  const start = await from.boundingBox();
  const end = await to.boundingBox();
  if (!start || !end) throw new Error("Both must be on the page");
  const { mouse } = person.page;
  await mouse.move(start.x + 20, start.y + 10);
  await mouse.down();
  await mouse.move(end.x + 40, end.y + down, { steps: 5 });
  await expect(person.page.locator(".w-ticket-moving")).toHaveCount(1);
  await mouse.move(end.x + 41, end.y + down);
}

const press = async (person: Person, ...keys: string[]) => {
  for (const key of keys) await person.page.keyboard.press(key);
};

test("Ana drags cards, and Bo sees them in the same order", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);

  await drag(ana, card(ana, "One"), card(ana, "Four"));
  for (const person of [ana, bo]) {
    await expect(cards(person, "Done")).toHaveText([/One/, /Four/]);
    await expect(cards(person, "Todo")).toHaveText([/Three/, /Two/]);
  }
  // Within a column, and into an empty one. The title is a link, and still drags the card.
  await drag(bo, card(bo, "Three"), card(bo, "Two"), 90);
  await expect(cards(ana, "Todo")).toHaveText([/Two/, /Three/]);
  await drag(
    bo,
    bo.page.getByRole("link", { name: "Two" }),
    column(bo, "In review"),
  );
  for (const person of [ana, bo]) {
    await expect(cards(person, "In review")).toHaveText([/Two/]);
    await expect(cards(person, "Todo")).toHaveText([/Three/]);
  }
  // Dropped outside the board, a card stays where it was.
  await drag(
    ana,
    ana.page.getByRole("link", { name: "Four" }),
    ana.heading("Checkout"),
  );
  await expect(card(ana, "Four")).toHaveAttribute("class", "w-ticket");
  await ana.page.reload();
  await expect(cards(ana, "Done")).toHaveText([/One/, /Four/]);
  await expect(cards(ana, "In review")).toHaveText([/Two/]);
});

test("Bo moves cards while Ana holds one", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  await grab(ana, card(ana, "One"), card(ana, "Four"));
  await expect(ana.page.locator(".w-drop-line")).toHaveCount(1);

  await drag(bo, card(bo, "Two"), card(bo, "Four"));
  await expect(cards(ana, "Done")).toHaveText([/Two/, /Four/]);
  await expect(ana.page.locator(".w-drop-line")).toHaveCount(1);
  // Bo even moves the card in Ana's hand. The last one wins.
  await drag(bo, card(bo, "One"), column(bo, "Backlog"));
  await expect(cards(bo, "Backlog")).toHaveText([/One/]);
  // A later update proves Ana has heard the move while still holding the original card.
  await add(bo, "Backlog", ["Five"]);
  await expect(cards(ana, "Backlog")).toHaveCount(1);
  await expect(cards(ana, "Backlog")).toHaveText([/Five/]);
  await expect(cards(ana, "Todo")).toHaveText([/Three/, /One/]);
  await expect(card(ana, "One")).toHaveClass("w-ticket w-ticket-moving");
  const top = await card(ana, "Two").boundingBox();
  if (!top) throw new Error("Two isn't on the page");
  await ana.page.mouse.move(top.x + 40, top.y + 4);
  await ana.page.mouse.move(top.x + 41, top.y + 4);
  await ana.page.mouse.up();
  for (const person of [ana, bo])
    await expect(cards(person, "Done")).toHaveText([/One/, /Two/, /Four/]);
  await expect(ana.page.locator(".w-drop-line")).toHaveCount(0);
});

test("the board works with the keyboard alone", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  await card(ana, "Three").focus();
  await press(ana, "ArrowDown", "ArrowRight");
  await expect(card(ana, "Four")).toBeFocused();
  await press(ana, "ArrowLeft");
  await expect(card(ana, "Three")).toBeFocused();

  await press(ana, "Space");
  await expect(said(ana)).toHaveText(
    "Picked up PAY-3 in Todo, 1 of 3. The arrows move it, Space puts it down, Escape cancels.",
  );
  await expect(card(ana, "Three")).toContainText("Picked up");
  await press(ana, "ArrowDown");
  await expect(said(ana)).toHaveText("Todo, 2 of 3.");
  await press(ana, "ArrowRight");
  await expect(said(ana)).toHaveText("In progress, 1 of 1.");
  await expect(card(ana, "Three")).toBeFocused();
  await expect(cards(ana, "In progress")).toHaveText([/Three/]);
  await press(ana, "Escape");
  await expect(said(ana)).toHaveText(
    "Cancelled. PAY-3 is back in Todo, 1 of 3.",
  );
  await expect(cards(ana, "Todo")).toHaveText([/Three/, /Two/, /One/]);
  await expect(card(ana, "Three")).toBeFocused();

  // Bo sees nothing until Ana puts it down.
  await press(ana, "Space", "ArrowRight", "ArrowRight", "ArrowRight");
  await expect(said(ana)).toHaveText("Done, 1 of 2.");
  await press(ana, "ArrowDown");
  await expect(said(ana)).toHaveText("Done, 2 of 2.");
  await expect(cards(bo, "Todo")).toHaveText([/Three/, /Two/, /One/]);
  await press(ana, "Space");
  await expect(said(ana)).toHaveText("PAY-3 is now in Done, 2 of 2.");
  await expect(cards(bo, "Done")).toHaveText([/Four/, /Three/]);
  await expect(card(ana, "Three")).toBeFocused();

  // Leaving a picked card lets go of it.
  await press(ana, "Space", "ArrowUp", tabKey(ana.page));
  await expect(said(ana)).toHaveText(/^Cancelled/);
  await expect(cards(ana, "Done")).toHaveText([/Four/, /Three/]);
  await expect(ana.button("Move PAY-3")).toBeFocused();

  // The menu does the same with buttons.
  await ana.button("Move PAY-3").press("Enter");
  await expect(ana.button("Down")).toHaveAttribute("aria-disabled", "true");
  await ana.button("Cancelled").press("Enter");
  await expect(said(ana)).toHaveText("PAY-3 is now in Cancelled, 1 of 1.");
  await expect(card(ana, "Three")).toBeFocused();
  await expect(cards(bo, "Cancelled")).toHaveText([/Three/]);

  await press(ana, "Enter");
  await expect(ana.heading("PAY-3")).toBeFocused();
  await press(ana, "Escape");
  await expect(ana.heading("PAY-3")).toHaveCount(0);
  await expect(card(ana, "Three")).toBeFocused();
});

test("a ticket opens beside the board, and both stay up to date", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  await ana.page.getByRole("link", { name: "Two" }).click();
  const panel = ana.page.getByRole("complementary", { name: "PAY-2" });
  await expect(panel.getByRole("heading", { name: "Two" })).toBeVisible();
  await panel.getByLabel("Status").selectOption("In progress");
  for (const person of [ana, bo])
    await expect(cards(person, "In progress")).toHaveText([/Two/]);
  await drag(bo, card(bo, "Two"), column(bo, "Backlog"));
  await expect(panel.getByLabel("Status")).toHaveValue("backlog");
  await panel.getByLabel("Assignee").selectOption("Bo");
  await expect(card(bo, "Two")).toContainText("Bo");

  // Another card takes its place, so going back closes the panel.
  await ana.page.getByRole("link", { name: "One" }).click();
  await expect(ana.heading("PAY-1")).toBeVisible();
  await ana.page.goBack();
  await expect(ana.heading("PAY-1")).toHaveCount(0);
  await expect(cards(ana, "Backlog")).toHaveText([/Two/]);
});

test("a move that fails goes back, and says why", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  await ana.page.route(/\/tickets\/[^/]+$/, (route: Route) =>
    route.request().method() === "PATCH" ? route.abort() : route.fallback(),
  );
  await drag(ana, card(ana, "One"), column(ana, "Backlog"));
  await expect(card(ana, "One")).toContainText("Not moved");
  await expect(card(ana, "One").getByRole("alert")).toContainText(
    "The server can't be reached",
  );
  await expect(cards(ana, "Todo")).toHaveText([/Three/, /Two/, /One/]);
  await ana.page.unroute(/\/tickets\/[^/]+$/);
  await drag(ana, card(ana, "One"), column(ana, "Backlog"));
  await expect(cards(bo, "Backlog")).toHaveText([/One/]);
  await expect(card(ana, "One")).not.toContainText("Not moved");
});

test("a new ticket begins above the board, and all but Cancelled fit a laptop", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.page.setViewportSize({ width: 1280, height: 800 });
  await startProject(ana);
  await openBoard(ana);
  const field = ana.page.getByLabel("New ticket in Todo");
  for (let n = 0; n < 2; n++) {
    await ana.button("Create ticket").click(); // the second time, the form is open already
    await expect(field).toBeFocused();
  }
  await field.fill("Paying fails with old cards");
  await field.press("Enter");
  await expect(cards(ana, "Todo")).toHaveText([/Paying fails/]);
  await field.press("Escape");
  await expect(column(ana, "Done")).toBeInViewport({ ratio: 1 });
  await drag(ana, card(ana, "Paying"), column(ana, "Done"));
  await expect(cards(ana, "Done")).toHaveText([/Paying fails/]);

  // On a phone, Bo doesn't begin with an empty column. A new ticket still goes to Todo.
  await bo.page.setViewportSize({ width: 375, height: 800 });
  await openProject(bo);
  await bo.page.getByRole("link", { name: "Board", exact: true }).click();
  await expect(cards(bo, "Done")).toHaveText([/Paying fails/]);
  await expect(cards(bo, "Done").first()).toBeVisible();
  await bo.button("Create ticket").click();
  await expect(bo.page.getByLabel("New ticket in Todo")).toBeFocused();
});

test("a phone shows one column, and cards move with the menu", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  await ana.page.setViewportSize({ width: 320, height: 640 });
  const chooser = ana.page.getByLabel("Column");
  await expect(column(ana, "Todo")).toBeVisible();
  await expect(column(ana, "Done")).toBeHidden();
  // The lowest card. Scrolling closes the menu, so it must be over before the click, as for a person.
  await ana.button("Move PAY-1").evaluate(async (button) => {
    button.scrollIntoView({ block: "center" });
    for (let n = 0; n < 2; n++) await new Promise(requestAnimationFrame);
  });
  await ana.button("Move PAY-1").click();
  await expect(ana.button("To the bottom")).toBeInViewport({ ratio: 1 });
  await press(ana, "Escape");
  await ana.button("Move PAY-2").click();
  await ana.button("Done").click();
  await expect(cards(ana, "Todo")).toHaveText([/Three/, /One/]);
  await expect(said(ana)).toHaveText("PAY-2 is now in Done, 1 of 2.");
  await expect(said(ana)).toBeInViewport();
  await expect(chooser).toBeFocused();
  await expect(cards(bo, "Done")).toHaveText([/Two/, /Four/]);
  await chooser.selectOption("Done (2)");
  await expect(cards(ana, "Done").first()).toBeVisible();
  await expect(column(ana, "Todo")).toBeHidden();

  const width = () =>
    ana.page.evaluate(() => document.documentElement.scrollWidth);
  expect(await width()).toBe(320);
  await ana.page.getByRole("link", { name: "Four" }).click();
  await expect(ana.heading("Four")).toBeVisible();
  await expect(chooser).toBeHidden(); // the ticket covers the board
  expect(await width()).toBe(320);
  await ana.button("Close").click();
  await expect(cards(ana, "Done")).toHaveCount(2);
  await expect(chooser).toBeVisible();
});

test("the board of an archived home channel can only be read", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  await bo.page.getByRole("link", { name: "All channels" }).click();
  await bo.page.getByRole("link", { name: "# shop" }).first().click();
  await bo.page.getByText("Channel settings").click();
  await bo.button("Archive channel").click();
  await bo.button("Archive channel").click();
  await expect(main(ana)).toContainText("nobody can change these tickets");
  await expect(ana.button("Move PAY-1")).toHaveCount(0);
  await expect(ana.button("Add a ticket to Todo")).toHaveCount(0);
  await expect(card(ana, "One")).not.toHaveAttribute("draggable", "true");
  await card(ana, "One").focus();
  await press(ana, "Space");
  await expect(card(ana, "One")).not.toContainText("Picked up");
});

test("the board goes away when the project's channel becomes private", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  await bo.page.getByRole("link", { name: "One" }).click();
  await expect(bo.heading("One")).toBeVisible(); // beside the board
  await ways(ana, "Channels").getByRole("link", { name: "# shop" }).click();
  await ana.page.getByRole("link", { name: "Show people" }).click();
  await ana.button("Make channel private").click();
  await ana.button("Make channel private").click(); // the question
  await expect(ana.heading("# shop Private")).toBeVisible();
  await expect(bo.heading("This project doesn't exist")).toBeVisible({
    timeout: 1000,
  });
  await expect(bo.page.getByText(/One|Four|Checkout/)).toHaveCount(0);

  // For Ana, the project says that its channel is private.
  await openProject(ana);
  await expect(
    main(ana).getByRole("link", { name: "# shop Private" }),
  ).toBeVisible();
});

test("Enter keeps focus on the chosen view and the sidebar goes to the title", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  const views = ways(ana, "View");
  const board = views.getByRole("link", { name: "Board" });
  const list = views.getByRole("link", { name: "List" });

  for (const link of [board, list, board]) {
    await link.press("Enter");
    await expect(link).toHaveAttribute("aria-current", "page");
    await expect(link).toBeFocused();
  }

  await ways(ana, "Projects")
    .getByRole("link", { name: "PAY Checkout" })
    .press("Enter");
  await expect(board).toHaveAttribute("aria-current", "page");
  await expect(ana.heading("Checkout")).toBeFocused();
});

test("a narrow board follows the arrow keys from card to card", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  await ana.page.setViewportSize({ width: 400, height: 800 });
  await expect(column(ana, "Done")).toBeHidden();
  await card(ana, "Three").focus();
  await press(ana, "ArrowRight");
  await expect(column(ana, "Done")).toBeVisible();
  await expect(card(ana, "Four")).toBeFocused();
  await press(ana, "ArrowLeft");
  await expect(column(ana, "Todo")).toBeVisible();
  await expect(card(ana, "Three")).toBeFocused();
});

test("a phone follows a picked up ticket across columns", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  await ana.page.setViewportSize({ width: 320, height: 640 });
  const ticket = card(ana, "Three");
  await ticket.focus();
  await press(ana, "Space", "ArrowRight");
  await expect(ticket).toBeFocused();
  await expect(ticket).toContainText("Picked up");
  await expect(cards(ana, "In progress")).toHaveText([/Three/]);
  await press(ana, "Escape");
  await expect(ticket).toBeFocused();
  await expect(column(ana, "Todo")).toBeVisible();
  await press(ana, "Space", "ArrowLeft", "Space");
  await expect(ticket).toBeFocused();
  await expect(cards(bo, "Backlog")).toHaveText([/Three/]);
});

test("closing a filtered out ticket returns to the board heading", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  const link = card(ana, "Three").getByRole("link");
  const ticket = `${await link.evaluate((a: HTMLAnchorElement) => a.href)}?priority=urgent`;
  await ana.page.goto(ticket);
  await expect(ana.heading("Three")).toBeVisible();
  await expect(card(ana, "Three")).toHaveCount(0);
  await ana.button("Close").press("Enter");
  await expect(ana.heading("Checkout")).toBeFocused();

  await ana.page.goto(ticket);
  await expect(ana.heading("Three")).toBeVisible();
  await ana.button("Create ticket").focus();
  await press(ana, "Escape");
  await expect(ana.heading("Three")).toHaveCount(0);
  await expect(ana.button("Create ticket")).toBeFocused();
});

test("dragging a waiting agent's ticket to Done asks before saving", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await agentTeam(open, newRunner());
  await ana.page.setViewportSize({ width: 1900, height: 900 });
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("Waiting");
  await openBoard(ana);
  await openBoard(bo);
  const question = ana.page.getByRole("group", {
    name: "Stop Claude on PAY-1?",
  });
  const move = async () => {
    await drag(ana, card(ana, "Paying fails"), column(ana, "Done"));
    await expect(question).toContainText("stop Claude's work");
    await expect(cards(bo, "Todo")).toHaveCount(1);
  };
  await move();
  await ana.button("Don't stop Claude").click();
  await expect(cards(ana, "Todo")).toHaveCount(1);
  await expect(cards(ana, "Done")).toHaveCount(0);
  // The keyboard asks the same, also when End chose the place.
  await add(ana, "Done", ["Four"]);
  await card(ana, "Paying fails").focus();
  await press(ana, "Space", "ArrowRight", "ArrowRight", "ArrowRight", "End");
  await expect(said(ana)).toHaveText("Done, 2 of 2.");
  await press(ana, "Space");
  await expect(question).toContainText("stop Claude's work");
  await expect(cards(bo, "Todo")).toHaveCount(1);
  await ana.button("Don't stop Claude").click();
  await expect(cards(ana, "Todo")).toHaveCount(1);
  await move();
  await ana.button("Stop Claude").click();
  await expect(cards(bo, "Done")).toHaveCount(2);
});

test("an agent that began a moment ago isn't stopped without a question", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(open, laptop);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("Waiting");
  await laptop.run();
  await expect(work(ana)).toContainText("It works on this ticket now.");
  await bo.page.setViewportSize({ width: 1900, height: 900 });
  await openBoard(bo);
  const move = async () => {
    // Bo's page looks before the agent begins, and sends the move after it.
    await bo.page.route(
      /\/tickets\/[^/]+\/runs$/,
      (route) => route.fulfill({ json: { runs: [] } }),
      { times: 1 },
    );
    await drag(bo, card(bo, "Paying fails"), column(bo, "Done"));
    await expect(
      bo.page.getByRole("group", { name: "Stop Claude on PAY-1?" }),
    ).toBeVisible();
  };
  await move();
  await bo.button("Don't stop Claude").click();
  await expect(cards(bo, "In progress")).toHaveCount(1);
  await expect(work(ana)).toContainText("It works on this ticket now.");
  await move();
  await bo.button("Stop Claude").click();
  await expect(cards(bo, "Done")).toHaveCount(1);
  await expect(work(ana)).not.toContainText("It works on this ticket now.");
});

test("the project head stays in place and keeps unfinished settings", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  const { page } = ana;
  const views = ways(ana, "View");
  const settings = main(ana).getByText("Project settings", { exact: true });
  const name = main(ana).getByLabel("Name", { exact: true });
  const label = page.getByLabel("Name of the new label");
  await settings.click();
  await name.fill("Payment");
  await ana.button("New label").click();
  await label.fill("Urgent");

  for (const width of [1440, 375]) {
    await page.setViewportSize({ width, height: 900 });
    const board = views.getByRole("link", { name: "Board" });
    const list = views.getByRole("link", { name: "List" });
    await board.focus();
    const positions = () =>
      Promise.all([board, list, settings].map((item) => item.boundingBox()));
    // The settings are taller than the window, and typing in them has scrolled the page.
    await page.evaluate(() => window.scrollTo(0, 0));
    const before = await positions();
    for (const link of [board, list]) {
      await link.press("Enter");
      await expect(link).toHaveAttribute("aria-current", "page");
      await expect(link).toBeFocused();
      await expect(main(ana)).toContainText("Tickets start with PAY.");
      await expect(
        main(ana).getByRole("link", { name: "# shop" }),
      ).toBeVisible();
      expect(await positions()).toEqual(before);
      await main(ana).getByRole("link", { name: "Return to settings" }).click();
      await expect(name).toHaveValue("Payment");
      await expect(label).toHaveValue("Urgent");
      await board.focus();
    }
  }
});

test("ten tickets by keyboard and one Back to the last card", {
  tag: "@webkit",
}, async ({ open }) => {
  leaveOut("firefox", "a box that scrolls is one more stop for Tab");
  const { ana } = await startTeam(open);
  await startProject(ana);
  await openBoard(ana);
  const names = Array.from({ length: 10 }, (_, i) => `Task ${10 - i}.`);
  await add(ana, "Todo", names.toReversed());
  const { page } = ana;
  const address = page.url();
  const tab = tabKey(page);
  const first = cards(ana, "Todo").first();
  for (let i = 0; i < 30; i++) {
    if (await first.evaluate((it) => document.activeElement === it)) break;
    await press(ana, tab);
  }
  await expect(first).toBeFocused();
  await press(ana, "Enter");
  const next = page.getByRole("link", { name: "Next ticket" });
  for (const [i, name] of names.entries()) {
    await expect(ana.heading(name)).toHaveAccessibleDescription(
      `Todo, ${i + 1} of 10`,
    );
    if (i === 9) break;
    // From the panel heading, past both copy buttons, Close and then Previous.
    await press(ana, tab);
    await expect(ana.button("Copy link")).toBeFocused();
    await press(ana, tab);
    await expect(ana.button("Copy…")).toBeFocused();
    await press(ana, tab);
    await expect(ana.button("Close")).toBeFocused();
    if (i > 0) {
      await press(ana, tab);
      await expect(
        page.getByRole("link", { name: "Previous ticket" }),
      ).toBeFocused();
    }
    await press(ana, tab);
    await expect(next).toBeFocused();
    await press(ana, "Enter");
  }
  await expect(next).toHaveCount(0);
  await page.goBack();
  await expect(page).toHaveURL(address);
  await expect(card(ana, "Task 1.")).toBeFocused();
});

test("Home and End go to both ends and move a picked card there", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  await card(ana, "Two").focus();
  await press(ana, "End");
  await expect(card(ana, "One")).toBeFocused();
  await expect(said(ana)).toHaveText("Todo, 3 of 3.");
  await press(ana, "Home");
  await expect(card(ana, "Three")).toBeFocused();
  await expect(said(ana)).toHaveText("Todo, 1 of 3.");
  await press(ana, "ArrowDown");
  await expect(said(ana)).toBeEmpty();
  await press(ana, "ArrowRight");
  await expect(said(ana)).toHaveText("Done, 1 of 1.");
  await press(ana, "ArrowLeft", "Space", "End");
  await expect(said(ana)).toHaveText("Todo, 3 of 3.");
  await press(ana, "Space");
  await expect(cards(bo, "Todo")).toHaveText([/Two/, /One/, /Three/]);
  await press(ana, "Space", "Home", "Space");
  await expect(cards(bo, "Todo")).toHaveText([/Three/, /Two/, /One/]);
  await expect(card(ana, "Three")).toBeFocused();
});

test("a change of status and a reload keep the column and drafts", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  const { page } = ana;
  await card(ana, "Two").getByRole("link").click();
  await expect(ana.heading("Two")).toBeVisible();
  const address = page.url();
  await page.getByLabel("Status", { exact: true }).selectOption("Done");
  await expect(cards(bo, "Done")).toContainText([/Two/]);
  await page.reload();
  await expect(ana.heading("Two")).toHaveAccessibleDescription("Todo, 2 of 3");
  const previous = page.getByRole("link", { name: "Previous ticket" });
  await expect(previous).toBeVisible();
  await ana.button("Edit title and description").click();
  await title(ana).fill("Still editing");
  const reply = page.getByRole("textbox", { name: "Reply" });
  await reply.fill("Still writing");
  await page.getByRole("link", { name: "Next ticket" }).click();
  await expect(ana.heading("One")).toHaveAccessibleDescription("Todo, 3 of 3");
  await expect(reply).toHaveValue("");
  await previous.click();
  await expect(title(ana)).toHaveValue("Still editing");
  await expect(reply).toHaveValue("Still writing");
  await ana.button("Close").press("Enter");
  await expect(card(ana, "Two")).toBeFocused();
  await page.goto(address);
  await expect(ana.heading("Two")).toBeVisible();
  await expect(page.locator(".ticket-order")).toHaveCount(0);
});

test("a filtered column skips other tickets and returns to the next match", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  const { page } = ana;
  const priority = page
    .getByRole("complementary", { name: /^PAY-/ })
    .getByLabel("Priority");
  await card(ana, "Two").getByRole("link").click();
  await priority.selectOption("High");
  await expect(priority).toHaveAttribute("aria-busy", "false");
  await ana.button("Close").click();
  await page
    .getByRole("region", { name: "Filters" })
    .getByLabel("Priority")
    .selectOption("None");
  await expect(cards(ana, "Todo")).toHaveText([/Three/, /One/]);
  await card(ana, "Three").getByRole("link").click();
  await page.getByRole("link", { name: "Next ticket" }).click();
  await expect(ana.heading("One")).toHaveAccessibleDescription("Todo, 2 of 2");
  await page.getByRole("link", { name: "Previous ticket" }).click();
  await expect(ana.heading("Three")).toBeVisible();
  await priority.selectOption("High");
  await expect(card(ana, "Three")).toHaveCount(0);
  await press(ana, "Escape");
  await expect(card(ana, "One")).toBeFocused();
});

test("skip a missing ticket but stay on one that disappears while open", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  const { page } = ana;
  async function hide(name: string) {
    const href = await card(ana, name).getByRole("link").getAttribute("href");
    await page.route(`**/tickets/${href?.split("/").at(-1)}`, (route) =>
      route.fulfill({
        status: 404,
        json: { code: "not_found", message: "This ticket doesn't exist." },
      }),
    );
  }
  await hide("Two");
  await card(ana, "Three").getByRole("link").click();
  await page.getByRole("link", { name: "Next ticket" }).click();
  await expect(ana.heading("One")).toHaveAccessibleDescription("Todo, 2 of 2");
  // Nothing about the missing one stays in the tab, and no title at all.
  const kept = await page.evaluate(() =>
    Object.entries(sessionStorage)
      .filter(([key]) => key.startsWith("page."))
      .map(([, value]) => value),
  );
  expect(kept).toHaveLength(1);
  expect(kept[0]).not.toMatch(/One|Two|Three/);
  expect(JSON.parse(kept[0] ?? "").ids).toHaveLength(2);
  const address = page.url();
  await hide("One");
  await bo.button("Move PAY-1").click();
  await bo.button("Done").click();
  await expect(ana.heading("This ticket doesn't exist")).toBeVisible();
  await expect(page).toHaveURL(address);
});

test("a phone shows both links, the next title and the last card's column", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await startProject(ana);
  await openBoard(ana);
  await add(ana, "Todo", ["One", "Two", "Three"]);
  await bo.page.setViewportSize({ width: 320, height: 640 });
  await openBoard(bo);
  await card(bo, "Two").getByRole("link").tap();
  for (const name of ["Previous ticket", "Next ticket"]) {
    const link = bo.page.getByRole("link", { name });
    await expect(link).toBeInViewport({ ratio: 1 });
    const box = await link.boundingBox();
    expect(box?.height).toBeGreaterThanOrEqual(44);
    expect(box?.width).toBeGreaterThanOrEqual(44);
  }
  await bo.page.getByRole("link", { name: "Next ticket" }).tap();
  await expect(bo.heading("One")).toBeInViewport({ ratio: 1 });
  await bo.page.getByLabel("Status", { exact: true }).selectOption("Done");
  await expect(cards(ana, "Done")).toHaveText([/One/]);
  await bo.button("Close").tap();
  await expect(column(bo, "Done")).toBeVisible();
  await expect(card(bo, "One")).toBeFocused();
});

test("a failed correction stays on the card after the first move saves", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await start(ana, bo);
  let release: (() => void) | undefined;
  let first = true;
  await ana.page.route(/\/tickets\/[^/]+$/, async (route) => {
    if (route.request().method() !== "PATCH") return route.fallback();
    if (!first) return route.abort();
    first = false;
    await new Promise<void>((resolve) => {
      release = resolve;
    });
    await route.continue();
  });

  const one = card(ana, "One");
  await one.focus();
  await press(ana, "Space", "ArrowLeft", "Space");
  try {
    await expect(cards(ana, "Backlog")).toHaveText([/One/]);
    await expect(one).toBeFocused();
    await expect.poll(() => !!release).toBe(true);
    await press(ana, "Space", "ArrowRight", "Space");
    await expect(cards(ana, "Todo")).toHaveCount(3);
  } finally {
    release?.();
  }
  await expect(cards(bo, "Backlog")).toHaveText([/One/]);
  await expect(cards(ana, "Backlog")).toHaveText([/One/]);
  await expect(one.getByRole("alert")).toContainText(
    "The server can't be reached",
  );
  await expect(one).toBeFocused();
});

test("a project opens in the view that the person chose last", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  const { page } = ana;
  const project = ways(ana, "Projects").getByRole("link", {
    name: "PAY Checkout",
  });
  const view = (name: string) =>
    main(ana)
      .getByRole("navigation", { name: "View" })
      .getByRole("link", { name });
  const list = page.url();
  await view("Board").click();
  await expect(page).toHaveURL(/\/board$/);
  await page.getByRole("link", { name: "My work" }).click();
  await expect(ana.heading("My work")).toBeVisible();
  await project.click();
  await expect(view("Board")).toHaveAttribute("aria-current", "page");

  // Back leaves the project, and a saved address still shows the list. The next visit is the board again.
  await page.goBack();
  await expect(ana.heading("My work")).toBeVisible();
  await page.goto(list);
  await expect(view("List")).toHaveAttribute("aria-current", "page");
  await page.getByRole("link", { name: "My work" }).click();
  await project.click();
  await expect(view("Board")).toHaveAttribute("aria-current", "page");

  await view("List").click();
  await expect(page).toHaveURL(list);
  await page.getByRole("link", { name: "My work" }).click();
  await project.click();
  await expect(view("List")).toHaveAttribute("aria-current", "page");
});

test("a lost stop on the board gives way to the confirmed column", async ({
  open,
  newRunner,
}) => {
  const { ana } = await agentTeam(open, newRunner());
  await ana.page.setViewportSize({ width: 1900, height: 900 });
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("Waiting");
  await openBoard(ana);

  let attempts = 0;
  await ana.page.route(/\/tickets\/[^/]+$/, async (route) => {
    const request = route.request();
    if (request.method() !== "PATCH" || !request.postDataJSON().stop)
      return route.fallback();
    attempts++;
    if (attempts === 2) await route.fetch();
    await route.abort();
  });
  const ticket = card(ana, "Paying fails");
  const stop = async () => {
    await ana.button("Move PAY-1").click();
    await ana.button("Done").click();
    await ana.page
      .getByRole("group", { name: "Stop Claude on PAY-1?" })
      .getByRole("button", { name: "Stop Claude", exact: true })
      .click();
  };
  await stop();
  const doubt = "your decision may not have arrived";
  await expect(ticket).toContainText(doubt);
  await expect(ticket).not.toContainText("Not moved");
  await expect(said(ana)).toContainText(doubt);
  expect(attempts).toBe(1);
  await stop();
  await expect(cards(ana, "Done")).toContainText("Paying fails");
  await expect(said(ana)).toHaveText("PAY-1. This ticket is now in Done.");
  await expect(ticket).not.toContainText(doubt);
  expect(attempts).toBe(2);
});
