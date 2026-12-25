import { expect } from "@playwright/test";
import { connectComputer, link, openAgents } from "./agentPages";
import { startTeam, test } from "./journey";
import { main, startProject, title } from "./ticketing";

// No release can work with Codex yet. This runner has it switched on, and starts only a pretend one.
test("a ticket goes from start to accepted result with Codex, with one round of feedback", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner({ codex: true });
  laptop.installPretendCodex();
  const { ana } = await startTeam(open);
  await connectComputer(ana, laptop);
  await link(ana, "See all computers").click();
  await expect(main(ana)).toContainText("Codex 0.180.0 is installed.", {
    timeout: 20_000,
  });

  // Now she can choose it. A model of Claude Code doesn't come along.
  await openAgents(ana);
  await link(ana, "Create an agent").click();
  await ana.page.getByLabel("Name").fill("Rex");
  const model = ana.page.getByLabel("Model", { exact: true });
  await model.selectOption("Opus");
  await ana.page.getByLabel("Coding tool").selectOption("Codex");
  await expect(model.locator("option:checked")).toHaveText("Tool's default");
  await model.selectOption("gpt-6.2-sol");
  await ana.button("Create agent").click();
  await expect(ana.heading("Rex Agent")).toBeVisible();
  await expect(main(ana)).toContainText("Codex");

  await startProject(ana);
  const allowed = laptop.newProject("checkout");
  expect(await laptop.command("allow", "PAY", allowed)).toContain("Allowed.");
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Rex");
  await expect(main(ana)).toContainText("Coding tool: Codex. Model: gpt-6.2");
  await ana.button("Start Rex").click();
  const work = ana.page.getByRole("region", { name: "Work by agents" });
  // The computer's owner hasn't allowed Codex, so nothing starts.
  await expect(work).toContainText("workbench-runner rules PAY --change");
  await laptop.allowCodex("PAY");
  await ana.button("Retry with Rex").click();
  await ana.button("Start Rex").click();
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_review");

  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  await ana.page
    .getByLabel("Comment on the whole result")
    .fill("Twice is enough.");
  await ana.button("Add comment").click();
  await ana.button("Send back to Rex").click();
  await ana.button("Send back").click();
  await main(ana).getByRole("link", { name: "See run 3" }).click();
  await expect(work).toContainText("It goes on from run 2");
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_review");
  await main(ana)
    .getByRole("link", { name: "Read the changes" })
    .first()
    .click();
  await expect(main(ana)).toContainText("Try twice");
  await ana.button("Accept result").click();
  await ana.page
    .getByRole("group", { name: /^Accept the result/ })
    .getByRole("button", { name: "Accept result" })
    .click();
  await expect(ana.heading("Accepted by Ana")).toBeVisible();
});
