import { expect } from "@playwright/test";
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
