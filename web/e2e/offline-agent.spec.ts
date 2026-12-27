import { expect } from "@playwright/test";
import { connectComputer, createAgent } from "./agentPages";
import { agentTeam, approve, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import { main, openProject, startProject, title } from "./ticketing";

test("an offline computer is named before starting, on the ticket and on the board", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(open, laptop);
  const away = "Ana's computer has been offline since";
  await title(ana).fill("Refund twice");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Refund twice")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  const question = ana.page.getByRole("group", {
    name: "Start Claude on PAY-1?",
  });
  await expect(question).toContainText(away);
  await ana.button("Don't start agent").press("Enter");
  await expect(question).toBeHidden();
  await expect(work(ana)).toHaveCount(0);
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await expect(question).toContainText(away);
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("Waiting");
  await expect(main(ana)).toContainText(away);

  await openProject(bo);
  await bo.page.getByRole("link", { name: "Board", exact: true }).click();
  const card = bo.page.locator("[data-ticket]", { hasText: "Refund twice" });
  await expect(card).toContainText(away);
  await expect(card).toContainText("New runs wait.");
  await laptop.run();
  await expect(card).not.toContainText(away, { timeout: 30_000 });
  await expect(card).toBeVisible();
});

test("a card that is already marked follows the computer", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  laptop.letAgentAsk();
  const { ana } = await agentTeam(open, laptop);
  await laptop.run();
  await title(ana).fill("Merge accounts");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Merge accounts")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("Which account should win?", {
    timeout: 30_000,
  });
  await openProject(ana);
  await ana.page.getByRole("link", { name: "Board", exact: true }).click();
  const card = ana.page.locator("[data-ticket]", { hasText: "Merge accounts" });
  const away = "Ana's computer has been offline since";
  await expect(card).toContainText("Needs you");
  await expect(card).not.toContainText(away);
  await laptop.close();
  await expect(card).toContainText(away, { timeout: 30_000 });
  await expect(card).toContainText("Needs you");
  await laptop.run();
  await expect(card).not.toContainText(away, { timeout: 30_000 });
  await expect(card).toContainText("Needs you");
});

test("Bo answers while Ana's computer is offline and Ana sees who answered", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  const laptop = newRunner();
  laptop.letAgentAsk();
  await laptop.connectClaude();
  await connectComputer(ana, laptop);
  await createAgent(ana, "Claude");
  await ana.page.getByLabel("Share with").selectOption("Bo");
  await ana.button("Share agent").click();
  await expect(main(ana)).toContainText("Bo can use Claude now.");
  await startProject(ana);
  await approve(laptop);
  await title(ana).fill("Merge accounts");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Merge accounts")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await expect(ana.heading("Start Claude on PAY-1?")).toBeVisible();
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("Which account should win?", {
    timeout: 30_000,
  });
  await laptop.close();
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Merge accounts" }).click();
  await expect(bo.heading("Merge accounts")).toBeVisible();
  await expect(main(bo)).toContainText("Ana's computer has been offline since");
  await work(bo).getByRole("radio", { name: "The older one" }).check();
  await bo.button("Answer Claude").click();
  await expect(work(ana)).toContainText("Bo answered: The older one");
  await ana.page.getByRole("link", { name: /^Inbox/ }).click();
  await expect(ana.heading("Inbox")).toBeVisible();
  await expect(main(ana)).not.toContainText("Claude needs you");
  await ana.page.getByRole("link", { name: "Done items" }).click();
  await expect(ana.heading("Done")).toBeVisible();
  const row = main(ana).getByRole("listitem").filter({
    hasText: "Bo answered on PAY-1: Merge accounts",
  });
  await row.getByRole("link", { name: "Open run" }).click();
  await expect(ana.heading("Merge accounts")).toBeVisible();
  await expect(work(ana)).toContainText("Bo answered: The older one");
});
