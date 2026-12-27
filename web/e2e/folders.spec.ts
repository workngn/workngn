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
  await expect(main(bo)).toContainText(
    "the top folder of Web app's main Git copy",
  );
  await expect(main(bo)).toContainText("workngn-runner allow APP .");
  await expect(bo.button("Copy the command").last()).toBeVisible();
  await openAgents(ana);
  await link(ana, "Claude").click();
  await expect(ana.heading("Approved folders")).toBeVisible();
  const ask = "Ask Bo to approve a folder for your project.";
  await expect(main(ana)).toContainText(ask);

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

  const remove = bo.button("Remove the folder for APP");
  await remove.click();
  await expect(bo.button("Keep approval")).toBeFocused();
  await expect(main(bo)).toContainText(
    "Working runs stop and waiting runs still need approval",
  );
  await expect(main(bo)).toContainText("The files stay on the computer.");
  await fits(bo);
  await bo.page.keyboard.press("Escape");
  await expect(remove).toBeFocused();
  await expect(main(bo)).toContainText("APP Web app");
  await remove.click();
  await expect(bo.button("Remove approval")).toHaveClass(/w-button-danger/);
  await bo.button("Remove approval").click();
  await expect(main(bo)).toContainText("No new work starts in web-app.");
  await expect(bo.heading("Approved folders")).toBeFocused();
  const notice = main(bo)
    .locator('[aria-live="polite"]')
    .getByText("No new work starts in web-app.", { exact: true });
  await expect(notice).toHaveCount(1);
  await runner.shows("The folder for APP was removed on the page");
  await expect(main(ana)).toContainText(ask);
  expect(await runner.command("folders")).toContain("No folder is allowed");
  await expect(notice).toBeVisible();

  // While the computer is offline, the page says that it still has to hear it.
  await runner.command("allow", "APP", folder);
  await expect(remove).toBeVisible();
  await expect(main(bo)).not.toContainText("No new work starts in web-app.");
  await runner.close();
  await bo.button("Remove the folder for APP").click();
  await bo.button("Remove approval").click();
  await expect(main(ana)).toContainText("The computer confirms it");
  await expect(notice).toBeVisible();
  await runner.run();
  await expect(main(ana)).toContainText(ask);
});

test("on a computer with Workngn Beta, the commands name its runner", async ({
  open,
  newRunner,
}) => {
  const { bo } = await startTeam(open);
  // The runner of these tests is no beta. The server's own tests cover what it says about one.
  await bo.page.route("**/api/v1/health", async (route) => {
    const response = await route.fetch();
    const health = { ...(await response.json()), version: "0.1.0-beta.3" };
    await route.fulfill({ response, json: health });
  });
  await bo.page.route("**/computers", async (route) => {
    const response = await route.fetch();
    const { computers } = await response.json();
    const beta = computers.map((one: object) => ({ ...one, channel: "beta" }));
    await route.fulfill({ response, json: { computers: beta } });
  });
  await link(bo, "All projects").click();
  await bo.button("Create project").click();
  await bo.page.getByLabel("Name").fill("Web app");
  await bo.page.getByLabel("Prefix").fill("APP");
  await bo.page.getByLabel("Home channel").selectOption("# general");
  await bo.button("Create project").click();
  await expect(bo.heading("Web app")).toBeVisible();

  await link(bo, "Computers").click();
  await link(bo, "Connect a computer").click();
  await expect(main(bo)).toContainText("workngn-runner-beta connect http");
  await expect(main(bo)).toContainText(
    "With Workngn or Workngn Canary, the command begins with workngn-runner or workngn-runner-canary.",
  );
  const runner = newRunner();
  await runner.connectClaude(); // without one, the steps say to install it first
  await connectComputer(bo, runner);
  await createAgent(bo, "Claude");
  const approve = main(bo).getByText("workngn-runner-beta allow APP .");
  await expect(approve).toHaveCount(2); // in the steps, and below the folders
  await expect(main(bo)).not.toContainText("workngn-runner allow");
});
