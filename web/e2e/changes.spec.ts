import { expect } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { connectComputer, createAgent, fits } from "./agentPages";
import { type Open, startTeam, test } from "./journey";
import { leaveOut, tabKey } from "./keys";
import type { Person } from "./person";
import type { Runner } from "./runner";
import { main, openProject, startProject, title } from "./ticketing";

type ChangedFile = components["schemas"]["ChangedFile"];

const file = (
  number: number,
  name: string,
  more: Partial<ChangedFile> = {},
): ChangedFile => ({
  number,
  name,
  kind: "changed",
  added: 1,
  removed: 1,
  hidden: 0,
  executable: false,
  ...more,
});

const files = [
  file(1, "login.go", { hidden: 1, prepared: true }),
  file(2, ".env", { missing: "secret" }),
  file(3, "words.txt", { added: 1500, removed: 0, kind: "added" }),
];
const login = [
  " func find(ctx context.Context, name string, options ...Option) (string, error) {",
  '-	return "a"',
  '+	return "<b>b</b>\u202e" // [hidden]',
  " }",
];

/** Answers the two questions about changes with invented ones. The rest is the real server. */
async function inventChanges(person: Person) {
  let broken = true; // the first question for a file fails
  await person.page.route(/\/runs\/[^/]+\/changes(\/\d+)?$/, (route) => {
    const number = Number(/\/changes\/(\d+)$/.exec(route.request().url())?.[1]);
    if (!number)
      return route.fulfill({ json: { state: "here", files, more: 2 } });
    if (broken) {
      broken = false;
      return route.abort();
    }
    const long = Array.from({ length: 1500 }, (_, at) => `+word ${at + 1}`);
    const part =
      number === 1
        ? { oldStart: 9, newStart: 9, lines: login, hidden: [2] }
        : { oldStart: 0, newStart: 1, lines: long, hidden: [] };
    return route.fulfill({
      json: { file: files[number - 1], parts: [part] },
    });
  });
}

/** Claude has finished PAY-1 on Ana's computer. Bo is in the team, but may not use Claude. */
async function finishedRun(open: Open, laptop: Runner, name = "Paying fails") {
  const { ana, bo } = await startTeam(open);
  await connectComputer(ana, laptop);
  await createAgent(ana, "Claude");
  await startProject(ana);
  await laptop.connectClaude();
  expect(
    await laptop.command("allow", "PAY", laptop.newProject("checkout")),
  ).toContain("Allowed.");
  await title(ana).fill(name);
  await ana.button("Create ticket").click();
  await expect(ana.heading(name)).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  laptop.letAgentFinish();
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_review");
  return { ana, bo };
}

test("Bo reads what an agent changed, on a wide and a narrow window", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const { bo } = await finishedRun(open, newRunner());
  await inventChanges(bo);
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await main(bo).getByRole("link", { name: "Read the changes" }).click();
  await expect(bo.heading("What Claude changed")).toBeVisible();
  await expect(main(bo)).toContainText("Run 1 on");

  // Everything that isn't here is said at the top, and at its place.
  await expect(main(bo)).toContainText("Not everything is shown");
  await expect(main(bo)).toContainText("2 more files changed");
  await expect(main(bo)).toContainText("usually hold passwords or keys");
  await expect(main(bo)).toContainText("5 files changed");

  // Only the file touched by the prepare command carries the mark.
  await expect(main(bo)).toContainText("The agent may have changed them too.");
  const prepared = main(bo)
    .locator('[data-file="1"]')
    .getByText("Preparation", { exact: true });
  await expect(prepared).toHaveCount(1);

  // A question that failed can be asked again.
  await bo.button("Try again").click();
  const lines = main(bo).getByRole("table", { name: "login.go" });
  await expect(lines).toContainText("8 unchanged lines not shown");
  await expect(lines).toContainText('return "<b>b</b>[U+202E]" // [hidden]');
  await expect(
    lines.getByText("Something that looks like a key was hidden here"),
  ).toHaveCount(1);

  // Side by side is remembered.
  await expect(lines.getByRole("row")).toHaveCount(6); // with the names of the columns
  const line = (number: string) =>
    lines.getByRole("button", {
      name: `Comment on line ${number}`,
      exact: true,
    });
  await line("9").focus();
  await expect(line("9")).toHaveAccessibleDescription(/^Unchanged: func find/);
  await bo.page.keyboard.press("ArrowDown");
  const old = line("10 before the change");
  await expect(old).toBeFocused();
  await expect(old).toHaveAccessibleDescription('Removed: return "a"');
  await bo.page.keyboard.press("ArrowDown");
  await expect(line("10")).toBeFocused();
  await expect(line("10")).toHaveAccessibleDescription(
    'Added: return "<b>b</b>[U+202E]" // [hidden]',
  );
  for (const button of [old, line("10")]) {
    await button.press("Enter");
    await expect(lines.getByRole("textbox")).toBeFocused();
    await bo.page.keyboard.press(tabKey(bo.page));
    await bo.page.keyboard.press(tabKey(bo.page));
    await expect(lines.getByRole("button", { name: "Cancel" })).toBeFocused();
    await bo.page.keyboard.press("Enter");
    await expect(button).toBeFocused();
  }
  // Whoever copies lines gets the lines only.
  const copied = await lines.evaluate((table) => {
    getSelection()?.selectAllChildren(table);
    const text = getSelection()?.toString();
    getSelection()?.removeAllRanges();
    return text;
  });
  expect(copied).toContain('return "a"');
  expect(copied).not.toMatch(/Unchanged:|Added:|Removed:/);
  await bo.button("Side by side").click();
  await expect(lines.getByRole("row")).toHaveCount(5);
  const before = line("9 before the change");
  await expect(before).toHaveAccessibleDescription(/^Unchanged: func find/);
  await before.press("Enter");
  await bo.button("Inline").click();
  // This line has one number now, so the keyboard goes on there.
  await lines.getByRole("button", { name: "Cancel" }).press("Enter");
  await expect(line("9")).toBeFocused();
  await bo.button("Side by side").click();
  await expect(old).toHaveAccessibleDescription('Removed: return "a"');
  await bo.page.reload();
  await expect(lines.getByRole("row")).toHaveCount(5);

  // A long file is closed at first, and shows its lines in steps.
  const words = main(bo).getByRole("table", { name: "words.txt" });
  await expect(words).toHaveCount(0);
  await main(bo).getByText("words.txt", { exact: true }).click();
  await expect(words.getByRole("row")).toHaveCount(1001);
  await bo.button("Show 500 more lines of words.txt").click();
  await expect(words.getByRole("row")).toHaveCount(1501);

  // A phone has only one column.
  await bo.page.setViewportSize({ width: 375, height: 800 });
  await expect(bo.button("Side by side")).toHaveCount(0);
  await expect(lines.getByRole("row")).toHaveCount(6);
  await expect(prepared).toBeVisible();
  await fits(bo);
  // There, a long line keeps its shape. With large text or in a very small window it wraps.
  const hidden = () =>
    lines.locator("..").evaluate((box) => box.scrollWidth - box.clientWidth);
  expect(await hidden()).toBeGreaterThan(100);
  const box = lines.locator("..");
  await main(bo)
    .locator('[data-file="1"]')
    .getByRole("button", { name: "Mark as read" })
    .focus();
  await bo.page.keyboard.press(tabKey(bo.page));
  await expect(box).toBeFocused();
  await expect(box).toHaveAccessibleName("login.go");
  await expect
    .poll(
      async () => {
        await bo.page.keyboard.press("ArrowRight");
        return box.evaluate(
          (node) => node.scrollWidth - node.clientWidth - node.scrollLeft,
        );
      },
      { intervals: [100] },
    )
    .toBeLessThan(2);
  await bo.page.setViewportSize({ width: 320, height: 800 });
  await expect.poll(hidden).toBe(0);
  await fits(bo);

  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await expect(bo.heading("Paying fails")).toBeVisible();
});

test("Ana accepts a result, and reads how to merge it", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await finishedRun(open, newRunner());
  const read = (person: Person) =>
    main(person).getByRole("link", { name: "Read the changes" }).click();
  for (const person of [ana, bo]) await inventChanges(person);

  // At first, someone else was faster. The second time, the real server answers.
  const sent: { commit: string }[] = [];
  await ana.page.route(/\/runs\/[^/]+\/accept$/, (route) => {
    sent.push(route.request().postDataJSON());
    if (sent.length > 1) return route.continue();
    return route.fulfill({
      status: 409,
      json: { code: "not_acceptable", message: "Sam has sent this back." },
    });
  });

  // Bo may read, but not decide.
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  const whoDecides = "Ana can accept this result or send it back.";
  await expect(main(bo)).toContainText(whoDecides); // already on the ticket
  await expect(main(ana)).toContainText("It's your turn: read the changes");
  await read(bo);
  await expect(main(bo)).toContainText(whoDecides);
  await expect(bo.button("Accept result")).toHaveCount(0);

  await read(ana);
  const question = ana.page.getByRole("group", { name: /^Accept the result/ });
  await ana.button("Accept result").click();
  await expect(question).toContainText("PAY-1 moves to Done.");
  await expect(question).toContainText("Something was hidden in 1 line");
  await ana.button("Don't accept yet").click();
  await expect(ana.button("Accept result")).toBeFocused();

  await ana.button("Accept result").click();
  await question.getByRole("button", { name: "Accept result" }).click();
  await expect(main(ana)).toContainText("Sam has sent this back.");
  await ana.button("Accept result").click();
  await question.getByRole("button", { name: "Accept result" }).click();
  await expect(ana.heading("Accepted by Ana")).toBeFocused();
  await expect(main(ana)).toContainText("Accepting merged nothing.");
  await expect(main(ana)).toContainText("git status");
  await expect(main(ana)).toContainText("Commit any changes first");
  await expect(main(ana)).toContainText("git merge --abort");
  await expect(ana.button("Accept result")).toHaveCount(0);
  expect(sent).toHaveLength(2);
  expect(sent[0]).toEqual({ commit: expect.stringMatching(/^[0-9a-f]{40}$/) });
  expect(sent[1]).toEqual(sent[0]);
  const commit = sent[1]?.commit;
  await expect(main(ana)).toContainText(`git merge ${commit}`);
  await expect(main(ana)).toContainText(
    `git push origin ${commit}:refs/heads/agent/PAY-1-1`,
  );

  // The ticket says it too.
  await main(ana).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await expect(ana.heading("Accepted by Ana")).toBeVisible();
  await ana.page.setViewportSize({ width: 375, height: 800 });
  await fits(ana);
});

test("Ana keeps her place when she keeps or deletes the changes", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const { ana } = await finishedRun(open, newRunner());
  await inventChanges(ana);
  let deleted = false;
  await ana.page.route(/\/runs\/[^/]+\/changes$/, (route) => {
    if (route.request().method() === "DELETE") {
      deleted = true;
      return route.fulfill({ status: 204 });
    }
    return route.fulfill({
      json: deleted
        ? { state: "deleted", files: [] }
        : { state: "here", files, mayDelete: true },
    });
  });
  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  const opener = ana.button("Delete the changes from this server");
  await opener.press("Enter");
  await ana.button("Keep the changes").press("Enter");
  await expect(opener).toBeFocused();

  await opener.press("Enter");
  await ana.button("Delete the changes").press("Enter");
  const notice = main(ana).getByRole("status").filter({
    hasText: "The changed lines were deleted from this server.",
  });
  await expect(notice).toBeFocused();
});

async function manyChanges(person: Person, size = 35) {
  const asked = new Set<number>();
  const files = Array.from({ length: size }, (_, at) =>
    file(at + 1, `src/part-${at + 1}.txt`, {
      added: 20,
      removed: 0,
      ...(at === 4 && { missing: "binary" as const }),
    }),
  );
  let deleted = false;
  await person.page.route(/\/runs\/[^/]+\/changes(\/\d+)?$/, (route) => {
    if (route.request().method() === "DELETE") {
      deleted = true;
      return route.fulfill({ status: 204 });
    }
    const number = Number(/\/changes\/(\d+)$/.exec(route.request().url())?.[1]);
    if (!number)
      return route.fulfill({
        json: deleted
          ? { state: "deleted", files: [] }
          : { state: "here", files, mayDelete: true },
      });
    asked.add(number);
    const lines = Array.from({ length: 20 }, (_, at) => `+Change ${at + 1}`);
    return route.fulfill({
      json: {
        file: files[number - 1],
        parts: [{ oldStart: 1, newStart: 1, lines, hidden: [] }],
      },
    });
  });
  await main(person)
    .getByRole("link", { name: "Read the changes" })
    .press("Enter");
  return asked;
}

test("Ana can reach eight files without stepping through every line", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const { ana } = await finishedRun(open, newRunner());
  await manyChanges(ana, 8);
  await expect(ana.heading("What Claude changed")).toBeVisible();
  const index = main(ana).locator(".changes-index");
  for (let number = 1; number <= 8; number++) {
    await index
      .getByRole("button", { name: new RegExp(`part-${number}\\.txt`) })
      .press("Enter");
    const file = main(ana).locator(`[data-file="${number}"]`);
    await expect(
      file.locator(".changes-toggle, .changes-name-fixed"),
    ).toBeFocused();
    await ana.page.keyboard.press(tabKey(ana.page));
    await expect(
      file.getByRole("button", { name: "Mark as read" }),
    ).toBeFocused();
    await ana.page.keyboard.press("Enter");
    await expect(
      main(ana)
        .getByRole("status")
        .filter({ hasText: `${number} of 8 files read` }),
    ).toHaveCount(1);
  }
});

test("Ana reviews 35 files by keyboard and resumes after a reload and a ticket visit", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  leaveOut("firefox", "the page comes back at another file");
  const { ana } = await finishedRun(open, newRunner());
  await manyChanges(ana);
  const { page } = ana;
  const index = main(ana).locator(".changes-index");
  const row = main(ana).locator('[data-file="18"]');
  const name = row.getByRole("button", { name: /src\/part-18.txt/ });
  const mark = row.getByRole("button", { name: "Mark as read" });
  await expect(index.getByRole("button", { name: /part-5.txt/ })).toContainText(
    "Not shown",
  );
  await index.getByLabel("Find a file").pressSequentially("part-18");
  await expect(index).toContainText("1 of 35 files");
  await expect(index.getByRole("button", { name: /part-/ })).toHaveCount(1);
  await page.keyboard.press(tabKey(page)); // "Clear filters"
  await page.keyboard.press(tabKey(page));
  await page.keyboard.press("Enter");
  await expect(name).toBeFocused();
  await page.keyboard.press(tabKey(page));
  await expect(mark).toBeFocused();
  await expect(mark).toHaveAccessibleDescription("src/part-18.txt");
  await page.keyboard.press("Space");
  const undo = row.getByRole("button", { name: "Mark as unread" });
  await expect(undo).toBeFocused();
  await expect(name).toHaveAttribute("aria-expanded", "false");
  await expect(index.getByRole("button", { name: /part-/ })).toContainText(
    "Read",
  );
  await expect(main(ana)).toContainText("34 files aren't marked as read.");
  await page.keyboard.press("Enter");
  await expect(mark).toBeFocused();
  await expect(name).toHaveAttribute("aria-expanded", "true");
  await expect(main(ana)).toContainText("0 of 35 files read");

  await row
    .getByRole("button", { name: "Comment on line 1", exact: true })
    .press("Enter");
  const draft = row.getByRole("textbox");
  await expect(draft).toBeFocused();
  await page.keyboard.type("Keep this");
  await mark.press("Enter");
  await expect(index.getByRole("button", { name: /part-/ })).toContainText(
    "Unsent comment",
  );
  await name.press("Enter");
  await expect(draft).toHaveValue("Keep this");
  await name.press("Enter");
  await ana.button("Next unread file").press("Enter");
  const next = main(ana).getByRole("button", { name: /src\/part-19.txt/ });
  await expect(next).toBeFocused();
  await expect(next).toBeInViewport();
  await page.reload();
  await expect(next).toBeFocused();
  await expect(next).toBeInViewport();
  await expect(name).toHaveAttribute("aria-expanded", "false");
  await expect(main(ana)).toContainText("1 of 35 files read");
  await main(ana)
    .getByRole("link", { name: "PAY-1 Paying fails" })
    .press("Enter");
  await main(ana)
    .getByRole("link", { name: "Read the changes" })
    .press("Enter");
  await expect(next).toBeInViewport();
  await expect(name).toHaveAccessibleName(/Read/);
  await ana.button("Delete the changes from this server").press("Enter");
  await ana.button("Delete the changes").press("Enter");
  await expect(main(ana)).toContainText("The changed lines were deleted");
  await expect(main(ana)).not.toContainText("part-18.txt");
  expect(
    await page.evaluate(() => JSON.stringify([localStorage, sessionStorage])),
  ).not.toContain("part-18.txt");
});

test("A new run starts fresh and signing out clears both runs", async ({
  open,
  newRunner,
}) => {
  const { ana } = await finishedRun(open, newRunner());
  await manyChanges(ana);
  await ana.button("Mark as read").first().click();
  await expect(main(ana)).toContainText("1 of 35 files read");
  await ana.page
    .getByLabel("Comment on the whole result")
    .fill("Please revise");
  await ana.button("Add comment").click();
  await ana.button("Send back to Claude").click();
  await ana.button("Send back").click();
  await main(ana).getByRole("link", { name: "See run 2" }).click();
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_review");
  await main(ana)
    .getByRole("link", { name: "Read the changes" })
    .first()
    .click();
  await expect(main(ana)).toContainText("all changes since run 1");
  await expect(main(ana)).toContainText("0 of 35 files read");
  const runs = () =>
    ana.page.evaluate(() =>
      Object.keys(localStorage).filter((key) => key.startsWith("reading.")),
    );
  expect(await runs()).toHaveLength(2);
  const { signOut } = await import("./signing");
  await signOut(ana.page);
  expect(await runs()).toHaveLength(0);
});

test("At 320 pixels the folded list and progress leave room to read", async ({
  open,
  newRunner,
}) => {
  const { ana } = await finishedRun(open, newRunner());
  await ana.page.setViewportSize({ width: 320, height: 800 });
  await manyChanges(ana);
  const summary = main(ana).getByText("Files by folder");
  await expect(summary).toBeVisible();
  await expect(main(ana).getByLabel("Find a file")).toBeHidden();
  await summary.click();
  await fits(ana);
  await main(ana)
    .getByRole("button", { name: /^part-24.txt/ })
    .click();
  const name = main(ana).getByRole("button", { name: /src\/part-24.txt/ });
  await expect(name).toBeInViewport();
  await expect(ana.button("Next unread file")).toBeInViewport();
  await expect
    .poll(() =>
      name.evaluate(
        (node) =>
          node.getBoundingClientRect().top -
          (document.querySelector(".changes-progress")?.getBoundingClientRect()
            .bottom ?? Infinity),
      ),
    )
    .toBeGreaterThanOrEqual(0);
  await fits(ana);
});

test("Opening 100 files asks only for nearby lines", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const { ana } = await finishedRun(open, newRunner());
  const asked = await manyChanges(ana, 100);
  await ana.button("Close all").click();
  let release = () => {};
  const slow = new Promise<void>((resolve) => {
    release = resolve;
  });
  await ana.page.route(/\/changes\/98$/, async (route) => {
    await slow;
    await route.fallback();
  });
  await ana.button("Open all").click();
  await expect(
    main(ana).getByRole("table", { name: /part-1.txt/ }),
  ).toBeVisible();
  expect(asked.size).toBeLessThan(10);
  expect(asked.has(99)).toBe(false);
  await main(ana)
    .getByRole("button", { name: /^part-99.txt/ })
    .click();
  await expect(
    main(ana).getByRole("table", { name: /part-99.txt/ }),
  ).toBeVisible();
  const top = () =>
    main(ana)
      .locator('[data-file="99"]')
      .evaluate((node) => node.getBoundingClientRect().top);
  const before = await top();
  release();
  await expect(
    main(ana).getByRole("table", { name: /part-98.txt/ }),
  ).toBeVisible();
  await expect.poll(top).toBeCloseTo(before, 0);
  expect(asked.has(50)).toBe(false);
});

test("a long ticket title stays out of both commands", async ({
  open,
  newRunner,
}) => {
  const name = `L'été "à Paris" `.padEnd(200, "a");
  const { ana } = await finishedRun(open, newRunner(), name);
  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  await ana.button("Accept result").click();
  await ana.page
    .getByRole("group", { name: /^Accept the result/ })
    .getByRole("button", { name: "Accept result" })
    .click();
  const commands = main(ana).locator("code");
  await expect(commands.filter({ hasText: /^git merge [0-9a-f]/ })).toHaveText(
    /^git merge [0-9a-f]{40}$/,
  );
  await expect(commands.filter({ hasText: /^git push/ })).toHaveText(
    /^git push origin [0-9a-f]{40}:refs\/heads\/agent\/PAY-1-1$/,
  );
  await ana.page.setViewportSize({ width: 320, height: 800 });
  await fits(ana);
});

test("a file missing while a run replaces its changes opens when listed again", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const { ana } = await finishedRun(open, newRunner());
  const { page } = ana;
  const changed = file(1, "retry.txt");
  let ready = false;
  await page.route(/\/runs\/[^/]+\/changes$/, (route) =>
    route.fulfill({ json: { state: "here", files: [changed] } }),
  );
  await page.route(/\/runs\/[^/]+\/changes\/1$/, (route) =>
    ready
      ? route.fulfill({
          json: {
            file: changed,
            parts: [
              {
                oldStart: 1,
                newStart: 1,
                lines: ["-Try", "+Try again"],
                hidden: [],
              },
            ],
          },
        })
      : route.fulfill({
          status: 404,
          json: { code: "not_found", message: "This run doesn't exist." },
        }),
  );
  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  await expect(main(ana).getByText("This run doesn't exist.")).toBeVisible();
  ready = true;
  // A fresh list still has file 1, but now its lines are available.
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(
    main(ana).getByRole("table", { name: "retry.txt" }),
  ).toContainText("Try again");
});
