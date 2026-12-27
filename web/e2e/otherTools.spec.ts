import { expect } from "@playwright/test";
import { connectComputer, fits, link, openAgents } from "./agentPages";
import { startTeam, test } from "./journey";
import { startLocalModel } from "./localModel";
import type { Person } from "./person";
import type { Runner } from "./runner";
import { main, startProject, title } from "./ticketing";

// No release can work with these tools yet. These runners have one switched on, and start only a pretend one.

test("a ticket goes from start to accepted result with Codex, with one round of feedback", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner({ other: "codex" });
  laptop.installPretendCodex();
  const { ana } = await startTeam(open);
  await connectComputer(ana, laptop);
  await link(ana, "See all computers").click();
  await expect(main(ana)).toContainText(
    "Codex 0.180.0 is installed, but not connected.",
    { timeout: 20_000 },
  );

  // The form says where it's connected, and hears of it while it's open. A model of Claude Code doesn't come along.
  await openAgents(ana);
  await link(ana, "Create an agent").click();
  await ana.page.getByLabel("Name").fill("Rex");
  await expect(main(ana)).toContainText("Codex isn't connected on");
  await expect(
    ana.page.getByRole("option", { name: "Codex (not connected)" }),
  ).toBeDisabled();
  await connectTool(laptop);
  await expect(main(ana)).not.toContainText("isn't connected", {
    timeout: 20_000,
  });
  const model = ana.page.getByLabel("Model", { exact: true });
  await model.selectOption("Opus");
  await ana.page.getByLabel("Coding tool").selectOption("Codex");
  await expect(model.locator("option:checked")).toHaveText("Tool's default");
  await model.selectOption("gpt-6.2-sol");
  await ana.button("Create agent").click();
  await expect(ana.heading("Rex Agent")).toBeVisible();
  await expect(main(ana)).toContainText("Codex");
  await expect(ana.heading("Connected tools")).toHaveCount(0); // the workspace has none
  const tools = "**/agents/*/tools";
  await ana.page.route(tools, (route) =>
    route.fulfill({
      json: {
        tools: [
          { id: "s", name: "Sentry", address: "", on: false, actions: [] },
        ],
      },
    }),
  );
  await ana.page.reload();
  await expect(ana.heading("Connected tools")).toBeVisible();
  await expect(main(ana)).toContainText("Codex can't use connected tools.");
  await expect(ana.page.getByLabel("Let it use Sentry")).toHaveCount(0);
  await ana.page.unroute(tools);
  await wholeTicket(ana, laptop, "Coding tool: Codex. Model: gpt-6.2");
});

test("the same with OpenCode, and a model on the person's own computer", async ({
  open,
  newRunner,
}) => {
  const model = await startLocalModel();
  try {
    const laptop = newRunner({ other: "opencode" });
    laptop.installPretendOpenCode();
    const { ana } = await startTeam(open);
    await connectComputer(ana, laptop);
    await link(ana, "See all computers").click();
    // Without a model, nothing could answer it.
    await expect(main(ana)).toContainText("We found OpenCode.", {
      timeout: 20_000,
    });
    expect(await laptop.command("check")).toContain(
      "Found OpenCode. Choose an AI service for it: workngn-runner opencode <address> <model>",
    );
    expect(
      await laptop.command("opencode", model.address, "coder:7b"),
    ).toContain("Saved.");
    await ana.page.getByRole("button", { name: /^Check again/ }).click();
    await connectTool(laptop);
    await expect(main(ana)).toContainText("OpenCode 2.6.7 is installed.", {
      timeout: 20_000,
    });

    await openAgents(ana);
    await link(ana, "Create an agent").click();
    await ana.page.getByLabel("Name").fill("Rex");
    const choice = ana.page.getByLabel("Model", { exact: true });
    await choice.selectOption("Opus");
    await ana.page.getByLabel("Coding tool").selectOption("OpenCode");
    await expect(choice.locator("option")).toHaveText(["Tool's default"]);
    await ana.button("Create agent").click();
    await expect(ana.heading("Rex Agent")).toBeVisible();
    await wholeTicket(ana, laptop, "Coding tool: OpenCode. Model: Tool's");
    expect(model.asked).toEqual(["coder:7b, no key", "coder:7b, no key"]);
  } finally {
    await model.close();
  }
});

test("the same with Kimi, which says plainly what happens with what it reads", async ({
  open,
  newRunner,
}) => {
  const training =
    "What you send may be used to improve and train the services of Moonshot AI.";
  const laptop = newRunner({ other: "kimi" });
  laptop.installPretendKimi();
  const { ana } = await startTeam(open);
  await connectComputer(ana, laptop);
  await link(ana, "See all computers").click();
  await connectTool(laptop);
  await expect(main(ana)).toContainText("Kimi 2.11.0 is installed.", {
    timeout: 20_000,
  });

  await openAgents(ana);
  await link(ana, "Create an agent").click();
  await ana.page.getByLabel("Name").fill("Rex");
  await expect(main(ana)).not.toContainText(training);
  await ana.page.getByLabel("Coding tool").selectOption("Kimi");
  await expect(main(ana)).toContainText(training);
  await ana.page.getByLabel("Model", { exact: true }).selectOption("kimi-k3");
  await ana.button("Create agent").click();
  await expect(ana.heading("Rex Agent")).toBeVisible();
  await wholeTicket(ana, laptop, "Coding tool: Kimi. Model: kimi-k3", training);
});

/** This runner may start no Claude Code here, so it asks only about the other tool. */
async function connectTool(laptop: Runner) {
  expect(await laptop.command("coding-tools", "connect")).toContain(
    "Connected: ",
  );
}

/** A ticket of the agent Rex from its start to the accepted result, with one round of feedback. */
async function wholeTicket(
  ana: Person,
  laptop: Runner,
  words: string,
  warning = "",
) {
  test.slow();
  await startProject(ana);
  const allowed = laptop.newProject("checkout");
  expect(await laptop.command("allow", "PAY", allowed)).toContain("Allowed.");
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  const codex = words.includes("Codex");
  if (codex) {
    await ana.page.getByLabel("Status").selectOption("Backlog");
    await expect(ana.button("Start agent…")).toHaveCount(0);
  }
  await ana.page.getByLabel("Assignee").selectOption("Rex");
  if (codex) {
    const start = ana.button("Start agent…");
    await expect(start).toBeVisible();
    for (const width of [1280, 375]) {
      await ana.page.setViewportSize({ width, height: 812 });
      await start.scrollIntoViewIfNeeded();
      await fits(ana);
      if (process.env.PICTURES)
        await ana.page.screenshot({
          path: `${process.env.PICTURES}/backlog-${width}.png`,
          animations: "disabled",
        });
    }
    await start.press("Enter");
  }
  await expect(main(ana)).toContainText(words);
  await expect(main(ana)).toContainText(warning);
  const terminal = main(ana).getByText("Codex terminal commands", {
    exact: true,
  });
  if (words.includes("Codex")) {
    const approval = main(ana).getByText(/Approve ticket/);
    await expect(approval).toBeVisible();
    for (const text of [
      "This Computer",
      "Check programs",
      "Coding tools",
      "PAY-1",
      "one run at a time",
      "30 minutes",
      "may use credits",
      "approve it again",
      "can’t check or grant approval",
      "Feedback uses the same session",
    ]) {
      await expect(approval).toContainText(text);
    }
    await ana.page.setViewportSize({ width: 375, height: 812 });
    const approve = main(ana).getByText("workngn-runner codex-approve PAY-1", {
      exact: true,
    });
    await expect(approve).toBeHidden();
    await terminal.press("Enter");
    await expect(approve).toBeVisible();
    await expect(main(ana)).toContainText("workngn-runner codex-sign-in PAY-1");
    await expect(main(ana)).toContainText("workngn-runner codex-forget");
    await fits(ana);
    await terminal.press("Enter");
    await expect(approve).toBeHidden();
    await fits(ana);
  } else {
    await expect(terminal).toHaveCount(0);
    await expect(main(ana)).not.toContainText("codex-sign-in");
    await expect(main(ana)).not.toContainText("codex-approve");
    await expect(main(ana)).not.toContainText("codex-forget");
  }
  await ana.button("Start Rex").click();
  const work = ana.page.getByRole("region", { name: "Work by agents" });
  // The computer's owner hasn't allowed this tool, so nothing starts.
  await expect(work).toContainText("workngn-runner rules PAY --change");
  await laptop.allowOther("PAY");
  await ana.button("Retry with Rex").click();
  await ana.button("Start Rex").click();
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_review", {
    timeout: 30_000, // on a busy computer, a whole run takes longer than a click
  });

  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  await ana.page
    .getByLabel("Comment on the whole result")
    .fill("Twice is enough.");
  await ana.button("Add comment").click();
  await ana.button("Send back to Rex").click();
  await ana.button("Send back").click();
  await main(ana).getByRole("link", { name: "See run 3" }).click();
  await expect(work).toContainText("It goes on from run 2");
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_review", {
    timeout: 30_000, // on a busy computer, a whole run takes longer than a click
  });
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
}
