import { expect } from "@playwright/test";
import { fits, link, main, openAgents } from "./agentPages";
import { agentTeam, work } from "./agentRuns";
import { test } from "./journey";
import { openMenu } from "./menu";
import { openProject, title } from "./ticketing";

test("compare two new results with the first and recover its instructions", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(open, laptop);
  const { page } = ana;
  await openMenu(page);
  await link(ana, "Skills").click();
  await link(ana, "Write a skill").click();
  await page.getByLabel("Name").fill("tests");
  await page.getByLabel("When to use it").fill("Before you commit.");
  await page.getByLabel("Instructions").fill("Run all tests.");
  await ana.button("Save skill").click();
  await expect(main(ana)).toContainText("You wrote tests.");

  const first = "Check the refund.";
  const changed = "Check the receipt too.";
  const instructions = page.getByLabel("Instructions", { exact: true });
  const model = page.getByLabel("Model", { exact: true });
  const save = async (words: string, choice: string) => {
    await instructions.fill(words);
    await model.selectOption(choice);
    await ana.button("Save changes").click();
    await expect(main(ana)).toContainText("You changed Claude.");
  };
  await openAgents(ana);
  await link(ana, "Claude").click();
  await page.getByLabel("Share with").selectOption("Bo");
  await ana.button("Share agent").click();
  await expect(main(ana)).toContainText("Bo can use Claude now.");
  await link(ana, "Edit agent").click();
  await save(first, "Haiku");

  await openAgents(bo);
  await link(bo, "Claude").click();
  await expect(main(bo)).toContainText(first);
  await expect(main(bo)).toContainText("Only Ana can edit this agent.");
  await expect(link(bo, "Edit agent")).toHaveCount(0);
  await bo.page.clock.install();
  await bo.page.clock.fastForward(60 * 60 * 1000);

  const start = async (name: string) => {
    await openProject(ana);
    await title(ana).fill(name);
    await ana.button("Create ticket").click();
    // The list of tickets has an assignee to choose too.
    await expect(page.getByRole("heading", { name, level: 1 })).toBeVisible();
    await page.getByLabel("Assignee").selectOption("Claude");
    await ana.button("Start Claude").click();
  };
  await start("Refund twice");
  await laptop.showChanges("PAY");
  await laptop.run();
  await expect(work(ana).getByRole("log")).toContainText("go test ./...");
  laptop.letAgentFinish();
  const status = page.getByLabel("Status");
  await expect(status).toHaveValue("in_review");
  const received = work(ana).locator("details", {
    has: page.locator("summary", { hasText: "What Claude received" }),
  });
  const read = async (words: string, choice: string) => {
    await expect(
      work(ana).getByRole("region", { name: "Claude says" }).first(),
    ).toContainText("Changed: Paying is tried again.");
    const sent = received.first();
    await sent.getByText("What Claude received").click();
    await expect(sent).toContainText(words);
    await expect(sent).toContainText(choice);
    return sent;
  };
  await read(first, "Haiku");
  const reply = page.getByLabel("Reply", { exact: true });
  await reply.fill("Still comparing.");
  const view = link(ana, "View agent");
  await view.press("Enter");
  await expect(main(ana)).toContainText(first);
  await link(ana, "Edit agent").click();
  await instructions.fill(changed);
  await expect(main(ana)).toContainText("New runs use these instructions");
  const back = link(ana, "Back to run 1");
  await back.press("Enter");
  await expect(work(ana).locator("ol.ticket-runs > li").first()).toBeFocused();
  await expect(reply).toHaveValue("Still comparing.");
  await view.click();
  await link(ana, "See your changes").click();
  await expect(instructions).toHaveValue(changed);
  await save(changed, "Sonnet");
  await expect(main(bo)).toContainText(changed);
  await expect(main(bo)).not.toContainText(first);
  await page.getByLabel("Give a skill").selectOption("tests");
  await ana.button("Read it").click();
  await ana.button("Give it to Claude").click();
  await expect(main(ana)).toContainText("Claude has version 1 of tests.");
  await page.setViewportSize({ width: 375, height: 800 });
  await fits(ana);
  await back.click();
  await expect(reply).toHaveValue("Still comparing.");
  await fits(ana);
  await page.setViewportSize({ width: 1280, height: 800 });

  await link(ana, "Read the changes").click();
  await page.getByLabel("Comment on the whole result").fill("Try again.");
  await ana.button("Add comment").click();
  await ana.button("Send back to Claude").click();
  await ana.button("Send back").click();
  await link(ana, "See run 2").click();
  await expect(status).toHaveValue("in_review");
  await expect(await read(changed, "Sonnet")).toContainText(
    "Skill tests, version 1",
  );
  await start("Refund once");
  await expect(status).toHaveValue("in_review");
  await expect(await read(changed, "Sonnet")).toContainText(
    "Skill tests, version 1",
  );

  for (const words of ["Check the total.", "Check the date."]) {
    await view.click();
    await link(ana, "Edit agent").click();
    await save(words, "Opus");
    await expect(main(bo)).toContainText(words);
    await back.click();
  }
  await openProject(ana);
  await page.getByRole("link", { name: "Refund twice" }).first().click();
  await expect(work(ana)).toContainText("Run 2");
  await page.goto(`${page.url().split("#")[0]}#run-1`);
  await expect(work(ana).locator(".ticket-runs > li").last()).toBeFocused();
  const old = received.last();
  await old.getByText("What Claude received").click();
  await expect(old).toContainText("Haiku");
  await expect(old).not.toContainText("Skill tests");
  const copy = await old.getByText(first, { exact: true }).innerText();
  await view.last().click();
  await link(ana, "Edit agent").click();
  await save(copy, "Haiku");
  await expect(main(bo)).toContainText(first);
  await back.click();
  await reply.fill("I restored the refund instructions for new runs.");
  await ana.button("Send").click();
  await expect(main(ana)).toContainText("I restored the refund instructions");
});
