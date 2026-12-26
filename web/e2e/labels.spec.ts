import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { main, openProject, startProject, title, ways } from "./ticketing";

const card = (person: Person, text: string) =>
  person.page.locator("[data-ticket]", { hasText: text });
const row = (person: Person, text: string) =>
  main(person).getByRole("listitem").filter({ hasText: text });
const filters = (person: Person) =>
  person.page.getByRole("region", { name: "Filters" });
const view = (person: Person, name: string) =>
  ways(person, "View").getByRole("link", { name });

async function createTicket(person: Person, name: string) {
  await openProject(person);
  await title(person).fill(name);
  await person.button("Create ticket").click();
  await expect(person.heading(name)).toBeVisible();
}

test("labels on tickets, and filters that can be shared", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await createTicket(ana, "Login fails");

  // The first label is made right at the ticket, which has it then.
  await ana.button("New label").click();
  await ana.page.getByLabel("Name of the new label").fill("Bug");
  await ana.button("Purple").click();
  await ana.button("Add label").click();
  await expect(ana.button("Remove the label Bug")).toBeVisible();
  await expect(ana.button("New label")).toBeFocused();
  await ana.page.getByLabel("Priority").selectOption("High");
  await ana.page.getByLabel("Assignee").selectOption("Bo");
  await createTicket(ana, "Search is slow");
  await createTicket(ana, "Write the help");

  // The list can be sorted, and the address keeps that too.
  await openProject(bo);
  const rows = main(bo).getByRole("listitem");
  await expect(rows.first()).toContainText("Write the help");
  await filters(bo).getByLabel("Sort by").selectOption("Priority");
  await expect(rows.first()).toContainText("Login fails");
  await bo.page.reload();
  await expect(rows.first()).toContainText("Login fails");

  // Bo sees the label in the list, filters, and shares the address.
  await openProject(bo);
  await expect(row(bo, "Login fails")).toContainText("Bug");
  await filters(bo).getByText("Filter by label").click();
  await filters(bo).getByRole("checkbox", { name: "Bug" }).check();
  await expect(filters(bo)).toContainText("1 of 3 tickets");
  await expect(row(bo, "Search is slow")).toHaveCount(0);
  await bo.page.keyboard.press("Escape");
  await filters(bo).getByLabel("Priority").selectOption("High");
  await filters(bo).getByLabel("Assignee").selectOption("Bo");
  await expect(row(bo, "Login fails")).toBeVisible();
  const saved = bo.page.url();
  await ana.page.goto(saved);
  await expect(filters(ana)).toContainText("1 of 3 tickets");
  await expect(filters(ana).getByLabel("Priority")).toHaveValue("high");

  // The board keeps the filter, also when a ticket is opened and closed.
  await view(bo, "Board").click();
  await expect(card(bo, "Login fails")).toContainText("Bug");
  await expect(card(bo, "Search is slow")).toHaveCount(0);
  await card(bo, "Login fails").getByRole("link").click();
  await expect(bo.heading("Login fails")).toBeVisible();
  const priority = filters(bo).getByLabel("Priority");
  await priority.focus();
  await priority.selectOption("Low");
  await expect(card(bo, "Login fails")).toHaveCount(0);
  await expect(priority).toBeFocused();
  await expect(bo.heading("Login fails")).toBeVisible(); // still open
  await bo.page.getByRole("button", { name: "Close" }).click();
  await expect(bo.heading("Login fails")).toHaveCount(0);
  await expect(priority).toHaveValue("low");

  // Whoever adds a ticket sees it, whatever the filter says.
  await bo.button("Add a ticket to Todo").click();
  await bo.page.getByLabel("New ticket in Todo").fill("Quick idea");
  await bo.page.keyboard.press("Enter");
  await expect(card(bo, "Quick idea")).toBeVisible();
  await filters(bo).getByRole("button", { name: "Clear filters" }).click();
  await expect(card(bo, "Search is slow")).toBeVisible();
  expect(new URL(bo.page.url()).search).toBe("");

  // Another name shows everywhere, and a deleted label goes away from its tickets.
  await openProject(ana);
  await main(ana).getByText("Project settings").click();
  await ana.button("Change the label Bug").click();
  await ana.page.getByLabel("Name of the label").fill("Defect");
  await ana.button("Save label").click();
  await expect(card(bo, "Login fails")).toContainText("Defect");
  await ana.button("Delete the label Defect").click();
  await expect(
    ana.page.getByText("Its name stays in the history. You can't undo this."),
  ).toBeVisible();
  await ana.button("Delete label").click();
  await expect(card(bo, "Login fails")).not.toContainText("Defect");
  await card(bo, "Login fails").getByRole("link").click();
  await bo.page.getByText("History").click();
  await expect(main(bo)).toContainText("Ana added the label “Bug”");

  // The saved address leaves the deleted label out, and the rest of the filter still works.
  await ana.page.goto(saved);
  await expect(filters(ana)).toContainText("1 of 4 tickets");
  await expect(row(ana, "Login fails")).toBeVisible();
});

test("Clear filters returns focus to the first filter", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await createTicket(ana, "Login fails");
  await openProject(ana);
  const fields = filters(ana);
  const clear = fields.getByRole("button", { name: "Clear filters" });
  await fields.getByLabel("Priority").selectOption("High");
  await clear.press("Enter");
  await expect(fields.getByLabel("Status")).toBeFocused();

  await view(ana, "Board").click();
  await expect(fields.getByLabel("Status")).toHaveCount(0);
  await fields.getByLabel("Priority").selectOption("High");
  await clear.press("Enter");
  await expect(fields.getByLabel("Assignee")).toBeFocused();

  await fields.getByLabel("Priority").selectOption("High");
  await ana.page.setViewportSize({ width: 390, height: 844 });
  await expect(fields.getByLabel("Assignee")).toBeHidden();
  await clear.press("Enter");
  await expect(fields.getByLabel("Assignee")).toBeFocused();
});

test("tickets that were finished long ago wait behind a button", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await createTicket(ana, "Old work");
  // The server decides what is old, see TestRecent. This page only gets such an answer.
  await ana.page.route("**/tickets", async (route) => {
    if (route.request().method() !== "GET") return route.fallback();
    await route.fulfill({
      json: { tickets: [], older: { done: 1, cancelled: 0 } },
    });
  });
  await openProject(ana);
  const older = ana.page.getByRole("button", { name: "Show older tickets" });
  await expect(older).toBeVisible();
  await expect(main(ana)).not.toContainText("No tickets yet");
  // A saved filter can be cleared, although no recent ticket is there.
  await ana.page.goto(`${ana.page.url()}?status=todo`);
  await expect(main(ana)).toContainText("No tickets found.");
  await expect(main(ana)).not.toContainText("No tickets yet");
  await filters(ana).getByRole("button", { name: "Clear filters" }).click();
  await view(ana, "Board").click();
  await expect(older).toHaveCount(1);
  await older.click();
  await expect(card(ana, "Old work")).toBeVisible();
  await expect(older).toHaveCount(0);
});

test("on a phone the filters wait behind a button, and a card shows three labels at most", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await startProject(ana);
  await createTicket(ana, "Login fails");
  for (const name of ["Bug", "Design", "Help", "Urgent"]) {
    await ana.button("New label").click();
    await page.getByLabel("Name of the new label").fill(name);
    await ana.button("Add label").click();
    await expect(ana.button(`Remove the label ${name}`)).toBeVisible();
  }
  await createTicket(ana, "Write the help");
  await openProject(ana);
  await expect(row(ana, "Login fails")).toContainText("and 1 more label");
  await expect(row(ana, "Login fails")).not.toContainText("Urgent");

  await page.setViewportSize({ width: 390, height: 844 });
  const priority = filters(ana).getByLabel("Priority");
  await expect(priority).toBeHidden();
  await filters(ana).getByText("Filters", { exact: true }).click();
  await priority.selectOption("High");
  await filters(ana).getByText("Filters, 1 set").click();
  await expect(priority).toBeHidden();
  await expect(filters(ana)).toContainText("No tickets found.");
  await expect(row(ana, "Login fails")).toHaveCount(0);
  await filters(ana).getByRole("button", { name: "Clear filters" }).click();
  await expect(row(ana, "Login fails")).toBeVisible();
});

test("a rename and a color both stay, and deleting keeps the draft", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await main(ana).getByText("Project settings").click();
  await ana.button("New label").click();
  await ana.page.getByLabel("Name of the new label").fill("Bug");
  await ana.button("Add label").click();
  await ana.button("Change the label Bug").click();

  await openProject(bo);
  await main(bo).getByText("Project settings").click();
  await bo.button("Change the label Bug").click();
  await bo.button("Purple").click();
  const name = bo.page.getByLabel("Name of the label");
  await ana.page.getByLabel("Name of the label").fill("Defect");
  await ana.button("Save label").click();
  await expect(name).toHaveValue("Defect");
  await bo.button("Save label").click();

  await bo.button("Change the label Defect").click();
  await expect(bo.button("Purple")).toHaveAttribute("aria-pressed", "true");
  await name.fill("Needs a fix");
  await ana.button("Delete the label Defect").click();
  await expect(
    ana.page.getByText("Its name stays in the history. You can't undo this."),
  ).toBeVisible();
  await ana.button("Delete label").click();
  await expect(name).toHaveAccessibleDescription(/deleted.*copy/i);
  await expect(name).toHaveValue("Needs a fix");
  await expect(bo.button("Save label")).toHaveCount(0);
});

test("a long label stays whole until shortened to 30 characters", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await main(ana).getByText("Project settings").click();
  await ana.button("New label").click();
  const name = ana.page.getByLabel("Name of the new label");
  const limit = `${"a".repeat(29)}🐛`;
  const writes: string[] = [];
  ana.page.on("request", (request) => {
    if (request.url().endsWith("/labels") && request.method() === "POST")
      writes.push(request.method());
  });
  await name.fill(`${limit}x`);
  await name.press("Enter");
  await expect(name).toHaveValue(`${limit}x`);
  await expect(name).toHaveAccessibleDescription(/31 characters.*30/);
  expect(writes).toHaveLength(0);
  await name.fill(limit);
  await ana.button("Add label").click();
  await expect(ana.button(`Change the label ${limit}`)).toBeVisible();
  expect(writes).toHaveLength(1);
});
