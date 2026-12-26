import { expect } from "@playwright/test";
import { letUseWorkspace, link, openAgents } from "./agentPages";
import { agentTeam, work } from "./agentRuns";
import { type Open, test } from "./journey";
import type { Person } from "./person";
import type { Runner } from "./runner";
import { description, main, openProject, title } from "./ticketing";

const waiting = (person: Person) =>
  person.page.getByRole("region", { name: "Suggested by agents" });
const start = "a".repeat(9999);

async function linkedTickets(open: Open, laptop: Runner) {
  const team = await agentTeam(open, laptop);
  const { ana } = team;
  await letUseWorkspace(ana, "Claude");
  for (const name of ["Refund", "Receipt", "Checkout fails"]) {
    await openProject(ana);
    await title(ana).fill(name);
    if (name === "Refund") await description(ana).fill(`${start}b`);
    await ana.button("Create ticket").click();
    await expect(ana.heading(name)).toBeVisible();
  }
  for (const [number, name] of [
    ["PAY-1", "Refund"],
    ["PAY-2", "Receipt"],
  ] as const) {
    await ana.button("Link a ticket").click();
    await ana.page.getByLabel("This ticket").selectOption("is related to");
    await ana.page.getByLabel("Which ticket").fill(number);
    await ana.button("Find").click();
    await ana.button(`Link ${name}`).click();
    await expect(ana.heading("Linked tickets")).toBeFocused();
  }
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await laptop.run();
  await expect(work(ana)).toContainText("It works on this ticket now.");
  return team;
}

test("Ana compares five suggestions at 390 pixels and Bo wins a simultaneous decision", async ({
  open,
  newRunner,
}) => {
  test.slow();
  const laptop = newRunner();
  const { ana, bo } = await linkedTickets(open, laptop);
  const { page } = ana;
  const changes: Record<string, string>[] = [
    { priority: "low" },
    { title: "Refund twice" },
    { status: "done" },
    { description: `${start}c` },
    { priority: "high" },
  ];
  for (const change of changes) {
    expect(
      await laptop.use("suggest_change", { ticket: "PAY-1", ...change }),
    ).toContain("Your suggestion is on the ticket.");
  }
  await laptop.use("suggest_change", {
    ticket: "PAY-2",
    title: "Missing receipt",
  });
  await work(ana).getByText("Claude used the workspace, 6 requests").click();
  await expect(
    work(ana).getByRole("link", { name: "Open PAY-2" }),
  ).toBeVisible();
  await work(ana).getByRole("link", { name: "Open PAY-1" }).first().click();
  const cards = waiting(ana).getByRole("listitem");
  await expect(cards).toHaveCount(5);
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Refund" }).click();
  await expect(waiting(bo).getByRole("listitem")).toHaveCount(5);

  await cards
    .nth(1)
    .getByRole("button", { name: "Accept change" })
    .press("Enter");
  await expect(cards).toHaveCount(4);
  await expect(cards.nth(1)).toBeFocused();
  await expect(cards.nth(1)).toContainText("Status");
  await expect(
    page.getByRole("status").filter({
      hasText: "Accepted Claude’s suggestion for title “Refund twice”.",
    }),
  ).toHaveCount(1);
  await expect(bo.heading("Refund twice")).toBeVisible();
  await bo.page.getByText("History", { exact: true }).click();
  await expect(main(bo)).toContainText(
    "Ana changed the title from “Refund” to “Refund twice”, as the agent Claude suggested",
  );
  await cards
    .nth(1)
    .getByRole("button", { name: "Decline change" })
    .press("Enter");
  await expect(cards).toHaveCount(3);
  await expect(cards.nth(1)).toBeFocused();
  await expect(
    page
      .getByRole("status")
      .filter({ hasText: "Declined Claude’s suggestion for status “Done”." }),
  ).toHaveCount(1);
  await expect(page.getByLabel("Status", { exact: true })).toHaveValue("todo");

  await page.setViewportSize({ width: 390, height: 844 });
  for (const [label, last] of [
    ["Description now", "b"],
    ["Suggested description", "c"],
  ] as const) {
    const area = waiting(ana).getByRole("region", { name: label });
    await expect(area).toHaveText(`${start}${last}`);
    await area.press("End");
    await expect(area).toBeFocused();
    await expect
      .poll(() =>
        area.evaluate((el) => el.scrollHeight - el.clientHeight - el.scrollTop),
      )
      .toBeLessThan(2);
    expect(
      await area.evaluate(
        (el) =>
          el.scrollWidth <= el.clientWidth &&
          el.getBoundingClientRect().right <= innerWidth,
      ),
    ).toBe(true);
  }
  await ana.button("Edit title and description").click();
  await page.getByRole("textbox", { name: "Description" }).fill("Ana's update");
  await ana.button("Save changes").click();
  for (const person of [ana, bo]) {
    const stale = waiting(person)
      .getByRole("listitem")
      .filter({ hasText: "The description changed" });
    await expect(stale).toContainText("You can still decline");
    await expect(
      stale.getByRole("button", { name: "Accept change" }),
    ).toHaveCount(0);
    await expect(
      stale.getByRole("region", { name: "Description now" }),
    ).toHaveText("Ana's update");
  }
  await cards.nth(1).getByRole("button", { name: "Decline change" }).click();
  await expect(cards).toHaveCount(2);
  await expect(cards.last()).toBeFocused();
  await cards.first().getByRole("button", { name: "Decline change" }).click();
  await expect(cards).toHaveCount(1);
  await expect(waiting(bo).getByRole("listitem")).toHaveCount(1);

  // Hold Ana's request until Bo has decided on the same suggestion.
  const held = page.waitForRequest("**/suggestions/*/decision");
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route("**/suggestions/*/decision", async (route) => {
    await wait;
    await route.continue();
  });
  await ana.button("Decline change").press("Enter");
  await held;
  await bo.button("Accept change").click();
  await expect(bo.page.getByLabel("Priority")).toHaveValue("high");
  release();
  await expect(waiting(ana)).toContainText(
    "Someone has already decided about this suggestion.",
  );
  await expect(cards).toHaveCount(0);
  await expect(ana.heading("Refund twice")).toBeFocused();
  await expect(page.getByLabel("Priority")).toHaveValue("high");
  await expect(main(bo)).toContainText(
    "Bo changed the priority from None to High, as the agent Claude suggested",
  );
  laptop.letAgentFinish();
});

test("an earlier run's suggestion needs a separate yes to stop work and others survive archiving", async ({
  open,
  newRunner,
}) => {
  test.slow();
  const laptop = newRunner();
  const { ana, bo } = await linkedTickets(open, laptop);
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-2 Receipt" }).click();
  await expect(bo.heading("Receipt")).toBeVisible();
  const status = bo.page.getByLabel("Status", { exact: true });
  await status.selectOption("In progress");
  await expect(bo.page.getByText("History", { exact: true })).toBeVisible();
  await bo.page.getByText("History", { exact: true }).click();
  await expect(main(bo)).toContainText(
    "Bo changed the status from Todo to In progress",
  );
  await laptop.use("suggest_change", { ticket: "PAY-2", status: "done" });
  await laptop.use("suggest_change", { ticket: "PAY-1", priority: "high" });
  await expect(bo.button("Accept change")).toBeVisible();
  laptop.letAgentFinish();
  await expect(work(ana)).toContainText("It says that it has finished.");
  laptop.keepAgentWorking();

  // A working run puts the ticket back in In progress.
  await status.selectOption("Todo");
  await expect(waiting(bo)).toContainText("The status changed");
  await openProject(ana);
  await main(ana).getByRole("link", { name: "PAY-2 Receipt" }).click();
  await expect(ana.heading("Receipt")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("It works on this ticket now.");
  await expect(waiting(bo)).toContainText(
    "This also stops the agent that works on this ticket.",
  );
  await bo.button("Accept change").click();
  await bo.button("Don't stop Claude").click();
  await expect(work(ana)).toContainText("It works on this ticket now.");
  await expect(status).toHaveValue("in_progress");
  await bo.button("Accept change").click();
  await bo.page
    .getByRole("group", { name: "Stop Claude on PAY-2?" })
    .getByRole("button", { name: "Stop Claude", exact: true })
    .click();
  await expect(status).toHaveValue("done");
  await expect(waiting(bo)).toHaveCount(0);
  await expect(work(ana)).toContainText("Bo stopped it.");

  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Refund" }).click();
  await expect(bo.heading("Refund")).toBeVisible();
  await bo.page.getByLabel("Status", { exact: true }).selectOption("Done");
  await openAgents(ana);
  await link(ana, "Claude").click();
  await ana.button("Archive agent").click();
  await ana.button("Archive agent").click();
  await expect(ana.button("Archive agent")).toBeHidden();
  await bo.page.reload();
  await expect(waiting(bo)).toContainText(
    "Claude Agent suggested this in run 1 of PAY-3",
  );
  await bo.button("Accept change").click();
  await expect(bo.heading("Refund")).toBeFocused();
  await expect(bo.page.getByLabel("Priority")).toHaveValue("high");
  await expect(bo.page.getByLabel("Status", { exact: true })).toHaveValue(
    "done",
  );
});
