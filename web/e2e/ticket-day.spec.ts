import { expect, type Locator } from "@playwright/test";
import { agentTeam } from "./agentRuns";
import { test } from "./journey";
import { tabKey } from "./keys";
import { main, ways } from "./ticketing";

test("a day on tickets using only the keyboard", { tag: "@webkit" }, async ({
  open,
  newRunner,
}) => {
  test.setTimeout(90000);
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(open, laptop);
  const { page, button, heading } = ana;
  await page.setViewportSize({ width: 1900, height: 900 });
  const [, , workspace, , project] = new URL(page.url()).pathname.split("/");
  const first = crypto.randomUUID();
  for (const title of ["First", "Second", "Third", "Fourth", "Later"]) {
    await ana.ask(
      "POST",
      `/workspaces/${workspace}/projects/${project}/tickets`,
      {
        id: title === "First" ? first : crypto.randomUUID(),
        title,
        status: title === "Later" ? "backlog" : "todo",
      },
    );
  }
  laptop.letAgentAsk();
  await laptop.run();

  // From here on only keys can put focus on a control.
  const { keyboard } = page;
  const press = (key: string) => keyboard.press(key);
  async function reach(control: Locator, back = false) {
    await expect(control).toBeVisible();
    for (let i = 0; i < 100; i++) {
      if (await control.evaluate((node) => document.activeElement === node))
        break;
      await press((back ? "Shift+" : "") + tabKey(page));
    }
    await expect(control).toBeFocused();
  }
  async function enter(control: Locator, back = false) {
    await reach(control, back);
    await press("Enter");
  }
  const list = main(ana);
  const link = (name: string) => list.getByRole("link", { name, exact: true });
  const field = (name: string) =>
    page.getByRole("combobox", { name, exact: true });
  await enter(page.getByRole("link", { name: "All projects" }), true);
  await expect(heading("All projects")).toBeVisible();
  await enter(
    ways(ana, "Projects").getByRole("link", { name: "PAY Checkout" }),
  );
  await expect(heading("Checkout")).toBeFocused();
  await reach(field("Status"));
  await press("t");
  await expect(field("Status")).toBeFocused();
  await expect(list.locator(".ticket-filters-count")).toHaveText(
    "4 of 5 tickets",
  );
  const third = list.locator("a[data-list-row]").nth(2);
  await expect(third).toContainText("PAY-2 Second");
  await enter(third);
  await expect(heading("Second")).toBeFocused();
  await expect(heading("Second")).toHaveAccessibleDescription("3 of 4");

  await press("s");
  await expect(field("Status")).toBeFocused();
  for (const [name, key, word] of [
    ["Status", "b", "Backlog"],
    ["Assignee", "a", "Ana"],
    ["Priority", "h", "High"],
  ] as const) {
    const control = field(name);
    await expect(control.locator("option", { hasText: word })).toHaveCount(1);
    await reach(control, name === "Priority");
    await press(key);
    await expect(control.locator("option:checked")).toHaveText(word);
    await expect(control).toHaveAttribute("aria-busy", "false");
    await expect(control).toBeFocused();
  }
  await enter(button("New label"));
  await expect(page.getByLabel("Name of the new label")).toBeFocused();
  await keyboard.type("Bug");
  await enter(button("Add label"));
  await expect(button("New label")).toBeFocused();
  await expect(button("Remove the label Bug")).toBeVisible();
  await expect(page.locator(".ticket-labels").getByRole("status")).toHaveText(
    "Saved.",
  );

  const edit = button("Edit title and description");
  await enter(edit);
  await expect(page.getByLabel("Title", { exact: true })).toBeFocused();
  await reach(page.getByRole("textbox", { name: "Description" }));
  await keyboard.type("Check the receipt");
  await enter(button("Save changes"));
  await expect(edit).toBeFocused();
  await expect(
    page.getByRole("status").filter({ hasText: "description saved" }),
  ).toHaveCount(1);
  await expect(list).toContainText("Check the receipt");
  await enter(button("Link a ticket"));
  await expect(field("This ticket")).toBeFocused();
  await reach(page.getByLabel("Which ticket"));
  await keyboard.type("PAY-1");
  await press("Enter");
  await enter(button("Link First"));
  await expect(heading("Linked tickets")).toBeFocused();
  await expect(list.locator(".ticket-links").getByRole("status")).toHaveText(
    "Ticket linked.",
  );
  const reply = page.getByRole("textbox", { name: "Reply", exact: true });
  await reach(reply);
  await keyboard.type("Ready to check");
  await press("Enter");
  await expect(reply).toBeFocused();
  await expect(
    page.getByRole("region", { name: "Thread of PAY-2" }),
  ).toContainText("Ready to check");
  await expect(page.getByRole("log", { name: "Your actions" })).toContainText(
    "Message sent.",
  );
  await enter(link("Next ticket"), true);
  await expect(heading("First")).toBeFocused();
  await expect(heading("First")).toHaveAccessibleDescription("4 of 4");
  await enter(link("Checkout"), true);
  await expect(list.getByRole("link", { name: /PAY-1 First/ })).toBeFocused();

  // Bo changes the row under Ana's keyboard, then the card under her menu.
  const address = `/workspaces/${workspace}/tickets/${first}`;
  await bo.ask("PATCH", address, { status: "done" });
  await expect(list.getByRole("link", { name: /PAY-3 Third/ })).toBeFocused();
  await expect(
    list.getByRole("status").filter({ hasText: "PAY-1 is in Done" }),
  ).toContainText("no longer appears in this list");
  const board = ways(ana, "View").getByRole("link", { name: "Board" });
  await enter(board, true);
  await expect(board).toBeFocused();
  await enter(button("Move PAY-1"));
  await press("ArrowDown");
  await expect(button("Backlog")).toBeFocused();
  await bo.ask("PATCH", address, { status: "todo", priority: "urgent" });
  const one = page.locator("[data-ticket]", { hasText: "First" });
  await expect(one).toContainText("Urgent");
  await expect(button("Backlog")).toBeFocused();
  await press("Escape");
  await expect(one).toBeFocused();

  // Refuse one move. Retrying from the same control reaches the server.
  let refuse = true;
  await page.route(/\/tickets\/[^/]+$/, (route) => {
    if (!refuse || route.request().method() !== "PATCH")
      return route.fallback();
    refuse = false;
    return route.fulfill({
      status: 409,
      json: { code: "changed_meanwhile", message: "This ticket changed." },
    });
  });
  const move = button("Move PAY-2");
  await enter(move);
  await press("ArrowDown");
  await press("ArrowDown");
  await press("Enter");
  await expect(page.locator("[data-ticket]").getByRole("alert")).toContainText(
    "This ticket changed.",
  );
  await expect(move).toBeFocused();
  await press("Enter");
  await press("ArrowDown");
  await expect(button("Todo")).toBeFocused();
  await press("ArrowDown");
  await expect(button("In progress")).toBeFocused();
  await press("Enter");
  const column = page.getByRole("region", { name: "In progress", exact: true });
  await expect(
    column.locator("[data-ticket]", { hasText: "Second" }),
  ).toBeFocused();
  const said = page.locator(".board-said");
  await expect(said).toHaveText("PAY-2 is now in In progress, 1 of 1.");
  await enter(button("Add a ticket to In progress"), true);
  const title = page.getByLabel("New ticket in In progress");
  await expect(title).toBeFocused();
  await keyboard.type("Check accounts");
  await press("Enter");
  await expect(said).toHaveText("PAY-6 was added to In progress.");
  await expect(title).toBeFocused();
  await press("Escape");
  await enter(column.getByRole("link", { name: "Check accounts" }));

  const panel = page.getByRole("complementary", { name: "PAY-6" });
  await expect(heading("PAY-6")).toBeFocused();
  const status = panel.getByLabel("Status", { exact: true });
  await reach(status);
  await press("t");
  await expect(status).toHaveValue("todo");
  await expect(status).toHaveAttribute("aria-busy", "false");
  const who = panel.getByLabel("Assignee", { exact: true });
  await expect(who.locator("option", { hasText: "Claude" })).toHaveCount(1);
  await reach(who);
  await press("c");
  await expect(button("Don't start agent")).toBeFocused();
  await enter(button("Start Claude"), true);
  const answer = panel.getByRole("radio", { name: "The older one" });
  await expect(answer).toBeVisible({ timeout: 30000 });
  await reach(answer);
  await press("Space");
  await expect(answer).toBeChecked();
  await enter(button("Answer Claude"));
  await expect(panel.getByText("You answered: The older one")).toBeFocused();
  laptop.letAgentFinish();
  const read = panel.getByRole("link", { name: "Read the changes" });
  await expect(read).toBeVisible({ timeout: 30000 });
  await enter(read);
  await expect(list).toContainText("retry.txt");
  await enter(button("Accept result"));
  await expect(button("Don't accept yet")).toBeFocused();
  await enter(
    page
      .getByRole("group", { name: /^Accept the result/ })
      .getByRole("button", { name: "Accept result" }),
    true,
  );
  await expect(heading("Accepted by Ana")).toBeFocused();
});
