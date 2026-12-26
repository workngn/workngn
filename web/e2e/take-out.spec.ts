import { expect } from "@playwright/test";
import { fits, link, main, openAgents } from "./agentPages";
import { agentTeam, work } from "./agentRuns";
import { test } from "./journey";
import { openProject, title } from "./ticketing";

test("Ana takes a password in her agent's instructions out of its earlier runs", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(open, laptop);
  const words = "The password is hunter2";
  await openAgents(ana);
  await link(ana, "Claude").click();
  await link(ana, "Edit agent").click();
  await ana.page.getByRole("textbox", { name: "Instructions" }).fill(words);
  await ana.button("Save changes").click();
  await expect(main(ana)).toContainText("You changed Claude.");

  await openProject(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await laptop.run();
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await work(bo).getByText("What Claude received").click();
  await expect(work(bo).getByText(words)).toBeVisible();

  // While the run works, the text stays.
  await openAgents(ana);
  await link(ana, "Claude").click();
  const take = ana.button("Delete instructions from earlier runs");
  await take.click();
  await expect(ana.button("Keep them")).toBeFocused();
  await expect(main(ana)).toContainText(
    "Delete the instructions of Claude from all its earlier runs for everyone? You can't undo this.",
  );
  await take.click();
  await expect(main(ana)).toContainText("This agent has a run that isn't over");
  await expect(work(bo).getByText(words)).toBeVisible();

  laptop.letAgentFinish();
  await expect(work(bo)).toContainText("It says that it has finished.");
  await ana.button("Keep them").click();
  await expect(take).toBeFocused();
  await take.click();
  await fits(ana);
  await take.click();
  await expect(main(ana)).toContainText(
    "The instructions are deleted from all earlier runs.",
  );
  await expect(take).toBeFocused();

  // Bo's open page hears it, and still shows everything else.
  await expect(work(bo)).toContainText(
    "Ana deleted these instructions from earlier runs on",
  );
  await expect(work(bo).getByText(words)).toHaveCount(0);
  await expect(work(bo).getByText("Paying fails").first()).toBeVisible();

  // Bo can read the agent's page, but not take anything out.
  await openAgents(bo);
  await link(bo, "Claude").click();
  await expect(main(bo)).toContainText(words); // the agent keeps what it has now
  await expect(bo.button("Delete instructions from earlier runs")).toHaveCount(
    0,
  );
});
