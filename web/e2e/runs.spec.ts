import { expect } from "@playwright/test";
import { connectComputer, createAgent, letUseWorkspace } from "./agentPages";
import { agentTeam, approve, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { pretendComputer } from "./pretendComputer";
import { main, openProject, startProject, title } from "./ticketing";

const slowStart = { timeout: 30_000 };

const openInbox = (person: Person) =>
  person.page.getByRole("link", { name: /^Inbox/ }).click();

test("a run can exceed the daily limit even with money left", async ({
  open,
  newRunner,
}) => {
  const { ana } = await agentTeam(open, newRunner());
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("offline");

  // Keep the runner offline so it can't take the run while we show both replies.
  await ana.page.route("**/agents", async (route) => {
    const response = await route.fetch();
    const json = await response.json();
    json.agents[0].status = "online";
    await route.fulfill({ response, json });
  });
  let waiting = true;
  await ana.page.route("**/tickets/*/runs", async (route) => {
    const response = await route.fetch();
    const json = await response.json();
    const run = json.runs[0];
    if (waiting)
      run.pausedUntil = new Date(Date.now() + 86400000).toISOString();
    else Object.assign(run, { state: "failed", reason: "day-limit" });
    await route.fulfill({ response, json });
  });
  await ana.page.reload();
  await expect(work(ana)).toContainText(
    /It waits because the maximum cost of this run would put .+ over its cost limit for today\. It goes on after \S+/,
  );
  waiting = false;
  await ana.page.reload();
  await expect(work(ana)).toContainText(
    "It didn't start. This run's maximum cost was more than its computer had left for the day.",
  );
});

/** The lines of the first file that the ticket's newest run changed, as the server has them. */
const changedLines = async ({ page }: Person) => {
  const list = await page.evaluate(
    () =>
      performance
        .getEntriesByType("resource")
        .find((entry) => /\/tickets\/[^/]+\/runs$/.test(entry.name))?.name,
  );
  if (!list) return [];
  const read = async (path: string) => (await page.request.get(path)).json();
  const { runs } = await read(list);
  const base = list.replace(/\/tickets\/.*/, "");
  const one = await read(`${base}/runs/${runs[0].id}/changes/1`);
  return one.parts?.[0]?.lines;
};

test("a run says that agents can't work on the computer yet", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  laptop.installClaude("strange"); // this runner may not start it
  const { ana } = await startTeam(open);
  await connectComputer(ana, laptop);
  await createAgent(ana, "Claude");
  await startProject(ana);
  await approve(laptop);
  // Online, it would work: it says what a normal runner says, but was built to start the pretend one.
  await laptop.close();
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  const waits = /It waits because agents can't work on .+ yet\./;
  await expect(work(ana)).toContainText(waits);
  // Bringing the computer online wouldn't help, so nobody is sent there.
  await expect(work(ana)).not.toContainText("workngn-runner run");
});

test("Ana gives a ticket to an agent and sees that it waits, works and has finished", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(open, laptop);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await expect(bo.heading("Paying fails")).toBeVisible();
  await ana.page
    .getByLabel("Reply", { exact: true })
    .fill("It started on Monday");
  await ana.button("Send").click();
  // Exact, because the page also says "Ana: It started on Monday" for screen readers.
  await expect(
    main(bo).getByText("It started on Monday", { exact: true }),
  ).toBeVisible();
  // Bo may not use Ana's agent, so he can't choose it.
  const assignee = bo.page.getByLabel("Assignee");
  await expect(assignee).toHaveAccessibleDescription(
    "Missing an agent? Ask its owner to share it. Agents in the menu shows who that is.",
  );
  await expect(
    assignee.getByRole("option", { name: "Bo", exact: true }),
  ).toHaveCount(1);
  await expect(assignee.getByRole("option", { name: "Claude" })).toHaveCount(0);

  // In Backlog, choosing the agent starts nothing. Otherwise the run in Todo would be the second one.
  const status = ana.page.getByLabel("Status");
  await status.selectOption("Backlog");
  await expect(bo.page.getByLabel("Status")).toHaveValue("backlog");
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await expect(assignee.locator("option:checked")).toHaveText("Claude");
  const shortcut = ana.button("Start agent…");
  await expect(shortcut).toBeVisible();
  await expect(bo.button("Start agent…")).toHaveCount(0);
  await status.focus(); // as everyone does who chooses something
  await status.selectOption("Todo");
  // Nothing starts before Ana says yes.
  const question = ana.page.getByRole("group", {
    name: /^Start Claude on PAY-1/,
  });
  await expect(question).toContainText("up to 60 minutes or about US$10.");
  await expect(question).toContainText(
    "It gets the ticket and 1 message by Ana.",
  );
  await question.getByText("See the text").click();
  await expect(question.getByText("It started on Monday")).toBeVisible();
  await expect(question).toHaveAccessibleDescription(
    /up to 60 minutes or about US\$10\..*It gets the ticket and 1 message by Ana\./,
  );
  await expect(question).not.toHaveAccessibleDescription(
    /See the text|It started on Monday/,
  );
  await ana.button("Don't start agent").click();
  await expect(question).toBeHidden();
  await expect(status).toHaveValue("backlog");
  await expect(status).toBeFocused();
  await shortcut.press("Enter");
  await expect(question).toBeVisible();
  await ana.button("Don't start agent").click();
  await expect(shortcut).toBeFocused();
  await expect(status).toHaveValue("backlog");
  await shortcut.press("Enter");
  await ana.button("Start Claude").click();
  await expect(shortcut).toHaveCount(0);
  for (const person of [ana, bo]) {
    await expect(work(person).getByRole("listitem")).toHaveCount(1);
    await expect(work(person)).toContainText("Run 1");
    await expect(work(person)).toContainText("Waiting");
    await expect(work(person)).toContainText("Started by Ana");
  }
  await expect(work(ana)).toContainText("workngn-runner run");
  await expect(
    work(ana).getByRole("link", { name: "See Computers" }),
  ).toBeVisible();
  await expect(work(bo)).toContainText("because Ana's computer");
  await expect(work(bo).getByRole("link")).toHaveCount(0);

  await laptop.showChanges("PAY");
  await laptop.run();
  for (const person of [ana, bo]) {
    await expect(work(person)).toContainText(
      "It works on this ticket now.",
      slowStart,
    );
    await expect(person.page.getByLabel("Status")).toHaveValue("in_progress");
  }
  await expect(work(bo).getByRole("log")).toContainText(
    "I'm looking at it.",
    slowStart,
  );
  await expect(work(bo).getByRole("log")).toContainText("go test ./...");
  await work(bo).getByText("Output").click();
  await expect(work(bo).getByText("FAIL: TestPaying")).toBeVisible();
  await work(bo).getByText("What Claude received").click();
  await expect(work(bo).getByText("It started on Monday")).toBeVisible();
  await expect(
    work(bo).getByText("The project's own rules: CLAUDE.md"),
  ).toBeVisible();
  await expect(work(bo).getByText("Write a test first.")).toBeVisible();
  laptop.letAgentFinish();
  for (const person of [ana, bo]) {
    await expect(work(person)).toContainText("It says that it has finished.");
    await expect(work(person)).toContainText(
      "Changed 1 file. Nothing is merged yet.",
    );
    await expect(work(person).getByText("agent/PAY-1-1")).toBeVisible();
    await expect(work(person)).toContainText(
      "after less than 1 min, about US$0.25",
    );
    // The agent's own words, and beside them what its computer saw.
    await expect(
      work(person).getByRole("region", { name: "Claude says" }),
    ).toContainText("Changed: Paying is tried again.");
    await expect(
      work(person).getByRole("region", { name: "From the log" }),
    ).toContainText("go test ./... ended with an error");
    await expect(person.page.getByLabel("Status")).toHaveValue("in_review");
  }
  // Now the result counts: the way to the changes comes first, and the log closes, also where it was open.
  for (const person of [ana, bo]) {
    await expect(work(person).getByRole("log")).toHaveCount(0);
    const first = work(person).getByRole("link", { name: "Read the changes" });
    const says = work(person).getByRole("region", { name: "Claude says" });
    const tops = [await first.boundingBox(), await says.boundingBox()];
    expect(tops[0]?.y).toBeLessThan(tops[1]?.y ?? 0);
  }
  await work(bo).getByText("Log", { exact: true }).click();
  await expect(work(bo).getByRole("log")).toContainText("go test ./...");
  await bo.page.getByText("History").click();
  await expect(
    main(bo).getByText(
      "Claude changed the status from In progress to In review",
    ),
  ).toBeVisible();
  await laptop.shows("The agent has ended: finished");
  // Its computer sends the changed lines, and Bo can read them too.
  await expect.poll(() => changedLines(bo)).toEqual(["+Try again"]);

  // The thread tells both, and only Ana, who started it, finds the end in her inbox.
  const line = "Claude finished PAY-1. 1 file changed";
  for (const person of [ana, bo]) {
    await expect(main(person).getByText("Claude started on PAY-1")).toHaveCount(
      1,
    );
    await expect(main(person).getByText(line)).toHaveCount(1);
  }
  await openInbox(bo);
  await expect(bo.heading("Inbox")).toBeVisible();
  await expect(main(bo).getByText("Claude finished")).toHaveCount(0);
  await openInbox(ana);
  await expect(
    main(ana).getByText("Claude finished PAY-1: Paying fails"),
  ).toHaveCount(1);
  await main(ana).getByRole("link", { name: "Open run" }).click();
  await expect(work(ana).getByRole("listitem").first()).toBeFocused();

  // Bo reads the change, and Ana accepts it. The page and the server must fit together here.
  await bo.page.goBack();
  await main(bo).getByRole("link", { name: "Read the changes" }).click();
  await expect(main(bo)).toContainText("retry.txt");
  await expect(main(bo)).toContainText("Try again");
  await expect(bo.button("Accept result")).toHaveCount(0);
  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  await expect(ana.button("Accept result")).toBeVisible();
  await main(ana).getByRole("link", { name: "decide at the end" }).click();
  await expect(ana.page.locator("#decide")).toBeInViewport();
  await expect(ana.page.locator(".inbox-strip")).toContainText("1 of 1");
  await ana.button("Accept result").click();
  await ana.page
    .getByRole("group", { name: /^Accept the result/ })
    .getByRole("button", { name: "Accept result" })
    .click();
  for (const person of [ana, bo])
    await expect(person.heading("Accepted by Ana")).toBeVisible();
  // She decided it herself, so nothing waits in her inbox any more.
  await expect(
    ana.page.getByRole("link", { name: "Inbox", exact: true }),
  ).toBeVisible();

  // Ana has the computer, so she can delete the lines here. Bo's open page hears about it.
  await expect(bo.button("Delete the changes from this server")).toHaveCount(0);
  await ana.button("Delete the changes from this server").click();
  await ana.button("Keep the changes").click();
  await ana.button("Delete the changes from this server").click();
  await ana.button("Delete the changes").click();
  for (const person of [ana, bo]) {
    await expect(main(person)).toContainText("were deleted from this server");
    await expect(main(person)).not.toContainText("Try again");
  }

  // The month's use of agents stands beside that of AI help. Ana owns the workspace, and Bo started nothing.
  for (const { page } of [ana, bo])
    await page.goto(`${new URL(page.url()).pathname.split("/p/")[0]}/ai`);
  const use = ana.page.getByRole("region", { name: "Use by agents" });
  await expect(use).toContainText(": 1 run, less than 1 min, about $0.25");
  await expect(use).toContainText("Claude of Ana 1 run");
  // Once for the month, and once by person, agent, coding tool and model.
  await expect(
    use.getByText("41.2K tokens in (40K from the cache), 1.5K out"),
  ).toHaveCount(5);
  await expect(use).toContainText("Claude Code 1 run");
  await expect(use).toContainText("The costs are estimates");
  await expect(use).not.toContainText("PAY");
  const his = bo.page.getByRole("region", { name: "Your use of agents" });
  await expect(his).toContainText("No agent finished any work for you");
  await expect(bo.page.getByText("$0.25")).toHaveCount(0);
});

test("Ana stops an agent while it waits, and while it works", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(open, laptop);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();

  // The new ticket is in Todo, so choosing the agent asks too.
  const stop = ana.button("Stop Claude");
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(bo)).toContainText("Waiting");
  await expect(bo.button("Stop Claude")).toHaveCount(0); // it isn't his agent
  await stop.click();
  for (const person of [ana, bo]) {
    await expect(person.page.getByLabel("Status")).toHaveValue("backlog");
    await expect(work(person)).toContainText("Ana stopped it.");
  }
  await expect(stop).toBeHidden();

  await laptop.run();
  await ana.page.getByLabel("Status").selectOption("Todo");
  // For this run, Ana takes another model than the agent's own.
  await ana.page
    .getByText("Model: Tool's default. Thinking level: Tool's default")
    .click();
  await ana.page.getByLabel("Model", { exact: true }).selectOption("Haiku");
  await expect(main(ana)).toContainText("Model: Haiku.");
  await ana.button("Start Claude").click();
  await expect(work(bo)).toContainText("It works on this ticket now.");
  await expect(work(bo)).toContainText("Model: Haiku");
  await stop.click();
  await expect(stop).toBeHidden();
  await expect(work(ana).getByRole("listitem").first()).toBeFocused();
  await laptop.shows("The agent has ended: stopped");
  const retry = ana.button("Retry with Claude");
  await expect(retry).toHaveCount(1); // only the newest run has it
  await expect(bo.button("Retry with Claude")).toHaveCount(0);
  // The newest run is open. The one before it is one line that opens.
  const ended = work(bo).getByText("Ana stopped it.");
  await expect(ended).toHaveCount(2);
  await expect(ended.first()).toBeVisible();
  await expect(ended.last()).toBeHidden();
  const time = work(bo).locator("summary time");
  await expect(time).toBeVisible();
  const clock = await time.evaluate((element: HTMLTimeElement) =>
    new Date(element.dateTime).toLocaleTimeString(undefined, {
      timeStyle: "short",
    }),
  );
  await expect(time).toHaveText(clock);
  await work(bo).getByText("Run 1").click();
  await expect(ended.last()).toBeVisible();

  // Everyone sees in the project that somebody has to look at it. Retry asks as any other start does.
  await openProject(bo);
  const mark = main(bo).getByText("Needs attention");
  await expect(mark).toBeVisible();
  await bo.page.getByRole("link", { name: "Board", exact: true }).click();
  await expect(mark).toBeVisible();
  const question = ana.page.getByRole("group", {
    name: /^Start Claude on PAY-1/,
  });
  await retry.click();
  await expect(question).toBeVisible();
  await ana.button("Don't start agent").click();
  await expect(retry).toBeFocused();
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_progress");
  await retry.click();
  await ana.button("Start Claude").click();
  await expect(retry).toHaveCount(0);
  await expect(work(ana)).toContainText("Run 3");
  await expect(work(ana)).toContainText("It works on this ticket now.");
  await expect(mark).toHaveCount(0);
});

test("The log stays open while Ana reads output with the keyboard", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await laptop.run();
  const output = work(ana).getByRole("log").getByText("Output");
  await expect(output).toBeVisible(slowStart);
  await output.focus();
  await ana.page.keyboard.press("Enter");
  await expect(work(ana).getByText("FAIL: TestPaying")).toBeVisible();
  laptop.letAgentFinish();
  await expect(work(ana)).toContainText("It says that it has finished.");
  await expect(output).toBeFocused();
  await expect(work(ana).getByText("FAIL: TestPaying")).toBeVisible();
});

test("Ana sends a message to an agent while it works", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await laptop.run();
  await expect(work(ana)).toContainText("It works on this ticket now.");
  const spoken = work(ana).getByRole("status").first();
  await expect(spoken).toHaveText("Run 1 by Claude: it works now");

  await ana.page.getByLabel("Reply", { exact: true }).fill("Use blue");
  await ana.button("Send").click();
  const reply = ana.page
    .getByRole("region", { name: "Thread of PAY-1" })
    .getByRole("listitem")
    .filter({ hasText: "Use blue" });
  await reply.hover();
  await reply.getByRole("button", { name: "Send to Claude" }).click();
  const question = reply.getByRole("group", { name: "Send this to Claude?" });
  await expect(question).toContainText("Use blue");
  await expect(question).toContainText("By Ana");
  await question.getByRole("button", { name: "Send to Claude" }).click();
  await expect(question).toHaveCount(0);
  await expect(
    work(ana).getByRole("list", { name: "Sent to Claude" }),
  ).toContainText("“Use blue” by Ana: Claude has it.");
  await reply.hover();
  await expect(ana.button("Send to Claude")).toHaveCount(0); // it has it
  await reply.getByRole("button", { name: "Edit", exact: true }).click();
  const edit = ana.page.getByLabel("Edit message");
  await edit.fill("Use green");
  await edit.press("Enter");
  const corrected = ana.page
    .getByRole("region", { name: "Thread of PAY-1" })
    .getByRole("listitem")
    .filter({ hasText: "Use green" });
  await corrected.hover();
  await corrected.getByRole("button", { name: "Send to Claude" }).click();
  const confirm = corrected.getByRole("group", {
    name: "Send this to Claude?",
  });
  await expect(confirm).toContainText("Use green");
  await confirm.getByRole("button", { name: "Send to Claude" }).click();
  await expect(confirm).toHaveCount(0);
  await expect(
    work(ana).getByRole("list", { name: "Sent to Claude" }),
  ).toContainText("“Use green” by Ana: Claude has it.");
  await corrected.hover();
  await expect(ana.button("Send to Claude")).toHaveCount(0);
  laptop.letAgentFinish();
  await expect(spoken).toHaveText("Run 1 by Claude: it has finished");
});

test("Moving a card to Todo on the board starts nothing without a yes", async ({
  open,
  newRunner,
}) => {
  const { ana } = await agentTeam(open, newRunner());
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  const status = ana.page.getByLabel("Status");
  await status.selectOption("Backlog");
  await expect(status).toHaveAttribute("aria-busy", "false");
  await expect(status).toHaveValue("backlog");
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await openProject(ana);
  await ana.page.getByRole("link", { name: "Board", exact: true }).click();
  const cards = (column: string) =>
    ana.page
      .getByRole("region", { name: column, exact: true })
      .locator("[data-ticket]");
  const move = async () => {
    await ana.button("Move PAY-1").click();
    await ana.button("Todo").click();
    await expect(
      ana.page.getByRole("group", { name: /^Start Claude on PAY-1/ }),
    ).toBeVisible();
  };
  await move();
  await ana.button("Don't start agent").click();
  await expect(cards("Backlog")).toHaveCount(1);
  await expect(cards("Todo")).toHaveCount(0);
  await move();
  await ana.button("Start Claude").click();
  await cards("Todo").getByRole("link").click();
  await expect(work(ana).getByRole("listitem")).toHaveCount(1);
  await expect(work(ana)).toContainText("Waiting");
});

test("Try again asks once more before an agent starts, and a lost answer starts no second run", async ({
  open,
  newRunner,
}) => {
  const { ana } = await agentTeam(open, newRunner());
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  const status = ana.page.getByLabel("Status");
  await status.selectOption("Backlog");
  await expect(status).toHaveAttribute("aria-busy", "false");
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await expect(
    ana.page.getByLabel("Assignee").locator("option:checked"),
  ).toHaveText("Claude");
  // The select shows the choice before the server has saved it.
  await expect(ana.button("Start agent…")).toBeVisible();
  let lost = 0;
  await ana.page.route(/\/tickets\/[^/]+$/, async (route) => {
    if (route.request().method() !== "PATCH") return route.fallback();
    expect(route.request().postDataJSON().start).toBeDefined();
    lost++;
    // The first yes never arrives. The second arrives but its reply is lost.
    if (lost === 2) await route.fetch();
    return route.abort();
  });
  await status.selectOption("Todo");
  const question = ana.page.getByRole("group", {
    name: /^Start Claude on PAY-1/,
  });
  await expect(question).toBeVisible();
  expect(lost).toBe(0);
  await ana.button("Start Claude").click();
  await expect(
    ana.page.getByText("your decision may not have arrived"),
  ).toBeVisible();
  await expect(question).toHaveCount(0);
  await ana.button("Try again").click();
  await expect(question).toBeVisible();
  await expect(work(ana).getByRole("listitem")).toHaveCount(0);
  await ana.button("Start Claude").click();
  await expect(work(ana).getByRole("listitem")).toHaveCount(1);
  await expect(status).toHaveValue("todo");
  await expect(ana.button("Try again")).toHaveCount(0);
  await expect(question).toHaveCount(0);
  expect(lost).toBe(2);
});

test("Without an approved folder nothing starts, and the page says what to do", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop, false);
  await laptop.run();
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  const words = "No folder is approved for PAY on";
  await expect(
    ana.page.getByRole("group", { name: /^Start Claude on PAY-1/ }),
  ).toContainText(words);
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("Waiting");
  await expect(work(ana)).toContainText(words);
  await expect(work(ana)).toContainText("workngn-runner allow PAY");
  await approve(laptop);
  await expect(work(ana)).not.toContainText(words);
  // At once, and not only when the computer asks again after 30 seconds.
  await expect(work(ana)).toContainText("It works on this ticket now.");
});

test("An agent waits while the ticket is blocked, and then starts by itself", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  for (const text of ["New card reader", "Paying fails"]) {
    await openProject(ana);
    await title(ana).fill(text);
    await ana.button("Create ticket").click();
    await expect(ana.heading(text)).toBeVisible();
  }
  await ana.button("Link a ticket").click();
  await ana.page.getByLabel("This ticket").selectOption("is blocked by");
  await ana.page.getByLabel("Which ticket").fill("PAY-1");
  await ana.button("Find").click();
  await ana.button("Link New card reader").click();
  const blocker = ana.page
    .getByRole("region", { name: "Blocked by", exact: true })
    .getByRole("link");
  await expect(blocker).toBeVisible();

  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await expect(
    ana.page.getByRole("group", { name: /^Start Claude on PAY-2/ }),
  ).toContainText("PAY-2 is blocked by PAY-1, so it waits.");
  await ana.button("Start Claude").click();
  const reason = "this ticket is blocked by PAY-1.";
  await expect(work(ana)).toContainText(reason);
  await laptop.run();
  await openProject(ana);
  await main(ana)
    .getByRole("link", { name: /Paying fails/ })
    .click();
  await expect(work(ana)).toContainText(reason);

  // The other ticket is done, so the agent starts at once.
  await blocker.click();
  await expect(ana.heading("New card reader")).toBeVisible();
  await ana.page.getByLabel("Status").selectOption("Done");
  await openProject(ana);
  await main(ana)
    .getByRole("link", { name: /Paying fails/ })
    .click();
  await expect(work(ana)).toContainText(
    "It works on this ticket now.",
    slowStart,
  );
  await expect(work(ana).getByRole("log")).toContainText(
    "I'm looking at it.",
    slowStart,
  );
  laptop.letAgentFinish();
  await expect(work(ana)).toContainText("It says that it has finished.");
});

test("Ana hears why an agent waits when the reason changes", async ({
  open,
  newRunner,
}) => {
  const { ana } = await agentTeam(open, newRunner()); // its computer is off
  for (const text of ["New card reader", "Paying fails"]) {
    await openProject(ana);
    await title(ana).fill(text);
    await ana.button("Create ticket").click();
    await expect(ana.heading(text)).toBeVisible();
  }
  await ana.button("Link a ticket").click();
  await ana.page.getByLabel("This ticket").selectOption("is blocked by");
  await ana.page.getByLabel("Which ticket").fill("PAY-1");
  await ana.button("Find").click();
  await ana.button("Link New card reader").click();
  const blocker = ana.page
    .getByRole("region", { name: "Blocked by", exact: true })
    .getByRole("link");
  await expect(blocker).toBeVisible();
  const address = new URL(
    (await blocker.getAttribute("href")) ?? "",
    ana.page.url(),
  );
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("this ticket is blocked by PAY-1.");
  await ana.page.reload();
  await expect(work(ana)).toContainText("this ticket is blocked by PAY-1.");
  const spoken = work(ana).getByRole("status").first();
  await expect(spoken).toHaveText(""); // nothing has changed since the page opened

  const tab = await ana.page.context().newPage();
  await tab.goto(address.href);
  await tab.getByLabel("Status").selectOption("Done");
  await expect(work(ana)).toContainText("is offline");
  await expect(spoken).toHaveText(
    /^Run 1 by Claude: it waits because .+ is offline$/,
  );
});

test("an agent looks things up, and people see what", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  await letUseWorkspace(ana, "Claude");
  await ana.page.reload();
  await expect(ana.page.getByLabel("Let it use the workspace")).toBeChecked();

  await openProject(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await expect(
    ana.page.getByRole("group", { name: /^Start Claude on PAY-1/ }),
  ).toContainText(
    "Claude can also read all public channels and their tickets, comment on this ticket, create up to 10 tickets and suggest up to 10 changes to other tickets.",
  );
  await ana.button("Start Claude").click();
  await laptop.run();
  await expect(work(ana)).toContainText("It works on this ticket now.");

  const found = await laptop.use("search_tickets", { words: "paying" });
  expect(found).toContain('"name": "PAY-1"');
  await laptop.use("read_ticket", { name: "PAY-1" });
  const message = /"threadId": "([^"]+)"/.exec(found)?.[1] ?? "";
  await laptop.use("read_thread", { message });
  const refused = await laptop.use("read_ticket", { name: "SEC-1" });
  expect(refused).toBe("Not available.");
  await work(ana)
    .getByText("Claude used the workspace, 4 requests, 1 refused")
    .click();
  const uses = work(ana).getByRole("list", { name: /^What Claude did/ });
  await expect(uses.getByRole("listitem")).toHaveText([
    /Searched.*tickets for “paying”.*1 found/,
    /Read.*PAY-1.*Open/,
    /Read.*a thread in #shop.*Open/,
    /Refused.*the ticket “SEC-1”.*not available/,
  ]);
  const warning = "Look at https://example.com, @Ana";
  await laptop.use("comment", { text: warning });
  await laptop.use("create_ticket", {
    title: "Accounts exist twice",
    description: warning,
  });
  await expect(uses.getByRole("listitem")).toHaveText([
    /Commented.*on PAY-1.*Open/,
    /Created.*PAY-2 Accounts exist twice.*Open/,
  ]);
  await expect(work(ana).getByText("4 more requests")).toBeVisible();
  laptop.letAgentFinish();
  await expect(work(ana)).toContainText("It says that it has finished.");

  const comment = ana.page.locator(".message", { hasText: warning });
  await expect(comment).toContainText("Claude Agent");
  await expect(comment.getByRole("link")).toHaveText(["See run 1"]);
  await uses.getByRole("link", { name: "Open PAY-2" }).click();
  await expect(ana.heading("Accounts exist twice")).toBeVisible();
  await expect(
    ana.page.getByText("Claude Agent, in run 1 of PAY-1, started by Ana"),
  ).toBeVisible();
  await expect(ana.page.getByText(warning)).toBeVisible();
  await expect(ana.page.getByRole("link", { name: /example/ })).toHaveCount(0);
  await ana.page.getByRole("link", { name: "run 1 of PAY-1" }).click();
  await expect(ana.heading("Paying fails")).toBeVisible();
});

test("an agent suggests a change to another ticket, and a person decides", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(open, laptop);
  await letUseWorkspace(ana, "Claude");
  for (const name of ["Accounts exist twice", "Paying fails"]) {
    await openProject(ana);
    await title(ana).fill(name);
    await ana.button("Create ticket").click();
    await expect(ana.heading(name)).toBeVisible();
  }
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await laptop.run();
  await expect(work(ana)).toContainText("It works on this ticket now.");
  await openProject(bo);
  await main(bo)
    .getByRole("link", { name: "PAY-1 Accounts exist twice" })
    .click();
  await expect(bo.heading("Accounts exist twice")).toBeVisible();

  const waits = bo.page.getByRole("region", { name: "Suggested by agents" });
  await expect(waits).toHaveCount(0);
  const done = "Your suggestion is on the ticket.";
  const use = laptop.use("suggest_change", {
    ticket: "PAY-1",
    title: "Accounts exist twice since\u3164 Monday", // the runner takes out most hidden signs, but not this one
    description: "Look at https://example.com, @Ana",
    priority: "high",
  });
  expect(await use).toContain(done);
  await expect(waits).toContainText(
    "Claude Agent suggested this in run 1 of PAY-2, started by Ana.",
  );
  const field = (name: string) => waits.getByRole("group", { name });
  await expect(field("Title")).toContainText(
    "NowAccounts exist twiceSuggestedAccounts exist twice since[U+3164] Monday",
  );
  await expect(field("Priority")).toContainText("NowNoneSuggestedHigh");
  await expect(waits.getByRole("link")).toHaveText(["run 1 of PAY-2"]);
  await expect(bo.page.getByLabel("Priority")).toHaveValue("none");

  await bo.button("Accept change").click();
  await expect(waits).toHaveCount(0);
  await expect(bo.page.getByLabel("Priority")).toHaveValue("high");
  await expect(bo.page.getByRole("heading", { level: 1 })).toBeFocused();
  await bo.page.getByText("History", { exact: true }).click();
  await expect(
    bo.page.getByText(
      /^Bo .*changed the priority from None to High.*, as the agent Claude suggested\./,
    ),
  ).toBeVisible();

  // Bo changes the same field first, so nobody can accept the next one.
  await laptop.use("suggest_change", { ticket: "PAY-1", status: "done" });
  await expect(field("Status")).toContainText("NowTodoSuggestedDone");
  await bo.page.getByLabel("Status").selectOption("In review");
  await expect(waits).toContainText(
    "The status changed after Claude suggested this, so it can't be accepted.",
  );
  await expect(bo.button("Accept change")).toHaveCount(0);
  await bo.button("Decline change").click();
  await expect(waits).toHaveCount(0);
  await expect(bo.page.getByLabel("Status")).toHaveValue("in_review");

  await work(ana).getByText("Claude used the workspace, 2 requests").click();
  await expect(
    work(ana)
      .getByRole("list", { name: /^What Claude did/ })
      .getByRole("listitem"),
  ).toHaveText([/Suggested.*to PAY-1.*Open/, /Suggested.*to PAY-1.*Open/]);
  laptop.letAgentFinish();
  await expect(work(ana)).toContainText("It says that it has finished.");
});

test("a late yes stops nobody, and the question comes again with what changed", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  const { page } = ana;
  await createAgent(ana, "Betty");
  await openProject(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  const status = page.getByLabel("Status");
  await status.selectOption("Backlog");
  await expect(status).toHaveAttribute("aria-busy", "false");
  // The next preview reads the saved assignee, not the optimistic selection.
  const assignee = page.getByLabel("Assignee");
  async function assign(name: string) {
    await assignee.selectOption(name);
    await expect(assignee).toHaveAttribute("aria-busy", "false");
    await expect(assignee.locator("option:checked")).toHaveText(name);
  }
  await assign("Claude");
  const second = await page.context().newPage();
  await second.goto(page.url());
  await second.getByRole("button", { name: "Start agent…" }).click();
  await expect(
    second.getByRole("button", { name: "Start Claude" }),
  ).toBeVisible();

  // Meanwhile, the ticket goes to Betty, who starts.
  await assign("Betty");
  await status.selectOption("Todo");
  await ana.button("Start Betty").click();
  await expect(work(ana)).toContainText("Waiting");

  // The first question asked for Todo, and the ticket is there already. So nothing changes.
  await second.getByRole("button", { name: "Start Claude" }).click();
  await expect(
    second.getByRole("button", { name: "Start Claude" }),
  ).toBeHidden();
  await expect(work(ana).getByRole("listitem")).toHaveCount(1);
  await expect(work(ana)).toContainText("Waiting");

  // A question is open while someone else moves the ticket on. What was agreed to isn't true any more.
  await ana.button("Stop Betty").click();
  await expect(second.getByLabel("Status")).toHaveValue("backlog");
  await second.getByLabel("Status").selectOption("Todo");
  await expect(
    second.getByRole("button", { name: "Start Betty" }),
  ).toBeVisible();
  await page.getByLabel("Status").selectOption("In review");
  await expect(page.getByLabel("Status")).not.toHaveAttribute(
    "aria-busy",
    "true",
  );
  await second.getByRole("button", { name: "Start Betty" }).click();
  const question = second.getByRole("group", { name: /^Start Betty on PAY-1/ });
  await expect(question).toContainText(
    "Someone changed this ticket while you decided. Its status is now In review, and it's assigned to Betty.",
  );
  await expect(question).toHaveAccessibleDescription(
    /Someone changed this ticket while you decided\..*In review.*Betty/,
  );
  await expect(work(ana).getByRole("listitem")).toHaveCount(1);
  await question.getByRole("button", { name: "Start Betty" }).click();
  await expect(work(ana)).toContainText("Run 2");

  // A whole run passes while the question is open. Afterwards the ticket looks as it did before.
  await ana.button("Stop Betty").click();
  await expect(second.getByLabel("Status")).toHaveValue("backlog");
  await second.getByLabel("Status").selectOption("Todo");
  await expect(question).toBeVisible();
  await page.getByLabel("Status").selectOption("Todo");
  await ana.button("Start Betty").click();
  await expect(work(ana)).toContainText("Run 3");
  await ana.button("Stop Betty").click();
  await expect(page.getByLabel("Status")).toHaveValue("backlog");
  await question.getByRole("button", { name: "Start Betty" }).click();
  await expect(question).toContainText(
    "Someone started Betty on this ticket while you decided, and it was stopped. Its status is now Backlog",
  );
  await expect(work(ana).getByRole("listitem")).toHaveCount(3);
  await question.getByRole("button", { name: "Don't start agent" }).click();
  await expect(work(ana).getByRole("listitem")).toHaveCount(3);
});

test("agent labels, the menu and a long name fit a narrow board card", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const { ana, bo } = await startTeam(open);
  const laptop = newRunner();
  const agent = "CheckoutAccessibilityReviewer";
  await laptop.connectClaude();
  await connectComputer(ana, laptop);
  await createAgent(ana, agent);
  await startProject(ana);
  await approve(laptop);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption(agent);
  await ana.button(`Start ${agent}`).click();
  const status = ana.page.getByLabel("Status");
  await expect(status).toHaveValue("in_progress");
  await ana.button(`Stop ${agent}`).click();

  await bo.page.setViewportSize({ width: 1280, height: 800 });
  await openProject(bo);
  await bo.page.getByRole("link", { name: "Board", exact: true }).click();
  const card = bo.page.locator("[data-ticket]", { hasText: "Paying fails" });
  const fits = async (words: string) => {
    const label = card.getByText(words, { exact: true });
    await expect(label).toBeVisible();
    expect(await card.ariaSnapshot()).toContain(words);
    await expect(
      card.getByRole("button", { name: "Move PAY-1" }),
    ).toBeVisible();
    await expect(card.locator(".w-ticket-who")).toContainText(agent);
    for (const width of [1280, 960]) {
      await bo.page.setViewportSize({ width, height: 800 });
      const overflow = await card.evaluate((item) => {
        const box = item.getBoundingClientRect();
        const parts = item.querySelectorAll(
          ".w-label, .w-move-button, .w-ticket-who",
        );
        return [item, ...parts]
          .filter((part) => {
            const rect = part.getBoundingClientRect();
            return (
              rect.left < box.left ||
              rect.right > box.right ||
              part.scrollWidth > part.clientWidth
            );
          })
          .map((part) => part.className);
      });
      expect(overflow, `${words} at ${width}px`).toEqual([]);
    }
  };
  await fits("Needs attention");
  await ana.button(`Retry with ${agent}`).click();
  await ana.button(`Start ${agent}`).click();
  await expect(card.getByText("Needs attention")).toHaveCount(0);
  await expect(work(ana)).toContainText("It works on this ticket now.");
  laptop.letAgentFinish();
  await fits("Waits for a decision");
  await status.selectOption("Backlog");
  await expect(
    bo.page.getByRole("region", { name: "Backlog", exact: true }),
  ).toContainText("Paying fails");
  await expect(card.getByText("Waits for a decision")).toHaveCount(0);
});

test("A full log stays quiet and keeps the focused output as it grows", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  const { page } = ana;
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await page.getByLabel("Assignee").selectOption("Claude");
  const lines = Array.from({ length: 318 }, (_, index) => ({
    number: index + 1,
    happenedAt: "2026-12-24T10:00:00Z",
    kind: index === 199 ? "ran" : index === 200 ? "output" : "note",
    text: index === 199 ? "check" : `Step ${index + 1} ${"x".repeat(32740)}`,
    file: "",
    failed: false,
    cut: false,
    added: 0,
    removed: 0,
  }));
  await page.route("**/runs/*/log*", async (route) => {
    const url = new URL(route.request().url());
    const after = Number(url.searchParams.get("after"));
    await route.fulfill({
      json: {
        lines: lines.slice(after, after + 100),
        more: after + 100 < lines.length,
      },
    });
  });
  await ana.button("Start Claude").click();
  await laptop.run();
  const log = work(ana).getByRole("log", { name: "Log of run 1" });
  const rows = log.getByRole("listitem");
  await expect(rows.last()).toContainText("Step 318", slowStart);
  await expect(rows).toHaveCount(200);
  await expect(log).toHaveAttribute("aria-live", "off");
  await log.evaluate((node) => {
    new MutationObserver((changes) => {
      if (node.getAttribute("aria-live") === "off") return;
      for (const change of changes) {
        for (const added of change.addedNodes) {
          if (added instanceof HTMLElement)
            added.setAttribute("data-announced", "yes");
        }
      }
    }).observe(node, { childList: true, subtree: true });
  });
  const first = lines[0];
  if (!first) throw new Error("Missing first line");
  lines.push({ ...first, kind: "ran", number: 319, text: "The end" });
  await expect(rows.last()).toContainText("The end");
  await expect(log.locator("[data-announced]")).toHaveCount(0);
  await expect(rows.last()).toHaveText(/The end$/);
  await ana.button("Earlier lines").press("Enter");
  await expect(rows.first()).toContainText("Step 1 ");
  await expect(log).toHaveAttribute("aria-live", "off");
  await ana.button("Later lines").press("Enter");
  await expect(rows.last()).toContainText("The end");
  await expect(log.locator("[data-announced]")).toHaveCount(0);
  await log.getByText("Output", { exact: true }).press("Enter");
  await expect(log.locator("details pre")).toContainText("Step 201 ");
  const live = await rows.evaluateAll((items) =>
    items.map((item) => item.textContent?.slice(0, 48)),
  );
  await page.reload();
  await expect(rows.last()).toContainText("The end", slowStart);
  expect(
    await rows.evaluateAll((items) =>
      items.map((item) => item.textContent?.slice(0, 48)),
    ),
  ).toEqual(live);
  const output = log.getByText("Output", { exact: true });
  await output.press("Enter");
  await expect(output).toBeFocused();
  // The output for the last visible command arrives on the next page.
  lines.push({ ...first, number: 320, kind: "output", text: "Late output" });
  for (let number = 321; number <= 519; number++)
    lines.push({ ...first, number, text: `Step ${number}` });
  await expect(work(ana)).toContainText("of 517");
  await expect(output.first()).toBeFocused();
  await expect(log.locator("details pre").first()).toContainText("Step 201 ");
  await expect(rows.last()).toContainText("Late output");
  await ana.button("Later lines").press("Enter");
  await expect(rows.last()).toContainText("Step 519");
  await expect(log).toHaveAttribute("aria-live", "off");
  // A click on a line doesn't stop the log.
  lines.push({ ...first, number: 520, kind: "output", text: "Clicked" });
  const latest = rows.last().getByText("Output", { exact: true });
  await latest.click();
  lines.push({ ...first, number: 521, text: "Still going on" });
  await expect(rows.last()).toContainText("Still going on");
  laptop.letAgentFinish();
});

test("a waiting ticket changes when the computer finds Claude Code", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const computer = pretendComputer();
  await computer.connect(ana);
  await createAgent(ana, "Claude");
  await startProject(ana);
  const project = /\/p\/([^/]+)/.exec(ana.page.url())?.[1] ?? "";
  await computer.approve(false, project);
  await computer.reportClaude("missing");
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText(
    "We didn't find Claude Code on your computer Bos-MacBook. It starts by itself when Claude Code is ready.",
  );
  const link = work(ana).getByRole("link", { name: "See Computers" });
  await expect(link).toHaveAttribute("href", /\/computers$/);
  await bo.page.goto(ana.page.url());
  await expect(bo.heading("Paying fails")).toBeVisible();
  await expect(work(bo)).toContainText(
    "We didn't find Claude Code on Ana's computer Bos-MacBook.",
  );
  await expect(
    work(bo).getByRole("link", { name: "See Computers" }),
  ).toHaveCount(0);

  // The answer to Check again arrives while both tickets stay open.
  await computer.reportClaude("found");
  for (const person of [ana, bo]) {
    await expect(work(person)).toContainText(
      "It waits because agents can't work on Bos-MacBook yet.",
    );
  }
  await expect(link).toHaveCount(0);
});

test("a run shows the comment limit once and separates failures from refusals", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  await letUseWorkspace(ana, "Claude");
  await openProject(ana);
  await title(ana).fill("Check the comments");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Check the comments")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await laptop.run();
  await expect(work(ana)).toContainText("It works on this ticket now.");

  for (let i = 1; i <= 7; i++) {
    const answer = await laptop.use("comment", { text: `Comment ${i}` });
    expect(answer).toContain(
      i <= 5 ? "Your comment is on the ticket." : "as often as one run may",
    );
  }
  await laptop.use("read_ticket", { name: "SEC-1" });
  laptop.letAgentFinish();
  await expect(work(ana)).toContainText("It says that it has finished.");
  await expect(
    work(ana).getByText(
      "Claude used the workspace, 6 requests, 1 refused, comment limit reached",
      { exact: true },
    ),
  ).toBeVisible();

  await ana.page.route("**/runs/*/workspace-requests", async (route) => {
    const response = await route.fetch();
    const json = await response.json();
    json.requests.push({
      number: 9,
      kind: "read-thread",
      askedAt: json.requests[0].askedAt,
      about: "hidden-id",
      found: 0,
      done: false,
      failed: true,
    });
    await route.fulfill({ response, json });
  });
  await ana.page.reload();
  const summary = work(ana).getByText(
    "Claude used the workspace, 7 requests, 1 refused, 1 failed, comment limit reached",
    { exact: true },
  );
  await summary.press("Enter");
  await work(ana).getByText("2 more requests").click();
  const reads = work(ana).getByRole("list", { name: /^What Claude looked up/ });
  await expect(reads.getByRole("listitem")).toHaveText([
    /Refused.*the ticket “SEC-1”.*not available/,
    /Asked.*a thread.*failed/,
  ]);
  await expect(reads.getByRole("link")).toHaveCount(0);
  await expect(reads).not.toContainText("hidden-id");
  for (const width of [1280, 390]) {
    await ana.page.setViewportSize({ width, height: 900 });
    await test.info().attach(`workspace-requests-${width}`, {
      body: await work(ana).screenshot(),
      contentType: "image/png",
    });
  }
});
