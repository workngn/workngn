import { renameSync } from "node:fs";
import { expect } from "@playwright/test";
import { agentTeam, work } from "./agentRuns";
import { test } from "./journey";
import { main, title } from "./ticketing";

test("the starter can see who can fix a moved folder", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop, false);
  const project = laptop.newProject("checkout");
  expect(await laptop.command("allow", "PAY", project)).toContain("Allowed.");
  await title(ana).fill("Check totals");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Check totals")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("Waiting");
  renameSync(project, `${project}-moved`);
  await laptop.run();
  await expect(work(ana)).toContainText(
    "The computer's owner can check the project's folder and approve it again. Then retry.",
    { timeout: 30_000 },
  );
  await ana.page.getByRole("link", { name: /^Inbox/ }).click();
  await expect(ana.heading("Inbox")).toBeVisible();
  await expect(main(ana)).toContainText("Claude failed on PAY-1: Check totals");
});
