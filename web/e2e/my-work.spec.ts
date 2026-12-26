import { expect } from "@playwright/test";
import { connectComputer, createAgent, fits } from "./agentPages";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import { main, openProject, startProject, title } from "./ticketing";

test("Bo finds the tickets assigned to him under My work, live", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await bo.page.getByRole("link", { name: "My work" }).click();
  await expect(bo.heading("My work")).toBeVisible();
  await expect(bo.heading("Nothing is assigned to you")).toBeVisible();
  await main(bo).getByRole("link", { name: "See all projects" }).click();
  await expect(bo.heading("All projects")).toBeVisible();
  await bo.page.getByRole("link", { name: "My work" }).click();

  const give = async (name: string, priority: string) => {
    await openProject(ana);
    await title(ana).fill(name);
    await ana.button("Create ticket").click();
    await expect(ana.heading(name)).toBeVisible();
    await ana.page.getByLabel("Priority").selectOption(priority);
    await ana.page.getByLabel("Assignee").selectOption("Bo");
  };
  const rows = main(bo).getByRole("listitem");
  await give("Search is slow", "Low");
  await expect(rows).toHaveText([/PAY-1 Search is slow.*Low.*Todo/]);
  await give("Paying fails", "Urgent");
  await expect(rows).toHaveText([/PAY-2 Paying fails.*Urgent/, /PAY-1/]);

  // What someone works on right now stands above what is more important.
  await ana.page.getByLabel("Status").selectOption("Backlog");
  await expect(rows).toHaveText([/PAY-1/, /PAY-2/]);
  await expect(bo.heading("Backlog")).toBeVisible();
  await ana.page.getByLabel("Status").selectOption("In review");
  await expect(rows).toHaveText([/PAY-2/, /PAY-1/]);
  await expect(bo.heading("Working on now")).toBeVisible();

  // On a phone too, and a row leads to its ticket.
  await bo.page.setViewportSize({ width: 360, height: 740 });
  const tooWide = await bo.page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth,
  );
  expect(tooWide, "pixels that stick out").toBeLessThanOrEqual(0);
  await rows.first().getByRole("link").click();
  await expect(bo.heading("Paying fails")).toBeVisible();
  await expect(
    main(bo).getByRole("navigation", { name: "Tickets" }),
  ).toHaveCount(0);
  await bo.page.goBack();
  await expect(rows.first().getByRole("link")).toBeFocused();
  await expect(rows.first()).toBeInViewport();
  await bo.page.keyboard.press("Enter");
  await expect(bo.heading("Paying fails")).toBeVisible();

  // What is done isn't open any more.
  await bo.page.getByLabel("Status").selectOption("Done");
  await openMenu(bo.page);
  await bo.page.getByRole("link", { name: "My work" }).click();
  await expect(rows).toHaveText([/PAY-1/]);
});

test("Ana finds what Claude finished for her under My work, until it's decided", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  const laptop = newRunner();
  await connectComputer(ana, laptop);
  await createAgent(ana, "Claude");
  await startProject(ana);
  expect(
    await laptop.command("allow", "PAY", laptop.newProject("checkout")),
  ).toContain("Allowed.");
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_progress");

  // While Claude works, there is nothing to decide. The result then appears by itself.
  const work = { name: "My work" };
  await ana.page.getByRole("link", work).click();
  await expect(ana.heading("Nothing is assigned to you")).toBeVisible();
  laptop.letAgentFinish();
  await expect(ana.heading("Waiting for your decision")).toBeVisible();
  const row = main(ana).getByRole("listitem");
  await expect(row).toHaveText([/PAY-1 Paying fails.*Finished by Claude/]);
  await expect(ana.heading("Nothing is assigned to you")).toHaveCount(0);
  await ana.page.setViewportSize({ width: 375, height: 800 });
  await fits(ana);

  // Bo didn't start it.
  await bo.page.getByRole("link", work).click();
  await expect(bo.heading("Nothing is assigned to you")).toBeVisible();

  // The row leads to the ticket. Once it's done, nothing waits any more.
  await row.getByRole("link").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  // On a phone, the run is far below the top, so the link leads right to it.
  await expect(
    ana.page.getByRole("link", { name: "Read the changes" }),
  ).toBeInViewport();
  await ana.page.getByLabel("Status").selectOption("Done");
  await openMenu(ana.page);
  await ana.page.getByRole("link", work).click();
  await expect(ana.heading("Nothing is assigned to you")).toBeVisible();
});
