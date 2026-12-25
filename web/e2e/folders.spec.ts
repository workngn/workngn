import { expect } from "@playwright/test";
import {
  connectComputer,
  createAgent,
  fits,
  link,
  main,
  openAgents,
} from "./agentPages";
import { startTeam, test } from "./journey";

test("Bo approves a folder on his computer, and removes it on the page", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await link(ana, "All projects").click();
  await ana.button("Create project").click();
  await ana.page.getByLabel("Name").fill("Web app");
  await ana.page.getByLabel("Prefix").fill("APP");
  await ana.page.getByLabel("Home channel").selectOption("# general");
  await ana.button("Create project").click();
  await expect(ana.heading("Web app")).toBeVisible();

  const runner = newRunner();
  await connectComputer(bo, runner);
  await createAgent(bo, "Claude");
  await expect(main(bo)).toContainText("None yet.");
  await expect(main(bo)).toContainText("workbench-runner allow APP .");
  await expect(bo.button("Copy the command").last()).toBeVisible();
  await openAgents(ana);
  await link(ana, "Claude").click();
  await expect(ana.heading("Approved folders")).toBeVisible();

  const folder = runner.newProject("web-app");
  // The runner stays online in the first window.
  expect(await runner.command("allow", "app", folder)).toContain("Allowed.");
  for (const person of [ana, bo]) {
    await expect(main(person)).toContainText("APP Web app");
    await expect(main(person)).toContainText("web-app");
    await expect(main(person)).not.toContainText(folder); // not the whole path
  }
  await expect(main(ana).getByRole("button")).toHaveCount(0);
  await fits(bo);

  await bo.button("Remove the folder for APP").click();
  await expect(main(bo)).toContainText("No new work starts in web-app.");
  await expect(bo.heading("Approved folders")).toBeFocused();
  await runner.shows("The folder for APP was removed on the page");
  await expect(main(ana)).toContainText("None yet.");
  expect(await runner.command("folders")).toContain("No folder is allowed");

  // While the computer is offline, the page says that it still has to hear it.
  await runner.command("allow", "APP", folder);
  await runner.close();
  await bo.button("Remove the folder for APP").click();
  await expect(main(ana)).toContainText("The computer confirms it");
  await runner.run();
  await expect(main(ana)).toContainText("None yet.");
});
