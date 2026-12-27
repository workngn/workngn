import { expect } from "@playwright/test";
import type { RunQuestion } from "../src/asking";
import { connectComputer, createAgent, fits } from "./agentPages";
import { work } from "./agentRuns";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";
import type { Person } from "./person";
import type { Runner } from "./runner";
import {
  description,
  main,
  openProject,
  startProject,
  title,
} from "./ticketing";

const card = (person: Person) =>
  person.page.getByRole("region", { name: /^Claude (asks|wants)/ });
const thread = (person: Person) =>
  person.page.getByRole("region", { name: "Thread of PAY-1" });

// On a busy computer, the copy for an agent takes a while.
const slowStart = { timeout: 30_000 };

/** Connects the computer, and gives Claude the ticket PAY-1 on it. */
async function startClaude(
  person: Person,
  laptop: Runner,
  prepare = async () => {},
) {
  await connectComputer(person, laptop);
  await createAgent(person, "Claude");
  await startProject(person);
  await laptop.connectClaude();
  await laptop.command("allow", "PAY", laptop.newProject("checkout"));
  await prepare();
  await title(person).fill("Paying fails");
  await person.button("Create ticket").click();
  await expect(person.heading("Paying fails")).toBeVisible();
  await person.page.getByLabel("Assignee").selectOption("Claude");
  await person.button("Start Claude").click();
}

for (const width of [950, 360]) {
  test(`Answer stays in view when the note opens at ${width}px`, async ({
    open,
    newRunner,
  }) => {
    const { ana } = await startTeam(open);
    const laptop = newRunner();
    laptop.letAgentAsk();
    await startClaude(ana, laptop);
    await expect(card(ana)).toBeVisible(slowStart);
    await ana.page.setViewportSize({ width, height: 660 });
    const send = ana.button("Answer Claude");
    const older = card(ana).getByRole("radio", { name: "The older one" });
    await send.evaluate((button) => button.scrollIntoView({ block: "end" }));
    await expect(send).toBeInViewport({ ratio: 1 });
    await older.press("Space");
    const note = card(ana).getByLabel("Add something, if you like");
    await expect(note).toBeVisible();
    await expect(send).toBeInViewport({ ratio: 1 });
    await ana.page.keyboard.press(tabKey(ana.page));
    await expect(note).toBeFocused();
    await ana.page.keyboard.press(tabKey(ana.page));
    await expect(send).toBeFocused();
    await ana.page.keyboard.press("Enter");
    await expect(thread(ana)).toContainText("Ana answered. “The older one”");
    laptop.letAgentFinish();
  });
}

/** Runs in the page. Marks it as soon as a line appears in a log that is read out. */
function listenToLog() {
  new MutationObserver((changes) => {
    for (const { target, addedNodes } of changes) {
      const log =
        target instanceof Element && target.closest(".w-log:not([aria-live])");
      if (log && addedNodes.length > 0)
        document.documentElement.setAttribute("data-heard", "yes");
    }
  }).observe(document.body, { childList: true, subtree: true });
}

test("An agent asks, Ana finds it in her inbox, and it goes on with her answer", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startTeam(open);
  const laptop = newRunner();
  laptop.letAgentAsk();
  await startClaude(ana, laptop);
  await expect(main(ana)).toContainText("Needs you", slowStart);
  await expect(thread(ana)).toContainText("Claude has a question on PAY-1");
  await expect(thread(ana)).toContainText("Which account should win?");

  // It stands above everything else in My work.
  await ana.page.getByRole("link", { name: "My work" }).click();
  await expect(ana.heading("Waiting for your answer")).toBeVisible();
  await expect(main(ana).getByRole("listitem")).toHaveText([
    /PAY-1 Paying fails.*Which account should win\?.*Asked by Claude/,
  ]);

  const inbox = ana.page.getByRole("link", { name: /^Inbox/ });
  await inbox.click();
  await ana.page.evaluate(listenToLog);
  const asks = main(ana)
    .getByRole("listitem")
    .filter({ hasText: "Claude needs you on PAY-1" });
  await asks.getByRole("link", { name: "Open question" }).click();
  // The run announces state changes. Its log stays quiet.
  const log = main(ana).getByRole("log", { name: "Log of run 1" });
  await expect(log).toContainText("I'm looking at it.");
  await expect(log).toHaveAttribute("aria-live", "off");
  await expect(ana.page.locator("html")).not.toHaveAttribute("data-heard");
  const older = card(ana).getByRole("radio", { name: "The older one" });
  await older.press("Space");
  await expect(older).toBeChecked();
  await ana.button("Answer Claude").press("Enter");
  await expect(card(ana)).toHaveCount(0);
  await expect(thread(ana)).toContainText("Ana answered. “The older one”");
  await expect(main(ana)).toContainText("It works on this ticket now.");
  await expect(ana.page.locator(".inbox-strip").getByRole("status")).toHaveText(
    "Not in your inbox any more",
  );
  const line = main(ana).getByText("You answered: The older one");
  await expect(line).toBeFocused();
  const news = main(ana)
    .getByRole("region", { name: "Work by agents" })
    .getByRole("status");
  await expect(
    news.filter({ hasText: "Run 1 by Claude: it works now" }),
  ).toHaveCount(1);
  // What it said before the answer is old now.
  await expect(main(ana)).not.toContainText("The last words of Claude");
  laptop.letAgentFinish();
  await expect(main(ana)).toContainText("It says that it has finished.");
  await expect(main(ana)).toContainText("Claude says");
  await expect(
    news.filter({ hasText: "Run 1 by Claude: it has finished" }),
  ).toHaveCount(1);
  await expect(line).toHaveCount(0);
  // The keyboard goes on at the run, not at the top of the page.
  await expect(main(ana).locator(".ticket-runs > li")).toBeFocused();
  await inbox.click();
  await expect(main(ana)).toContainText("Claude finished PAY-1");
  await expect(asks).toHaveCount(0);
});

test("the thread of a ticket opens at its newest reply, also when the question comes later", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const laptop = newRunner();
  laptop.letAgentAsk();
  await startClaude(ana, laptop);
  const asked = thread(ana).getByText("Which account should win?");
  await expect(asked).toBeVisible(slowStart);
  const reply = page.getByRole("textbox", { name: "Reply" });
  await reply.fill("One line\n".repeat(30));
  await reply.press("Enter");
  await reply.fill("The newest reply");
  const sent = page.waitForResponse(
    (one) =>
      one.request().method() === "POST" &&
      one.request().postData()?.includes("The newest reply") === true,
  );
  await reply.press("Enter");
  await sent;
  const newest = thread(ana).getByText("The newest reply");
  await expect(newest).toBeVisible();

  // The runs, and the question with them, arrive after the messages.
  let send = () => {};
  const read = new Promise<void>((resolve) => {
    send = resolve;
  });
  await page.route(/\/tickets\/[^/]+\/runs$/, async (route) => {
    await read;
    await route.continue();
  });
  const below = () =>
    page
      .locator(".w-panel-body")
      .evaluate((box) => box.scrollHeight - box.clientHeight - box.scrollTop);
  await page.reload();
  await expect(newest).toBeVisible();
  await expect.poll(below).toBeLessThan(5);
  await expect(asked).toHaveCount(0);
  send();
  await expect(asked).toHaveCount(1);
  await expect.poll(below).toBeLessThan(5);
});

for (const extra of ["", "But ask Bo"])
  test(`an answer that arrived just before a reload was used: ${extra || "a choice"}`, async ({
    open,
    newRunner,
  }) => {
    const { ana } = await startTeam(open);
    const laptop = newRunner();
    laptop.letAgentAsk();
    await startClaude(ana, laptop);
    await card(ana)
      .getByRole("radio", { name: "The older one" })
      .check(slowStart);
    if (extra) await card(ana).getByRole("textbox").fill(extra);
    let arrived = () => {};
    const saved = new Promise<void>((resolve) => {
      arrived = resolve;
    });
    await ana.page.route(/\/runs\/[^/]+\/answer$/, async (route) => {
      await route.fetch();
      arrived(); // and the page never hears of it
    });
    await ana.button("Answer Claude").click();
    await saved;
    ana.page.on("dialog", (dialog) => dialog.accept());
    await ana.page.reload();
    await expect(main(ana)).toContainText("Ana answered: The older one");
    await expect(main(ana)).not.toContainText("Your text wasn't used");
    await expect
      .poll(() => ana.page.evaluate(() => JSON.stringify(sessionStorage)))
      .not.toContain(extra || "choice 1");
  });

test("Ana answers a waiting agent, also with a reply, and decides about a command", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const { ana, bo } = await startTeam(open);
  await startClaude(ana, newRunner());
  await expect(main(ana)).toContainText("It works on this ticket now.");

  // The pretend agent asks only simple things. So the server's answers get a question here, and the page's go here.
  let asked: RunQuestion | undefined;
  const sent: unknown[] = [];
  let refusal = "";
  let later = 0; // how far the server's clock went on
  let response = Promise.resolve();
  const holdResponse = () => {
    let release!: () => void;
    response = new Promise<void>((resolve) => {
      release = resolve;
    });
    return release;
  };
  for (const { page } of [ana, bo]) {
    await page.route(/\/tickets\/[^/]+\/runs$/, async (route) => {
      const answer = await route.fetch().catch(() => undefined);
      const found = await answer?.json().catch(() => undefined);
      if (!found) return route.abort().catch(() => {}); // the page was loaded again meanwhile
      const { runs } = found;
      if (asked)
        Object.assign(runs[0], {
          state: "paused",
          question: asked,
          computerOwner: runs[0].starter, // Ana, who has the laptop
        });
      return route.fulfill({
        headers: { Date: new Date(Date.now() + later).toUTCString() },
        json: { runs },
      });
    });
    await page.route(/\/runs\/[^/]+\/(answer|decision)$/, async (route) => {
      sent.push(route.request().postDataJSON());
      await response;
      return refusal
        ? route.fulfill({
            status: 409,
            json: { code: "question_answered", message: refusal },
          })
        : route.fulfill({ status: 204 });
    });
  }
  await ana.page.route(/\/messages\/[^/]+\/replies/, async (route) => {
    const answer = await route.fetch().catch(() => undefined);
    const text = await answer?.text().catch(() => undefined);
    if (!answer || text === undefined) return route.abort().catch(() => {});
    return route.fulfill({
      response: answer,
      body: text.replaceAll("Claude started on", "Claude has a question on"),
    });
  });
  const ask = async (question: Partial<RunQuestion>) => {
    asked = {
      number: 1,
      kind: "question",
      text: "Which account should win?\n<b>Old</b> ones exist twice.",
      choices: ["The older one", "The one used last"],
      askedAt: new Date(Date.now() - 3_600_000).toISOString(), // before our line in the thread
      ...question,
    };
    await ana.page.reload();
  };

  await ask({});
  await expect(main(ana)).toContainText("Needs you");
  await expect(card(ana)).toContainText("<b>Old</b> ones"); // plain text
  await expect(thread(ana)).toContainText("Which account should win?");
  await ana.button("Answer Claude").click();
  await expect(card(ana)).toContainText("Choose an answer.");
  const choices = card(ana).getByRole("group", {
    name: "Which account should win? <b>Old</b> ones exist twice.",
    exact: true,
  });
  await expect(choices).toHaveAccessibleDescription(/Choose an answer\./);
  await card(ana).getByRole("radio", { name: "The older one" }).check();
  await expect(choices).toHaveAccessibleDescription("");
  await card(ana).getByRole("textbox").fill("But ask Bo");
  // An answer that isn't sent yet survives a reload, with the choice that it belongs to.
  ana.page.once("dialog", (dialog) => dialog.accept());
  await ana.page.reload();
  await expect(card(ana).getByRole("textbox")).toHaveValue("But ask Bo");
  await expect(
    card(ana).getByRole("radio", { name: "The older one" }),
  ).toBeChecked();
  await ana.button("Answer Claude").click();
  await expect
    .poll(() => sent)
    .toEqual([{ question: 1, text: "The older one\nBut ask Bo" }]);

  // Bo may not use Claude, but Ana can pass on what he writes.
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await expect(main(bo)).toContainText("Ana can answer.");
  await expect(bo.button("Answer Claude")).toHaveCount(0);
  await bo.button("Join channel").click();
  await thread(bo).getByRole("textbox").fill("Keep the newest");
  await bo.page.keyboard.press("Enter");
  const reply = (person: Person) =>
    thread(person).getByRole("listitem").filter({ hasText: "Keep the newest" });
  await expect(reply(bo)).toBeVisible();
  await reply(bo).hover();
  await expect(bo.button("Use as answer")).toHaveCount(0);
  await reply(ana).hover();
  await reply(ana).getByRole("button", { name: "Use as answer" }).click();
  await expect(reply(ana)).toContainText("Give this reply to Claude");
  const confirmation = reply(ana).getByRole("group", {
    name: "Give this reply to Claude as the answer?",
  });
  await expect(confirmation.getByText("Keep the newest")).toBeVisible();
  await expect(confirmation).toHaveAccessibleDescription(
    /Claude gets the text and the name Bo, and goes on\. Keep the newest By Bo/,
  );
  await reply(ana)
    .getByRole("group")
    .getByRole("button", { name: "Use as answer" })
    .click();
  await expect
    .poll(() => sent[1])
    .toEqual({
      question: 1,
      text: "Keep the newest",
      messageId: expect.any(String),
    });

  await ask({});
  await card(ana).getByRole("radio", { name: "The older one" }).check();
  const field = card(ana).getByRole("textbox");
  const extra = `${"a".repeat(9_999)}😀`;
  await field.fill(extra);
  await ana.button("Answer Claude").click();
  await expect(card(ana)).toContainText("That's 10,014 characters.");
  await card(ana).getByRole("radio", { name: "Another answer" }).check();
  await field.fill(`${extra}b`);
  await ana.button("Answer Claude").click();
  await expect(card(ana)).toContainText(
    "That's 10,001 characters. An answer can have 10,000.",
  );
  await expect(field).toHaveValue(`${extra}b`);
  expect(sent).toHaveLength(2);
  await field.fill(extra);
  await ana.button("Answer Claude").click();
  await expect.poll(() => sent[2]).toEqual({ question: 1, text: extra });

  // Someone else was faster. What Ana typed isn't lost.
  await ask({});
  await card(ana).getByRole("radio", { name: "Another answer" }).check();
  await card(ana).getByRole("textbox").fill("My long answer");
  refusal = "Try again.";
  const releaseAnswer = holdResponse();
  await ana.button("Answer Claude").click();
  await expect(card(ana)).toContainText("Sending…");
  await expect(card(ana).getByRole("textbox")).not.toBeEditable();
  // The page then looks at the runs again. That must be over before Bo answers.
  const looked = ana.page.waitForResponse(/\/tickets\/[^/]+\/runs$/);
  releaseAnswer();
  await expect(main(ana)).toContainText("Try again.");
  await looked;
  await expect(card(ana).getByRole("textbox")).toBeEditable();
  await expect(card(ana).getByRole("textbox")).toHaveValue("My long answer");
  refusal = "Bo has already answered this.";
  if (asked)
    asked.answer = {
      author: "Bo",
      answeredAt: new Date().toISOString(),
      text: "None",
    };
  await ana.button("Answer Claude").focus();
  await ana.page.keyboard.press("Enter");
  await expect(main(ana)).toContainText("Bo has already answered this.");
  await expect(main(ana)).toContainText("“My long answer”");
  await expect(main(ana)).toContainText("It goes on in a moment.");
  await expect(main(ana)).toContainText("Bo answered: None");
  await expect(card(ana)).toHaveCount(0);
  await expect(main(ana).getByText("Bo answered: None")).toBeFocused();
  refusal = "";

  // A command: only for the owner of the computer.
  await ask({
    kind: "command",
    text: "go test ./... t\u0435st",
    choices: [],
    until: new Date(Date.now() + 28 * 60_000).toISOString(),
    reason: "To see whether it works.",
    filesChanged: 2,
    forRunAllowed: true,
  });
  await expect(card(ana)).toContainText("go test ./...");
  await expect(card(ana)).toContainText("28 min left");
  await expect(card(ana)).toContainText("unusual letters");
  await expect(card(ana)).toContainText("the files as they are at that moment");
  await expect(card(ana)).toContainText("can change the scripts");
  await expect(work(ana)).toContainText("Needs you");
  await bo.page.reload();
  await expect(main(bo)).toContainText("Only Ana can decide this until");
  await expect(work(bo)).toContainText("Waiting");
  await expect(work(bo)).not.toContainText("Needs you");
  await expect(work(bo)).toContainText("Why, says Claude");
  await expect(work(bo)).toContainText("To see whether it works.");
  await expect(bo.button("Allow once")).toHaveCount(0);
  await ana.page.setViewportSize({ width: 375, height: 800 });
  await fits(ana);
  for (const [button, decision] of [
    ["Allow once", "once"],
    ["Allow for this run", "run"],
    ["Refuse", "refuse"],
  ] as const) {
    const before = sent.length;
    const releaseDecision = holdResponse();
    const choice = ana.button(button);
    expect((await choice.boundingBox())?.height).toBeGreaterThanOrEqual(44);
    await choice.click();
    await expect(card(ana)).toContainText("Sending decision…");
    for (const choice of ["Allow once", "Allow for this run", "Refuse"])
      await expect(ana.button(choice)).toBeDisabled();
    await ana
      .button(button === "Refuse" ? "Allow once" : "Refuse")
      .press("Enter");
    releaseDecision();
    await expect(card(ana)).not.toContainText("Sending decision…");
    await expect.poll(() => sent[before]).toEqual({ question: 1, decision });
    expect(sent).toHaveLength(before + 1);
  }

  await ana.page.clock.install();
  for (const button of ["Allow once", "Refuse", "Stop Claude"]) {
    // Her clock is 20 minutes fast, so by her clock the time is over at once.
    const now = Date.now() + later;
    await ana.page.clock.setSystemTime(now + 20 * 60_000);
    await ask({
      kind: "command",
      text: "go test ./...",
      choices: [],
      until: new Date(now + 60_000).toISOString(),
    });
    await expect(ana.button("Allow once")).toBeVisible();
    await ana.button(button).focus();
    later += 70_000;
    await ana.page.clock.fastForward(70_000);
    const refused = main(ana).getByText(
      /Nobody decided in time, so the command is refused/,
    );
    await expect(refused).toBeVisible();
    await expect(
      button === "Stop Claude" ? ana.button(button) : refused,
    ).toBeFocused();
  }
});

test("Ana allows a command on her computer once, and the agent goes on by itself", {
  tag: "@webkit-first",
}, async ({ open, newRunner }) => {
  const { ana } = await startTeam(open);
  const laptop = newRunner();
  await startClaude(ana, laptop, async () => {
    await laptop.approveOnPage("PAY");
    laptop.letAgentWant();
  });
  await expect(card(ana)).toContainText("pnpm add zod", slowStart);
  await expect(card(ana)).toContainText("The form needs it.");

  await ana.page.getByRole("link", { name: "My work" }).click();
  await expect(main(ana).getByRole("listitem")).toHaveText([
    /PAY-1 Paying fails.*pnpm add zod.*Claude needs your yes for this/,
  ]);
  // On a phone, the row leads right to the question, and not to the top of the ticket.
  await ana.page.setViewportSize({ width: 375, height: 800 });
  await main(ana).getByRole("listitem").getByRole("link").click();
  await expect(card(ana)).toBeInViewport();
  await ana.page.setViewportSize({ width: 1280, height: 800 });
  const inbox = ana.page.getByRole("link", { name: /^Inbox/ });
  await inbox.click();
  const asks = main(ana)
    .getByRole("listitem")
    .filter({ hasText: "Claude needs you on PAY-1" });
  await asks.getByRole("link", { name: "Open question" }).click();
  await ana.button("Allow once").click();
  await expect(card(ana)).toHaveCount(0);
  await expect(main(ana)).toContainText("It works on this ticket now.");
  await expect(main(ana)).toContainText("You allowed: pnpm add zod");
  laptop.letAgentFinish();
  await expect(main(ana)).toContainText("It says that it has finished.");
  await expect(main(ana)).toContainText("Changed 1 file");
  await inbox.click();
  await expect(main(ana)).toContainText("Claude finished PAY-1");
  await expect(asks).toHaveCount(0);
});

test("a reply keeps its place when Ana closes the question or the run stops", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const { ana } = await startTeam(open);
  const laptop = newRunner();
  laptop.letAgentAsk();
  await startClaude(ana, laptop);
  await expect(card(ana)).toBeVisible(slowStart);
  await thread(ana).getByRole("textbox").fill("Use the newest");
  await ana.page.keyboard.press("Enter");
  const reply = thread(ana)
    .getByRole("listitem")
    .filter({ hasText: "Use the newest" });
  const action = (name: string) =>
    reply.getByRole("button", { name, exact: true });
  for (const name of ["Use as answer", "Send to Claude"]) {
    await action(name).press("Enter");
    await expect(reply.getByRole("group")).toBeVisible();
    await ana.page.keyboard.press("Escape");
    await expect(reply).toBeFocused();
  }

  const other = await ana.page.context().newPage();
  await other.goto(ana.page.url());
  await other.getByRole("radio", { name: "The older one" }).focus();
  await action("Use as answer").press("Enter");
  await expect(action("Don't use it")).toBeFocused();
  const stop = await ana.page.context().newPage();
  await stop.goto(ana.page.url());
  await stop.getByRole("button", { name: "Stop Claude" }).press("Enter");
  await expect(reply.getByRole("group")).toHaveCount(0);
  await expect(reply).toBeFocused();
  await expect(action("Edit")).toBeVisible();
  await expect(
    other.getByText("This run is over, so nobody can answer it any more."),
  ).toBeFocused();
});

test("confirming a reply returns to it unless Ana moved on", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const { ana } = await startTeam(open);
  const laptop = newRunner();
  laptop.letAgentAsk();
  await startClaude(ana, laptop);
  await expect(card(ana)).toBeVisible(slowStart);
  const box = thread(ana).getByRole("textbox");
  const other = await ana.page.context().newPage();
  await other.goto(ana.page.url());
  const draft = other.getByRole("textbox", { name: "Reply", exact: true });
  for (const name of ["Send to Claude", "Use as answer"]) {
    const text = name === "Send to Claude" ? "Check both" : "Use the newest";
    await box.fill(text);
    await box.press("Enter");
    // Once Claude has its answer, the question shows the same words.
    const own = { hasText: text, hasNotText: "Claude has a question" };
    const reply = thread(ana).getByRole("listitem").filter(own);
    if (name === "Use as answer") {
      await other
        .getByRole("listitem")
        .filter(own)
        .getByRole("button", { name })
        .press("Enter");
      await draft.focus();
    }
    const button = reply.getByRole("button", { name, exact: true });
    await button.press("Enter");
    await reply.getByRole("group").getByRole("button", { name }).press("Enter");
    await expect(reply).toBeFocused();
  }
  await expect(other.getByText(/Ana answered/).first()).toBeVisible();
  await expect(draft).toBeFocused();
});

test("Ana keeps her draft when she answers on another page and Claude asks again", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startTeam(open);
  const laptop = newRunner();
  laptop.letAgentAsk();
  await startClaude(ana, laptop);
  await expect(card(ana)).toBeVisible(slowStart);
  await thread(ana).getByRole("textbox").fill("Keep the newest");
  await ana.page.keyboard.press("Enter");
  const reply = thread(ana)
    .getByRole("listitem")
    .filter({ hasText: "Keep the newest" });
  const another = card(ana).getByRole("radio", { name: "Another answer" });
  const box = card(ana).getByRole("textbox");
  await another.check();
  await box.fill("Half an answer");
  await reply.hover();
  await reply.getByRole("button", { name: "Use as answer" }).click();
  const confirm = reply.getByText("Give this reply to Claude as the answer?");
  await expect(confirm).toBeVisible();

  const second = await ana.page.context().newPage();
  await second.goto(ana.page.url());
  await second.getByRole("radio", { name: "The older one" }).check();
  laptop.letAgentAsk();
  await second.getByRole("button", { name: "Answer Claude" }).click();
  await expect(reply).toContainText("That question is no longer open.");
  await second.close();

  await expect(another).toBeVisible(slowStart);
  await expect(confirm).toHaveCount(0);
  await another.check();
  await expect(box).toHaveValue("");
  await box.fill("My second answer");
  await expect(main(ana)).toContainText("“Half an answer”");
  await expect(ana.button("Copy the text")).toBeVisible();
  await ana.button("Answer Claude").click();
  await expect(main(ana)).toContainText("You answered: My second answer");
  await expect(main(ana)).toContainText("“Half an answer”");
  laptop.letAgentFinish();
});

test("a ticket edit warns Ana while Claude waits for an answer or works", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startTeam(open);
  const laptop = newRunner();
  laptop.letAgentAsk();
  await startClaude(ana, laptop);
  await expect(card(ana)).toBeVisible(slowStart);
  const notice =
    "The ticket changed since Claude started, and Claude doesn't know that. To tell it, write in the thread and choose “Send to Claude” there.";
  async function edit(text: string) {
    await ana.button("Edit title and description").click();
    await description(ana).fill(text);
    await ana.button("Save changes").click();
    await expect(ana.button("Edit title and description")).toBeVisible();
  }
  await edit("Only on Tuesday");
  await expect(work(ana)).toContainText(notice);
  await edit("");
  await expect(work(ana)).not.toContainText(notice);
  await card(ana).getByRole("radio", { name: "The older one" }).check();
  await ana.button("Answer Claude").click();
  await expect(work(ana)).toContainText("It works on this ticket now.");
  await edit("Only on Friday");
  await expect(work(ana)).toContainText(notice);
  laptop.letAgentFinish();
  await expect(work(ana)).toContainText("It says that it has finished.");
  await expect(work(ana)).not.toContainText(notice);
});

test("one ticket from Bo's reply through a command and a second review", async ({
  open,
  newRunner,
}) => {
  test.slow();
  const { ana, bo } = await startTeam(open);
  const laptop = newRunner();
  const general = ana.page.url();
  const base = general.split("/c/")[0];
  const tab = () => ana.page.context().newPage();
  // Only this tab can show notifications. Keep the click even after dismissal.
  const notices = await tab();
  await notices.addInitScript(() => {
    class Notice {
      static permission = "granted";
      onclick?: () => void;
      constructor(title: string) {
        const item = document.createElement("button");
        item.textContent = title;
        item.className = "pretend-notice";
        item.onclick = () => this.onclick?.();
        document.body.append(item);
        this.item = item;
      }
      item: HTMLButtonElement;
      close() {
        this.item.hidden = true;
      }
    }
    Object.defineProperty(window, "Notification", { value: Notice });
  });
  await notices.goto(general);
  await expect(
    notices.getByRole("heading", { name: "# general" }),
  ).toBeVisible();
  laptop.letAgentAsk();
  await startClaude(ana, laptop, async () => {
    await laptop.showChanges("PAY");
    await laptop.approveOnPage("PAY");
  });
  const first = "Which account should win?";
  const command = "pnpm add zod";
  const second = "How many attempts?";
  await expect(card(ana)).toContainText(first, slowStart);
  await expect(thread(ana)).toContainText("Claude started on PAY-1");
  await expect(
    card(ana).getByRole("radio", { name: "The older one" }),
  ).toBeVisible();
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await bo.button("Join channel").click();
  const project = ana.page.url().replace(/\/t\/.*$/, "");
  const [board, list, mine, inbox, his] = await Promise.all([
    tab(),
    tab(),
    tab(),
    tab(),
    bo.page.context().newPage(),
  ]);
  await Promise.all([
    board.goto(`${project}/board`),
    list.goto(project),
    mine.goto(`${base}/my-work`),
    inbox.goto(`${base}/inbox`),
    his.goto(`${base}/inbox`),
  ]);
  const draft = thread(ana).getByRole("textbox", {
    name: "Reply",
    exact: true,
  });
  await draft.fill("Keep this for later");
  const latest = work(ana).locator(".ticket-runs > li").first();
  const alerts = notices.locator(".pretend-notice");
  const old = alerts.first();
  const rows = mine.getByRole("main").getByRole("listitem");
  const check = async (
    status: "In progress" | "In review" | "Done",
    question?: string,
  ) => {
    const review = status === "In review";
    const needs = !!question;
    const state = needs
      ? "Needs you"
      : status === "In progress"
        ? "Working"
        : "Finished";
    await expect(latest.locator(".w-run-state .w-label")).toHaveText(
      state,
      slowStart,
    );
    await expect(ana.page.getByLabel("Status")).toHaveValue(
      status.toLowerCase().replace(" ", "_"),
    );
    await expect(draft).toHaveValue("Keep this for later");
    if (question) {
      await expect(card(ana)).toContainText(question);
      await expect(thread(ana)).toContainText(question);
      await expect(work(bo)).toContainText("Waiting");
      await expect(work(bo)).not.toContainText("Needs you");
    } else {
      await expect(card(ana)).toHaveCount(0);
      if (status !== "In progress")
        await expect(thread(ana)).toContainText("Claude finished PAY-1");
    }
    const column = board.getByRole("region", { name: status, exact: true });
    const row = list.locator(".ticket-row", { hasText: "PAY-1" });
    await expect(row).toContainText(status);
    for (const place of [column.locator("[data-ticket]"), row]) {
      await expect(place).toContainText("Paying fails");
      await expect(place.getByText("Needs you")).toHaveCount(Number(needs));
      await expect(place.getByText("Waits for a decision")).toHaveCount(
        Number(review),
      );
    }
    await expect(rows).toHaveCount(Number(needs || review));
    if (needs || review)
      await expect(rows).toContainText(question ?? "Finished by Claude");
    else
      await expect(mine.getByText("Nothing is assigned to you")).toBeVisible();
    // Reopen the inbox so a row held in place while reading cannot hide a change.
    await Promise.all([inbox.reload(), his.reload()]);
    for (const page of [inbox, his]) {
      await expect(
        page.getByRole("link", { name: "Done items" }),
      ).toBeVisible();
      const here = page.getByRole("main");
      await expect(
        here.getByRole("link", { name: "Open question" }),
      ).toHaveCount(Number(page === inbox && needs));
      await expect(here.getByRole("link", { name: "Open run" })).toHaveCount(
        Number(page === inbox && review),
      );
    }
    const visible = notices.locator(".pretend-notice:visible");
    await expect(visible).toHaveCount(Number(needs || review));
    if (needs || review)
      await expect(visible).toContainText(
        needs ? "Claude needs you on PAY-1" : "Claude finished PAY-1",
      );
  };

  await check("In progress", first);
  await card(ana).getByRole("radio", { name: "Another answer" }).check();
  await card(ana).getByRole("textbox").fill("Half an answer");
  await thread(bo).getByRole("textbox").fill("Use the older account");
  await bo.page.keyboard.press("Enter");
  const reply = thread(ana)
    .getByRole("listitem")
    .filter({ hasText: "Use the older account" });
  await expect(reply).toBeVisible();
  await check("In progress", first);
  await reply.hover();
  const use = { name: "Use as answer" };
  await reply.getByRole("button", use).click();
  laptop.letAgentWant();
  const chosen = ana.page.waitForRequest(/\/runs\/[^/]+\/answer$/);
  await reply.getByRole("group").getByRole("button", use).press("Enter");
  expect((await chosen).postDataJSON()).toEqual({
    question: 1,
    text: "Use the older account",
    messageId: expect.any(String),
  });
  await check("In progress", command);
  await expect(thread(ana)).toContainText("This question is closed.");
  await expect(latest).toContainText("Half an answer");
  await expect(work(bo)).toContainText("Only Ana can decide");
  await ana.button("Allow once").click();
  await check("In progress");
  await expect(thread(ana)).toContainText("Ana allowed the command once.");
  laptop.letAgentFinish();
  await check("In review");
  await expect(latest).toContainText("Paying is tried again.");
  const changes = await tab();
  const read = async () => {
    const href = await latest
      .getByRole("link", { name: "Read the changes" })
      .getAttribute("href");
    if (!href) throw new Error("No changes link");
    await changes.goto(new URL(href, ana.page.url()).href);
  };
  await read();
  const lines = changes.getByRole("table", { name: "retry.txt" });
  await expect(lines).toContainText("Try again");
  const comments = changes.getByRole("region", { name: "Comments" });
  async function comment(text: string) {
    await lines.getByRole("button", { name: "Comment on line 1" }).click();
    await lines.getByRole("textbox", { name: "Comment on line 1" }).fill(text);
    await lines.getByRole("button", { name: "Add comment" }).click();
    await expect(comments).toContainText(text);
    await check("In review");
  }
  await comment("Try three times");
  await comment("Say when to stop");
  await comments
    .getByRole("listitem")
    .filter({ hasText: "Try three times" })
    .getByRole("button", { name: /Edit/ })
    .click();
  await comments.getByLabel("Your comment").fill("Try twice");
  await comments.getByRole("button", { name: "Save comment" }).click();
  await expect(comments).toContainText("Try twice");
  await check("In review");
  await comments.getByLabel("Comment on the whole result").fill("Unsent note");
  await changes.getByRole("button", { name: "Send back to Claude" }).click();
  const send = changes.getByRole("group", { name: /^Send this back/ });
  for (const name of [/Try twice/, /Say when to stop/])
    await expect(send.getByRole("checkbox", { name })).toBeChecked();
  await expect(send).not.toContainText("Try three times");
  laptop.keepAgentWorking();
  laptop.letAgentRevise();
  await send.getByRole("button", { name: "Send back" }).click();
  const unsent = comments.getByLabel("Your comment that wasn't added");
  await expect(unsent).toHaveValue("Unsent note");
  await check("In progress", second);
  await expect(latest).toContainText("It goes on from run 1");
  await expect(latest).not.toContainText("Half an answer");
  await expect(thread(ana)).toContainText("Ana allowed the command once.");
  await old.evaluate((button) => {
    if (button instanceof HTMLButtonElement) button.click();
  });
  const target = notices.locator(".ticket-runs > li").first();
  await expect(target).toBeFocused();
  await expect(target).toContainText(second);
  await notices.getByRole("link", { name: /^# general/ }).click();

  // Only the phone's clock moves. The server keeps its real deadline.
  await mine.setViewportSize({ width: 375, height: 800 });
  await mine.clock.setFixedTime(Date.now() + 12 * 60 * 60 * 1000);
  await mine.reload();
  await check("In progress", second);
  await rows.getByRole("link").click();
  const phone = mine.getByRole("region", { name: "Claude asks" });
  await expect(phone).toBeInViewport();
  await phone.getByRole("radio", { name: "Two", exact: true }).check();
  await phone.getByRole("button", { name: "Answer Claude" }).click();
  await expect(thread(ana)).toContainText("Ana answered. “Two”");
  await mine.goBack();
  await check("In progress");
  laptop.letAgentFinish();
  await check("In review");
  await expect(latest).toContainText("Paying stops after two attempts.");
  await expect(unsent).toHaveValue("Unsent note");
  changes.once("dialog", (dialog) => dialog.accept());
  await read();
  await expect(lines).toContainText("Try twice. Then stop.");
  await expect(changes.getByRole("main")).toContainText(
    "all changes since run 1",
  );
  await changes.getByText("Sent back with 2 comments").click();
  const sent = changes.locator("details", { hasText: "Sent back with" });
  await expect(sent).toContainText("Try twice");
  await expect(sent).toContainText("Say when to stop");
  await expect(sent).not.toContainText("Try three times");
  await changes.getByRole("button", { name: "Accept result" }).click();
  await changes
    .getByRole("group", { name: /^Accept the result/ })
    .getByRole("button", { name: "Accept result" })
    .click();
  await check("Done");
  await expect(latest).toContainText("Accepted by Ana");
  await expect(work(bo)).toContainText("Accepted by Ana");
});

test("Ana reads what became of an answer that the server didn't confirm", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startTeam(open);
  const laptop = newRunner();
  laptop.letAgentAsk();
  await startClaude(ana, laptop);
  const choice = card(ana).getByRole("radio", { name: "The older one" });
  await choice.check(slowStart);
  const lost = main(ana).getByText("your answer may not have arrived");
  let arrives = false;
  await ana.page.route(/\/runs\/[^/]+\/answer$/, async (route) => {
    if (arrives) await route.fetch();
    await route.abort();
  });
  await ana.button("Answer Claude").click();
  await expect(lost).toBeVisible();
  await expect(choice).toBeChecked();

  // This time only the reply gets lost. The run has the answer, so nothing is left to worry about.
  arrives = true;
  await ana.button("Answer Claude").click();
  await expect(main(ana)).toContainText("The older one", slowStart);
  await expect(card(ana)).toHaveCount(0);
  await expect(lost).toHaveCount(0);
});

test("Bo reads in the channel's thread what Claude asks, and what Ana answered", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  const laptop = newRunner();
  await laptop.connectClaude();
  await connectComputer(ana, laptop);
  await createAgent(ana, "Claude");
  await startProject(ana);
  await laptop.command("allow", "PAY", laptop.newProject("checkout"));
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  const first = ana.page.getByRole("textbox", { name: "Reply" });
  await first.fill("One line\n".repeat(30));
  await first.press("Enter");

  // The thread is open before Claude starts. The question comes into it by itself.
  const { page } = bo;
  await openProject(bo);
  await main(bo).getByRole("link", { name: "shop" }).click();
  await bo.button("Join channel").click();
  await page.getByRole("link", { name: /^1 reply/ }).click();
  const beside = page.getByRole("complementary", {
    name: "Thread in #shop",
  });
  const reply = page.getByRole("textbox", { name: "Reply" });
  await expect(beside.getByText("One line").first()).toBeVisible();

  laptop.letAgentAsk();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  const asked = beside.locator(".run-question-in-thread");
  await expect(asked).toContainText("Which account should win?", slowStart);
  await expect(asked).toContainText("The older one");
  await expect(asked).toBeInViewport({ ratio: 1 });
  // Answering stays on the ticket's page.
  await reply.fill("The older one, I think");
  await reply.press("Enter");
  await beside.getByText("The older one, I think").hover();
  await expect(beside.getByRole("button", { name: "Edit" })).toBeVisible();
  await expect(
    beside.getByRole("button", { name: "Use as answer" }),
  ).toHaveCount(0);

  await card(ana).getByRole("radio", { name: "The older one" }).check();
  await ana.button("Answer Claude").click();
  await expect(asked).toContainText("Ana answered. “The older one”");

  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  await expect(asked).toContainText("Ana answered. “The older one”");
  await fits(bo);
});

test("a phone answer stays beside the laptop draft when the run ends", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startTeam(open);
  const laptop = newRunner();
  laptop.letAgentAsk();
  await startClaude(ana, laptop);
  await expect(card(ana)).toBeVisible(slowStart);
  await card(ana).getByRole("radio", { name: "Another answer" }).check();
  await card(ana).getByRole("textbox").fill("Keep both");
  const phone = await open("Ana", { phone: true });
  await phone.signIn("a few random words");
  await phone.page.goto(ana.page.url());
  let answers = 0;
  for (const device of [ana, phone]) {
    device.page.on("request", (request) => {
      if (/\/runs\/[^/]+\/answer$/.test(request.url())) answers++;
    });
  }
  await card(phone).getByRole("radio", { name: "The older one" }).check();
  await phone.button("Answer Claude").click();
  await expect(card(ana)).toHaveCount(0);
  await expect(main(ana)).toContainText("Ana answered: The older one");
  await expect(main(ana)).toContainText("“Keep both”");
  laptop.letAgentFinish();
  await expect(main(ana)).toContainText(
    "It says that it has finished.",
    slowStart,
  );
  await expect(main(ana)).toContainText("Ana answered: The older one");
  await expect(ana.button("Copy the text")).toBeVisible();
  await expect(ana.button("Answer Claude")).toHaveCount(0);
  expect(answers).toBe(1);
});
