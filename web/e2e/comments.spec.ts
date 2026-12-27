import { type Dialog, expect, type Page } from "@playwright/test";
import {
  connectComputer,
  createAgent,
  fits,
  letUseWorkspace,
} from "./agentPages";
import { type Open, startTeam, test } from "./journey";
import type { Person } from "./person";
import type { Runner } from "./runner";
import { main, openProject, startProject, title } from "./ticketing";

/** Claude works on PAY-1 on Ana's computer. Bo is in the team, but may not use Claude. */
async function workingRun(open: Open, laptop: Runner, largeReview = false) {
  const { ana, bo } = await startTeam(open);
  await connectComputer(ana, laptop);
  await createAgent(ana, "Claude");
  await letUseWorkspace(ana, "Claude");
  await startProject(ana);
  await laptop.connectClaude();
  expect(
    await laptop.command(
      "allow",
      "PAY",
      laptop.newProject("checkout", undefined, largeReview),
    ),
  ).toContain("Allowed.");
  await laptop.showChanges("PAY");
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("It works on this ticket now.");
  return { ana, bo };
}

/** Every question before a start says it. */
const mayUse =
  "Claude can also read all public channels and their tickets, comment on this ticket, create up to 10 tickets and suggest up to 10 changes to other tickets.";

async function reload({ page }: Person) {
  const agree = (dialog: Dialog) => dialog.accept();
  page.on("dialog", agree);
  await page.reload();
  page.off("dialog", agree);
}

const work = (person: Person) =>
  person.page.getByRole("region", { name: "Work by agents" });
const comments = (person: Person) =>
  person.page.getByRole("region", { name: "Comments" });

test("Ana can shorten a long comment without losing the end", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await workingRun(open, laptop);
  laptop.letAgentFinish();
  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  const sent: string[] = [];
  ana.page.on("request", (request) => {
    if (request.method() === "POST" && request.url().endsWith("/comments"))
      sent.push(request.postDataJSON().text);
  });
  const field = comments(ana).getByLabel("Comment on the whole result");
  const text = `${"a".repeat(9_999)}😀`;
  await field.fill(`${text}b`);
  await ana.button("Add comment").click();
  await expect(comments(ana)).toContainText(
    "That's 10,001 characters. A comment can have 10,000.",
  );
  await expect(field).toHaveValue(`${text}b`);
  expect(sent).toHaveLength(0);
  await field.fill(text);
  await ana.button("Add comment").click();
  await expect(field).toHaveValue("");
  expect(sent).toEqual([text]);
});

test("what Bo writes in the thread after the end goes back to Claude as a comment", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await workingRun(open, laptop);
  const reply = (text: string) =>
    ana.page
      .getByRole("region", { name: "Thread of PAY-1" })
      .getByRole("listitem")
      .filter({ hasText: text });
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await bo.button("Join channel").click();
  const write = async (text: string) => {
    await bo.page.getByLabel("Reply", { exact: true }).fill(text);
    await bo.button("Send").click();
    await expect(reply(text)).toBeVisible();
  };
  await write("Good luck");
  laptop.letAgentFinish();
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_review");
  await write("Please try only twice.");

  const add = { name: "Add as a comment" };
  await reply("Good luck").hover(); // from before the end
  await expect(reply("Good luck").getByRole("button", add)).toHaveCount(0);
  await reply("Please try").hover();
  await reply("Please try").getByRole("button", add).click();
  const question = reply("Please try").getByRole("group");
  await expect(question).toContainText("doesn't read this thread");
  await question.getByRole("button", add).click();
  await expect(question).toContainText("It's a comment on the result now");
  await expect(question.getByRole("button", { name: "Close" })).toBeFocused();
  await question.getByRole("link", { name: "See the comments" }).click();
  await expect(comments(ana)).toContainText("Bo wrote: Please try only twice.");
  await expect(ana.button("Send back to Claude")).toBeVisible();
});

/** The lines come late, so the page grows while people are on their way to the comments. */
async function sixtyFiles({ page }: Person) {
  const files = Array.from({ length: 60 }, (_, at) => ({
    number: at + 1,
    name: `part-${at + 1}.txt`,
    kind: "added",
    added: 15,
    removed: 0,
    hidden: 0,
    executable: false,
  }));
  const lines = Array.from({ length: 15 }, (_, at) => `+Change ${at + 1}`);
  await page
    .context()
    .route(/\/runs\/[^/]+\/changes(\/\d+)?$/, async (route) => {
      const number = Number(
        /\/changes\/(\d+)$/.exec(route.request().url())?.[1],
      );
      if (!number) return route.fulfill({ json: { state: "here", files } });
      await new Promise((done) => setTimeout(done, 200));
      return route.fulfill({
        json: {
          file: files[number - 1],
          parts: [{ oldStart: 0, newStart: 1, lines, hidden: [] }],
        },
      });
    });
}

test("“See the comments” leads to the comments below sixty files", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const laptop = newRunner();
  const { ana } = await workingRun(open, laptop);
  await sixtyFiles(ana);
  laptop.letAgentFinish();
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_review");
  const { page } = ana;
  const ticket = page.url();
  await page.getByLabel("Reply", { exact: true }).fill("Try only twice.");
  await ana.button("Send").click();
  const reply = page
    .getByRole("region", { name: "Thread of PAY-1" })
    .getByRole("listitem")
    .filter({ hasText: "Try only twice." });

  // Ana has read this result before, so her place in the files is kept.
  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  await page
    .locator(".changes-index")
    .getByRole("button", { name: "part-30.txt" })
    .click();
  const read = page.locator('[data-file="30"]');
  await expect(read.getByRole("table")).toBeInViewport();
  await page.goto(ticket);

  await reply.hover();
  await reply.getByRole("button", { name: "Add as a comment" }).click();
  const question = reply.getByRole("group");
  await question.getByRole("button", { name: "Add as a comment" }).click();
  const link = question.getByRole("link", { name: "See the comments" });
  const address = new URL((await link.getAttribute("href")) ?? "", ticket).href;
  const arrives = async (at: Page) => {
    const heading = at.getByRole("heading", { name: "Comments", exact: true });
    await expect(heading).toBeFocused();
    await expect(
      at.getByRole("region", { name: "Comments", exact: true }),
    ).toContainText("Try only twice.");
    await at.waitForTimeout(1000); // the lines near it are there by then
    await expect(heading).toBeInViewport({ ratio: 1 });
    const bar = await at.locator(".changes-progress").boundingBox();
    const box = await heading.boundingBox();
    expect(box?.y).toBeGreaterThanOrEqual(
      (bar?.y ?? 0) + (bar?.height ?? 0) - 1,
    );
  };
  await link.click();
  await arrives(page);

  const tab = await page.context().newPage();
  await tab.goto(address);
  await arrives(tab);
});

test("Bo comments on a line, and Ana sends the result back with it", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await workingRun(open, laptop);
  laptop.letAgentFinish();
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_review");
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  for (const person of [ana, bo])
    await main(person).getByRole("link", { name: "Read the changes" }).click();

  // Without a comment, there is nothing to send back.
  await expect(main(ana)).toContainText("write a comment first");
  const lines = main(bo).getByRole("table", { name: "retry.txt" });
  await expect(
    lines.getByRole("button", { name: "Comment on line 1", exact: true }),
  ).toHaveAccessibleDescription("Added: Try again");
  await lines.getByRole("button", { name: "Comment on line 1" }).click();
  const field = lines.getByRole("textbox", { name: "Comment on line 1" });
  await expect(field).toBeFocused();
  await field.fill("Twice is enuf");
  // What someone has typed is still there after the file was closed.
  await main(bo).getByText("retry.txt").first().click();
  await expect(field).toHaveCount(0);
  await main(bo).getByText("retry.txt").first().click();
  await expect(field).toHaveValue("Twice is enuf");
  const result = comments(bo).getByLabel("Comment on the whole result");
  await result.fill("Check the retry count");
  async function visitTicket() {
    await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
    await main(bo).getByRole("link", { name: "Read the changes" }).click();
  }
  await visitTicket();
  await expect(result).toHaveValue("Check the retry count");
  await expect(field).toHaveValue("Twice is enuf");
  // A phone throws a sleeping page away. Its texts come back, and only to Bo.
  await reload(bo);
  await expect(result).toHaveValue("Check the retry count");
  await expect(field).toHaveValue("Twice is enuf");
  await result.fill("");
  await lines.getByRole("button", { name: "Add comment" }).click();
  await expect(
    lines.getByRole("button", { name: "Comment on line 1" }),
  ).toBeFocused();

  await visitTicket();
  await expect(result).toHaveValue("");
  await lines.getByRole("button", { name: "Comment on line 1" }).click();
  await expect(field).toHaveValue("");
  await field.fill("Discard this");
  await lines.getByRole("button", { name: "Cancel" }).click();
  await visitTicket();
  await expect(lines).toBeVisible();
  await expect(field).toHaveCount(0);

  // Ana's open page hears about it, and only Bo can change it.
  await expect(comments(ana)).toContainText("Twice is enuf");
  await expect(comments(ana)).toContainText("retry.txt, line 1");
  await expect(ana.button("Edit your comment")).toHaveCount(0);
  await comments(bo).getByRole("button", { name: "Edit" }).click();
  await comments(bo).getByLabel("Your comment").fill("Twice is enough");
  await reload(bo);
  await expect(bo.page.getByLabel("Your comment")).toHaveCount(1);
  await expect(comments(bo).getByLabel("Your comment")).toHaveValue(
    "Twice is enough",
  );
  await bo.button("Save comment").click();
  await expect(comments(ana)).toContainText("Twice is enough");
  await expect(comments(ana)).toContainText("(edited)");
  await reload(bo);
  await expect(comments(bo)).toContainText("Twice is enough");
  await expect(bo.page.getByLabel("Your comment")).toHaveCount(0);

  const whole = comments(ana).getByLabel("Comment on the whole result");
  for (const text of ["Only for me", "A mistake"]) {
    await whole.fill(text);
    await ana.button("Add comment").click();
    await expect(comments(bo)).toContainText(text);
    await expect(whole).toHaveValue("");
  }
  await comments(ana)
    .getByRole("listitem")
    .filter({ hasText: "A mistake" })
    .getByRole("button", { name: "Remove your comment" })
    .click();
  await expect(comments(ana)).toContainText(
    "Remove this comment for everyone? You can't undo this.",
  );
  await ana.button("Remove comment").click();
  await expect(ana.heading("Comments")).toBeFocused();
  await expect(comments(bo)).not.toContainText("A mistake");

  // Bo may not use Claude. Ana chooses what it gets.
  await expect(bo.button("Send back to Claude")).toHaveCount(0);
  await ana.button("Send back to Claude").click();
  const question = ana.page.getByRole("group", { name: /^Send this back/ });
  await expect(question).toContainText("up to 60 minutes or about US$10.");
  await expect(question).toContainText(mayUse);
  await question.getByRole("checkbox", { name: /Only for me/ }).uncheck();
  await question.getByText("See the text").click();
  await expect(question.locator("pre", { hasText: "Twice" })).toBeVisible();
  await expect(question.locator("pre", { hasText: "Only for" })).toHaveCount(0);
  await ana.page.setViewportSize({ width: 375, height: 800 });
  await fits(ana);
  await comments(bo).getByRole("textbox").fill("Bo still writes this");
  await question.getByRole("button", { name: "Send back" }).press("Enter");
  await expect(main(ana).locator(".changes-went-on")).toBeFocused();
  for (const person of [ana, bo])
    await expect(main(person)).toContainText("Ana sent this back to Claude.");
  // Nobody can comment any more, but what Bo has typed isn't lost.
  await expect(bo.button("Add comment")).toHaveCount(0);
  await expect(
    comments(bo).getByLabel("Your comment that wasn't added"),
  ).toHaveValue("Bo still writes this");
  await bo.button("Discard my text").click();
  await expect(bo.heading("Comments")).toBeFocused();
  await expect(comments(bo).getByRole("textbox")).toHaveCount(0);
  await expect(comments(bo)).toContainText("sent back with run 2");
  await expect(bo.button("Edit your comment")).toHaveCount(0);

  await main(bo).getByRole("link", { name: "See run 2" }).click();
  await expect(work(bo)).toContainText("It goes on from run 1");
  await expect(bo.page.getByLabel("Status")).toHaveValue("in_review");
  await work(bo).getByText("What Claude received").first().click();
  await expect(
    work(bo).locator("pre", { hasText: "Twice is enough" }),
  ).toBeVisible();
  await expect(work(bo).getByText("Only for me")).toHaveCount(0);
  await main(bo)
    .getByRole("link", { name: "Read the changes" })
    .first()
    .click();
  await expect(main(bo)).toContainText("all changes since run 1");
  // Above the files, everyone finds what this run was asked to do.
  await main(bo).getByText("Sent back with 1 comment").click();
  const asked = main(bo).locator("details", { hasText: "Sent back with" });
  await expect(asked.getByRole("listitem")).toHaveText([
    /Bo.*retry\.txt, line 1.*Twice is enough/s,
  ]);
  await expect(asked.getByRole("button")).toHaveCount(0);
});

test("a comment that arrived just before a reload is there only once", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await workingRun(open, laptop);
  laptop.letAgentFinish();
  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  const field = comments(ana).getByLabel("Comment on the whole result");
  const list = comments(ana).getByRole("listitem");
  const address = /\/comments(\/[^/]+)?$/;

  /** The server gets what the button sends, but the page is loaded again before the answer. */
  async function loseAnswer(button: string, method: string) {
    let arrived = () => {};
    const saved = new Promise<void>((resolve) => {
      arrived = resolve;
    });
    await ana.page.route(address, async (route) => {
      if (route.request().method() !== method) return route.fallback();
      await route.fetch();
      arrived(); // and the page never hears of it
    });
    await ana.button(button).click();
    await saved;
    await reload(ana);
    await ana.page.unroute(address);
  }

  await field.fill("Check the retry count");
  await loseAnswer("Add comment", "POST");
  await expect(list).toHaveText([/Check the retry count/]);
  await expect(field).toHaveValue("");

  // The list can't be loaded yet, so the page doesn't know. Sending it again is harmless.
  await field.fill("And the color");
  await ana.page.route(address, (route) =>
    route.request().method() === "GET"
      ? route.fulfill({ json: { comments: [] } })
      : route.fallback(),
  );
  const sent: { id: string }[] = [];
  ana.page.on("request", (request) => {
    if (request.method() === "POST" && address.test(request.url()))
      sent.push(request.postDataJSON());
  });
  let arrived = () => {};
  const saved = new Promise<void>((resolve) => {
    arrived = resolve;
  });
  const hold = /\/comments$/;
  await ana.page.route(hold, async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    await route.fetch();
    arrived();
  });
  await ana.button("Add comment").click();
  await saved;
  await ana.page.unroute(hold);
  await reload(ana);
  await expect(field).toHaveValue("And the color");
  await ana.button("Add comment").click();
  await expect(field).toHaveValue("");
  await ana.page.unroute(address);
  await reload(ana);
  await expect(list).toHaveCount(2);
  expect(sent).toHaveLength(2);
  expect(sent[1]?.id).toBe(sent[0]?.id);

  await list.first().getByRole("button", { name: "Edit" }).click();
  await list.first().getByLabel("Your comment").fill("Check the limit");
  await loseAnswer("Save comment", "PATCH");
  await expect(list.first()).toContainText("Check the limit");
  await expect(comments(ana).getByLabel("Your comment")).toHaveCount(0);
});

test("Ana lets a stopped agent go on with its earlier work", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await workingRun(open, laptop);
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  // Without any work, there would be nothing to go on with.
  await expect(work(ana).getByRole("log")).toContainText("go test ./...");
  await ana.button("Stop Claude").click();
  await laptop.shows("The agent has ended: stopped");
  const goOn = ana.button("Continue with Claude");
  await expect(goOn).toBeVisible();
  await expect(ana.button("Retry with Claude")).toBeVisible();
  await expect(bo.button("Continue with Claude")).toHaveCount(0);
  await goOn.click();
  await expect(
    ana.page.getByRole("group", { name: /^Continue with/ }),
  ).toContainText("committed on the branch agent/PAY-1-1, also by people");
  await expect(
    ana.page.getByRole("group", { name: /^Continue with/ }),
  ).toContainText(mayUse);
  await ana.button("Cancel").click();
  await expect(goOn).toBeFocused();
  await goOn.click();
  await ana.button("Continue run").click();
  await expect(work(bo)).toContainText("Run 2");
  await expect(work(bo)).toContainText("It goes on from run 1");
  laptop.letAgentFinish();
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_review");
});

test("Ana accepts the first result after all, because the next run was stopped", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await workingRun(open, laptop);
  laptop.letAgentFinish();
  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  const field = ana.page.getByLabel("Comment on the whole result");
  await field.fill("Please use another color");
  await ana.button("Add comment").click();
  laptop.keepAgentWorking();
  await ana.button("Send back to Claude").click();
  await ana.button("Send back").click();
  await main(ana).getByRole("link", { name: "See run 2" }).click();
  await expect(work(ana)).toContainText("It works on this ticket now.");
  await expect(work(ana).getByRole("log")).toContainText("go test ./...");
  await ana.button("Stop Claude").click();
  await laptop.shows("The agent has ended: stopped");

  await expect(
    work(ana).getByText("This result can still be accepted"),
  ).toBeVisible();
  await expect(
    main(ana).getByRole("link", { name: "Read the changes" }),
  ).toHaveCount(2);
  await main(ana)
    .getByRole("link", { name: "Read the changes" })
    .last()
    .click();
  await expect(main(ana)).toContainText("first move PAY-1 to In review");
  await expect(ana.button("Accept result")).toHaveCount(0);
  await main(ana).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await ana.page.getByLabel("Status").selectOption("In review");
  await main(ana)
    .getByRole("link", { name: "Read the changes" })
    .last()
    .click();
  await ana.button("Accept result").click();
  await ana.button("Accept result").click();
  await expect(ana.heading("Accepted by Ana")).toBeVisible();
  // The branch also has the work of the stopped run, so only the accepted commit is merged.
  await expect(main(ana).locator("code", { hasText: "git merge" })).toHaveText([
    /^git merge [0-9a-f]{40}$/,
    "git merge --abort",
  ]);
});

test("a result stays readable after a move and an archive", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await workingRun(open, laptop);
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await expect(work(bo)).toContainText("Ana can stop this run.");
  await expect(bo.button("Stop Claude")).toHaveCount(0);

  laptop.letAgentFinish();
  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  await comments(ana)
    .getByLabel("Comment on the whole result")
    .fill("Check the total.");
  await ana.button("Add comment").click();
  const back = ana.button("Send back to Claude");
  await expect(back).toBeVisible();

  // Only change where the page sees the agent. The work stays on the laptop.
  await ana.page.route("**/agents", async (route) => {
    const response = await route.fetch();
    const json = await response.json();
    json.agents[0].computerName = "Other desk";
    await route.fulfill({ response, json });
  });
  await ana.page.reload();
  await expect(main(ana)).toContainText("Claude no longer works there.");
  await expect(comments(ana)).toContainText("Check the total.");
  await expect(ana.button("Accept result")).toBeVisible();
  await expect(back).toHaveCount(0);

  await ana.page.route("**/channels", async (route) => {
    const response = await route.fetch();
    const json = await response.json();
    for (const channel of json.channels) {
      if (!channel.general) channel.archived = true;
    }
    await route.fulfill({ response, json });
  });
  await ana.page.reload();
  await expect(comments(ana)).toContainText("Check the total.");
  await expect(ana.button("Accept result")).toHaveCount(0);
  await expect(ana.button("Add comment")).toHaveCount(0);
  await expect(ana.button("Edit your comment")).toHaveCount(0);
  await expect(back).toHaveCount(0);
});

test("Ana reviews sixty files over two sittings and follows Bo's comment into the next result", async ({
  open,
  newRunner,
}) => {
  test.setTimeout(120_000);
  const laptop = newRunner();
  const { ana, bo } = await workingRun(open, laptop, true);
  laptop.letAgentFinish();
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_review");
  await ana.page.getByRole("link", { name: /^Inbox/ }).click();
  await ana.page
    .getByRole("list", { name: "Your inbox" })
    .getByRole("link", { name: "Open run" })
    .click();
  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  const first = ana.page;
  const index = first.locator(".changes-index");
  await expect(main(ana)).toContainText("60 files changed");
  const address = first.url();
  await expect(index.locator(".changes-toggle")).toHaveCount(60);
  await expect(index).toContainText("old-name.txt");
  await expect(index).toContainText("new-name.txt");
  await expect(index).toContainText("café au lait.txt");
  const files = first.locator(".changes-file");
  await expect(files.filter({ hasText: "obsolete.txt" })).toContainText(
    "Deleted",
  );
  await expect(files.filter({ hasText: "picture.gif" })).toContainText(
    "isn't text",
  );
  await expect(files.filter({ hasText: "large.txt" })).toContainText(
    "Too large",
  );
  for (const name of ["long.txt", "windows.txt"]) {
    await index.getByRole("button", { name }).click();
    const table = first.getByRole("table", { name });
    await expect(table).toContainText(
      name === "long.txt" ? "x".repeat(20_000) : "Two",
    );
    await expect(table).not.toContainText("[U+000D]");
  }

  const part = (n: number) => `part-${String(n).padStart(2, "0")}.txt`;
  const progress = first.locator(".changes-progress");
  await expect(progress).toContainText("0 comments waiting");
  let written = 0;
  for (let n = 1; n <= 20; n++) {
    await index.getByRole("button", { name: part(n) }).click();
    const row = files.filter({ hasText: part(n) });
    await expect(row.getByRole("table")).toContainText("Second");
    const lines = n <= 4 ? 2 : n <= 7 ? 1 : 0;
    for (let line = 1; line <= lines; line++) {
      await row
        .getByRole("button", { name: `Comment on line ${line}` })
        .click();
      await row.getByRole("textbox").fill(`Question ${++written}?`);
      await row.getByRole("button", { name: "Add comment" }).click();
      await expect(progress).toContainText(
        `${written} comment${written === 1 ? "" : "s"} waiting`,
      );
    }
    await row.getByRole("button", { name: "Mark as read" }).click();
    await expect(progress).toContainText(`${n} of 60 files read`);
  }
  await index.getByRole("button", { name: part(21) }).click();
  const context = first.context();
  await expect(files.filter({ hasText: part(21) })).toBeInViewport();
  await first.close();
  const page = await context.newPage();
  await page.clock.setFixedTime(Date.now() + 24 * 60 * 60 * 1000);
  await page.goto(address);
  await expect(
    page.locator(".changes-file").getByRole("button", { name: part(21) }),
  ).toBeInViewport();
  const bar = page.locator(".changes-progress");
  await expect(bar).toContainText("20 of 60 files read");
  await expect(bar).toContainText("11 comments waiting");

  await bo.page.goto(address);
  await main(bo)
    .locator(".changes-index")
    .getByRole("button", { name: part(1) })
    .click();
  const shared = main(bo).getByRole("table", { name: part(1) });
  await shared.getByRole("button", { name: "Comment on line 2" }).click();
  await shared.getByRole("textbox").fill("Bo also wonders");
  await shared.getByRole("button", { name: "Add comment" }).click();
  await expect(bar).toContainText("12 comments waiting");
  const all = page.getByRole("region", { name: "Comments", exact: true });
  const items = all.getByRole("listitem");
  await expect(items).toHaveCount(12);
  const jump = items.filter({ hasText: "Bo also wonders" }).getByRole("link");
  const second = page
    .getByRole("table", { name: part(1) })
    .locator('[data-new="2"]');
  await jump.press("Enter");
  await expect(second).toBeFocused();
  await bar.getByRole("button", { name: "Back to comment" }).press("Enter");
  await expect(jump).toBeFocused();
  await items
    .filter({ hasText: "Question 2?" })
    .getByRole("button", { name: "Edit your comment" })
    .click();
  await all.getByLabel("Your comment").fill("Check the second line");
  await all.getByRole("button", { name: "Save comment" }).click();
  await expect(all).toContainText("Check the second line");
  await items
    .filter({ hasText: "Question 11?" })
    .getByRole("button", { name: "Remove your comment" })
    .click();
  await all.getByRole("button", { name: "Remove comment" }).click();
  await expect(items).toHaveCount(11);
  await expect(bar).toContainText("11 comments waiting");
  await page.getByRole("button", { name: "Send back to Claude" }).click();
  const question = page.getByRole("group", { name: /^Send this back/ });
  for (const n of [9, 10])
    await question.getByRole("checkbox", { name: `Question ${n}?` }).uncheck();
  await expect(question).toContainText("9 comments selected");
  await expect(question.getByRole("checkbox", { checked: true })).toHaveCount(
    9,
  );
  await question.getByText("See the text").click();
  await expect(
    question.locator("pre", { hasText: "Bo also wonders" }),
  ).toBeVisible();
  await expect(
    question.locator("pre", { hasText: /Question (9|10|11)\?/ }),
  ).toHaveCount(0);

  await shared.getByRole("button", { name: "Comment on line 1" }).click();
  await shared.getByRole("textbox").fill("Still thinking");
  await question.getByRole("button", { name: "Send back" }).click();
  const newer = bo.page.getByRole("link", { name: "New result in run 2" });
  await expect(newer).toBeInViewport();
  await expect(shared).toBeInViewport();
  await expect(
    comments(bo).getByLabel("Your comment that wasn't added"),
  ).toHaveValue("Still thinking");
  await expect(bar).toContainText("2 comments not sent");
  await expect(items.filter({ hasText: "sent back with run 2" })).toHaveCount(
    9,
  );
  await bar.getByRole("link", { name: "New result in run 2" }).click();
  await expect(bar).toContainText("0 of 60 files read");
  await expect(bar).toContainText("0 comments waiting");
  await page.getByText("Sent back with 9 comments").click();
  const sent = page.locator("details", {
    hasText: "Sent back with 9 comments",
  });
  const gone = sent.getByRole("listitem").filter({ hasText: "Question 1?" });
  await expect(gone).toContainText("no longer shown");
  await expect(gone.getByRole("link")).toHaveCount(0);
  await expect(sent.getByRole("link")).toHaveCount(8);
  await sent
    .getByRole("listitem")
    .filter({ hasText: "Bo also wonders" })
    .getByRole("link")
    .click();
  await expect(second).toBeFocused();
  await bar.getByRole("button", { name: "Back to comment" }).click();
  const unopened = page.locator("details", { hasText: "haven't opened" });
  await unopened.locator("summary").click();
  await expect(unopened).toContainText(part(52));
  await expect(unopened).not.toContainText(part(1));
  await page.getByRole("button", { name: "Accept result" }).click();
  await page
    .getByRole("group", { name: /^Accept the result/ })
    .getByRole("button", { name: "Accept result" })
    .click();
  await expect(
    page.getByRole("heading", { name: "Accepted by Ana" }),
  ).toBeVisible();
  await page.close();
});

test("Bo takes over a result and Ana sees what a fresh start leaves behind", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await workingRun(open, laptop);
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  laptop.letAgentFinish();
  const status = bo.page.getByLabel("Status");
  await expect(status).toHaveValue("in_review");
  await bo.page.getByLabel("Assignee").selectOption("Bo");
  await expect(status).toHaveValue("in_progress");
  await expect(work(bo)).toContainText("Ask Ana for the work on");
  await expect(work(bo)).toContainText("agent/PAY-1-1");
  await expect(work(ana)).not.toContainText("It's your turn");
  await status.selectOption("done");
  await expect(ana.page.getByLabel("Status")).toHaveValue("done");
  await status.selectOption("backlog");
  await expect(ana.page.getByLabel("Status")).toHaveValue("backlog");
  await expect(work(ana)).toContainText("move the ticket to In review");
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await expect(
    bo.page.getByLabel("Assignee").locator("option:checked"),
  ).toHaveText("Claude");
  await ana.page.getByLabel("Status").selectOption("todo");
  await expect(
    ana.page.getByRole("group", { name: /^Start Claude/ }),
  ).toContainText("without what people added to them");
});
