import { expect } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { connectComputer, createAgent, fits } from "./agentPages";
import { type Open, startTeam, test } from "./journey";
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
  file(1, "login.go", { hidden: 1 }),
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
async function finishedRun(open: Open, laptop: Runner) {
  const { ana, bo } = await startTeam(open);
  await connectComputer(ana, laptop);
  await createAgent(ana, "Claude");
  await startProject(ana);
  expect(
    await laptop.command("allow", "PAY", laptop.newProject("checkout")),
  ).toContain("Allowed.");
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  laptop.letAgentFinish();
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_review");
  return { ana, bo };
}

test("Bo reads what an agent changed, on a wide and a narrow window", async ({
  open,
  newRunner,
}) => {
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
  await bo.button("Side by side").click();
  await expect(lines.getByRole("row")).toHaveCount(5);
  await bo.page.reload();
  await expect(lines.getByRole("row")).toHaveCount(5);

  // A long file is closed at first, and shows its lines in steps.
  const words = main(bo).getByRole("table", { name: "words.txt" });
  await expect(words).toHaveCount(0);
  await main(bo).getByText("words.txt").click();
  await expect(words.getByRole("row")).toHaveCount(1001);
  await bo.button("Show 500 more lines of words.txt").click();
  await expect(words.getByRole("row")).toHaveCount(1501);

  // A phone has only one column.
  await bo.page.setViewportSize({ width: 375, height: 800 });
  await expect(bo.button("Side by side")).toHaveCount(0);
  await expect(lines.getByRole("row")).toHaveCount(6);
  await fits(bo);
  // There, a long line keeps its shape. With large text or in a very small window it wraps.
  const hidden = () =>
    lines.locator("..").evaluate((box) => box.scrollWidth - box.clientWidth);
  expect(await hidden()).toBeGreaterThan(100);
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
  const sent: unknown[] = [];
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
  await read(bo);
  await expect(main(bo)).toContainText(
    "Ana can accept this result or send it back.",
  );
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
  await expect(main(ana)).toContainText("git merge agent/PAY-1-1");
  await expect(main(ana)).toContainText("git push origin agent/PAY-1-1");
  await expect(ana.button("Accept result")).toHaveCount(0);
  expect(sent).toHaveLength(2);
  expect(sent[0]).toEqual({ commit: expect.stringMatching(/^[0-9a-f]{7,}$/) });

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
