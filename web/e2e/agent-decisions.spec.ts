import { expect } from "@playwright/test";
import { connectComputer, createAgent } from "./agentPages";
import { work } from "./agentRuns";
import { type Open, startTeam, test } from "./journey";
import type { Runner } from "./runner";
import { main, startProject, title } from "./ticketing";

async function start(open: Open, laptop: Runner, command = false) {
  const { ana } = await startTeam(open);
  await connectComputer(ana, laptop);
  await createAgent(ana, "Claude");
  await startProject(ana);
  await laptop.connectClaude();
  await laptop.command("allow", "PAY", laptop.newProject("checkout"));
  if (command) {
    await laptop.approveOnPage("PAY");
    laptop.letAgentWant();
  } else await laptop.showChanges("PAY");
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText(
    command ? "pnpm add zod" : "It works on this ticket now.",
    { timeout: 30_000 },
  );
  return ana;
}

test("accepting without a reply checks the result and never accepts by itself", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const ana = await start(open, laptop);
  laptop.letAgentFinish();
  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  await expect(ana.heading("What Claude changed")).toBeVisible();
  let count = 0;
  await ana.page.route(/\/runs\/[^/]+\/accept$/, async (route) => {
    count += 1;
    if (count === 2) await route.fetch();
    await route.abort();
  });
  await ana.button("Accept result").press("Enter");
  const group = ana.page.getByRole("group", { name: /^Accept the result/ });
  const accept = group.getByRole("button", { name: "Accept result" });
  await accept.press("Enter");
  const doubt = main(ana).getByRole("alert").filter({
    hasText: "your decision may not have arrived",
  });
  await expect(doubt).toHaveCount(1);
  expect(count).toBe(1);
  await accept.press("Enter");
  await expect(ana.heading("Accepted by Ana")).toBeVisible();
  await expect(doubt).toHaveCount(0);
  await expect(ana.button("Accept result")).toHaveCount(0);
  await ana.page.reload();
  await expect(ana.heading("Accepted by Ana")).toBeVisible();
  expect(count).toBe(2);
});

test("a stop without a reply clears when the run ends", async ({
  open,
  newRunner,
}) => {
  const ana = await start(open, newRunner());
  await ana.page.setViewportSize({ width: 375, height: 800 });
  await ana.page.route(/\/runs\/[^/]+\/stop$/, (route) => route.abort());
  await ana.button("Stop Claude").press("Enter");
  const doubt = work(ana).getByRole("alert").filter({
    hasText: "your decision may not have arrived",
  });
  await expect(doubt).toHaveCount(1);
  const other = await ana.page.context().newPage();
  await other.goto(ana.page.url());
  await expect(
    other.getByRole("heading", { name: "Paying fails" }),
  ).toBeVisible();
  await other.getByRole("button", { name: "Stop Claude" }).click();
  await expect(work(ana).getByRole("status").first()).toContainText(
    "it was stopped",
  );
  await expect(doubt).toHaveCount(0);
  await expect(ana.button("Stop Claude")).toHaveCount(0);
  await other.close();
});

test("a lost command decision clears when the answer arrives", async ({
  open,
  newRunner,
}) => {
  const ana = await start(open, newRunner(), true);
  let attempts = 0;
  await ana.page.route(/\/runs\/[^/]+\/decision$/, async (route) => {
    attempts += 1;
    if (attempts === 2) await route.fetch();
    await route.abort();
  });
  await ana.button("Allow once").press("Enter");
  const doubt = work(ana).getByRole("alert").filter({
    hasText: "your decision may not have arrived",
  });
  await expect(doubt).toHaveCount(1);
  await expect(doubt).toBeInViewport();
  await expect(ana.button("Refuse")).toBeVisible();
  await ana.button("Allow once").press("Enter");
  await expect(work(ana)).toContainText("Ana allowed: pnpm add zod");
  await expect(doubt).toHaveCount(0);
  await expect(ana.button("Allow once")).toHaveCount(0);
  await expect(ana.button("Refuse")).toHaveCount(0);
  expect(attempts).toBe(2);
});

test("taking a ticket over without a reply looks what became of it", async ({
  open,
  newRunner,
}) => {
  const ana = await start(open, newRunner());
  let sent = 0;
  await ana.page.route(/\/tickets\/[^/]+$/, async (route) => {
    // Without a yes, the server only says that this would stop the agent.
    const request = route.request();
    if (request.method() !== "PATCH" || !request.postDataJSON().stop)
      return route.fallback();
    sent += 1;
    if (sent === 2) await route.fetch();
    await route.abort();
  });
  const assignee = ana.page.getByLabel("Assignee");
  const doubt = main(ana).getByText("your decision may not have arrived");
  await ana.button("Assign to me").click();
  await ana.page
    .getByRole("group", { name: "Stop Claude on PAY-1?" })
    .getByRole("button", { name: /^Stop/ })
    .click();
  await expect(doubt).toHaveCount(1);
  await expect(main(ana).getByText("may have been saved")).toHaveCount(0);
  expect(sent).toBe(1);
  await ana.button("Try again").click();
  await ana.page
    .getByRole("group", { name: "Stop Claude on PAY-1?" })
    .getByRole("button", { name: /^Stop/ })
    .click();
  await expect(work(ana)).toContainText("Ana stopped it.");
  await expect(doubt).toHaveCount(0);
  await expect(assignee.locator("option:checked")).toContainText("Ana");
  expect(sent).toBe(2);
});
