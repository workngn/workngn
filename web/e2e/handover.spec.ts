import { expect } from "@playwright/test";
import {
  connectComputer,
  createAgent,
  link,
  main,
  openAgents,
} from "./agentPages";
import { approve, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import { startProject, title } from "./ticketing";

test("a new owner can find and reassign a departing owner's agent ticket", async ({
  open,
  newRunner,
}) => {
  test.setTimeout(60_000);
  const { ana, bo } = await startTeam(open);
  const laptop = newRunner();
  await laptop.connectClaude();
  await connectComputer(ana, laptop);
  await createAgent(ana, "Scout");
  await startProject(ana);
  await approve(laptop);
  await laptop.close();
  await title(ana).fill("Check the order");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Check the order")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Scout");
  await ana.button("Start Scout").click();
  await expect(
    ana.page.getByLabel("Assignee").locator("option:checked"),
  ).toHaveText("Scout");
  const offline = "Ana's computer has been offline since";
  await expect(work(ana)).toContainText("Waiting");
  await expect(main(ana)).toContainText(offline);

  await link(ana, "Members").click();
  await expect(ana.heading("Members")).toBeVisible();
  await ana.button("Make owner Bo").click();
  await expect(ana.button("Keep Bo as a member")).toBeFocused();
  await ana.button("Make owner Bo").click();
  await expect(main(ana)).toContainText("You made Bo an owner.");

  await link(bo, "Workspace settings").click();
  await expect(bo.heading("Workspace settings")).toBeVisible();
  await expect(link(bo, "Download export")).toBeVisible();
  await main(bo).getByRole("link", { name: "AI help" }).click();
  await expect(bo.heading("AI help")).toBeVisible();
  await link(bo, "Workspace settings").click();
  await expect(bo.heading("Workspace settings")).toBeVisible();
  await link(bo, "Connected tools").click();
  await expect(bo.heading("Connected tools")).toBeVisible();
  await link(bo, "Skills").click();
  await expect(bo.heading("Skills")).toBeVisible();
  await link(bo, "Computers").click();
  await expect(bo.heading("Computers")).toBeVisible();
  await openAgents(bo);
  await expect(link(bo, "Scout")).toBeVisible();
  await link(bo, "Members").click();
  await expect(bo.heading("Members")).toBeVisible();
  await bo.button("Remove Ana").click();
  const impact =
    "1 computer disconnects. 1 agent stops taking work. 1 invite link stops working.";
  await expect(main(bo)).toContainText(impact);
  await bo.page.keyboard.press("Escape");
  await expect(bo.button("Remove Ana")).toBeFocused();

  await ana.button("Leave workspace").click();
  await expect(ana.button("Stay in Acme")).toBeFocused();
  await expect(main(ana)).toContainText(impact);
  await ana.button("Leave workspace").click();
  await expect(ana.heading("Welcome, Ana")).toBeVisible();

  await bo.page.reload();
  await expect(bo.heading("Members")).toBeVisible();
  // Alone, nobody is told to look for another owner.
  await expect(bo.page.locator(".members > li")).toHaveCount(1);
  await expect(main(bo)).not.toContainText("make someone else an owner first");
  await expect(bo.button("Leave workspace")).toHaveCount(0);
  await expect(bo.heading("Invite links")).toHaveCount(0);
  await expect(main(bo)).toContainText("all links stop working");
  await link(bo, "Computers").click();
  await expect(bo.heading("Computers")).toBeVisible();
  await expect(main(bo)).toContainText("Its owner left the workspace.");
  await openAgents(bo);
  await bo.button("Show archived agents (1)").click();
  await expect(main(bo)).toContainText("Give its tickets to somebody else");
  await link(bo, "Scout").click();
  await expect(bo.heading("Scout Agent")).toBeVisible();
  await expect(main(bo)).toContainText("Its owner left the workspace.");
  await bo.page.getByRole("link", { name: /^Inbox/ }).click();
  await expect(main(bo)).toContainText(
    "Ana left. 1 open ticket needs somebody else",
  );
  const tickets = link(bo, "Open tickets");
  await expect(tickets).toHaveCount(1);
  await tickets.click();
  await expect(bo.heading("Tickets to reassign")).toBeVisible();
  const list = bo.page.url();
  await main(bo)
    .getByRole("link", { name: /PAY-1 Check the order/ })
    .click();
  await expect(bo.heading("Check the order")).toBeVisible();
  const assignee = bo.page.getByLabel("Assignee");
  await expect(assignee.locator("option:checked")).toHaveText(
    "Scout (archived)",
  );
  await expect(main(bo)).toContainText("The agent's owner left the workspace.");
  await expect(main(bo)).not.toContainText(offline);
  // A run that waited ends by itself. The server looks every few seconds.
  await expect(work(bo)).toContainText("archived", { timeout: 20_000 });
  const saved = bo.page.waitForResponse(
    (response) =>
      response.request().method() === "PATCH" &&
      response.url().includes("/tickets/"),
  );
  await assignee.selectOption("Bo");
  expect((await saved).ok()).toBe(true);
  await bo.page.goto(list);
  await expect(main(bo)).toContainText("No tickets need somebody else.");
});
