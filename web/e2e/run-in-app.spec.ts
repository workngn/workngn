import { type Dialog, expect, type Page } from "@playwright/test";
import type { LogLine } from "../src/tickets";
import { connectComputer, createAgent } from "./agentPages";
import { approve, work } from "./agentRuns";
import { test } from "./journey";
import { main, openProject, startProject, title } from "./ticketing";

async function startApp(page: Page) {
  await page.setViewportSize({ width: 1200, height: 800 });
  await page.addInitScript(() => {
    Object.assign(window, {
      __TAURI_INTERNALS__: {
        invoke: async (request: string) =>
          request === "about" ? { connected: true } : null,
      },
    });
  });
  await page.reload();
}

async function cover(page: Page, hidden: boolean) {
  await page.evaluate((behind) => {
    Object.defineProperties(document, {
      visibilityState: {
        configurable: true,
        value: behind ? "hidden" : "visible",
      },
      hidden: { configurable: true, value: behind },
    });
    document.dispatchEvent(new Event("visibilitychange"));
    window.dispatchEvent(new Event(behind ? "blur" : "focus"));
  }, hidden);
}

// Count changes to the live region, including repeats that a final text check would miss.
async function listen(page: Page) {
  const heard = await page.evaluateHandle(() => {
    const words: string[] = [];
    new MutationObserver((changes) => {
      for (const { target } of changes) {
        const element =
          target instanceof Element ? target : target.parentElement;
        const line = element?.closest('[role="status"]')?.textContent;
        if (line?.startsWith("Run ")) words.push(line);
      }
    }).observe(document.body, {
      subtree: true,
      characterData: true,
      childList: true,
    });
    return words;
  });
  return () => heard.jsonValue();
}

test("Ana follows an agent from its first question to the accepted revision in one app window", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  test.setTimeout(180_000);
  const laptop = newRunner();
  const ana = await open("Ana", { cable: true });
  await ana.createAccount({ setupCode: ana.setupCode() });
  const { id } = await ana.ask("POST", "/workspaces", { name: "Acme" });
  const { channels } = await ana.ask("GET", `/workspaces/${id}/channels`);
  await ana.arriveAt(`/w/${id}/c/${channels[0].id}`);
  const { page } = ana;
  const slow = { timeout: 30_000 };
  const ticket = ana.heading("Paying fails");
  const runs = work(ana);
  const latest = runs.locator(".ticket-runs > li").first();
  const state = latest.locator(".w-run-state .w-label");
  const log = runs.getByRole("log", { name: "Log of run 1" });
  const rows = log.getByRole("listitem");
  const read = async () => {
    await latest.getByRole("link", { name: "Read the changes" }).click();
    await expect(ana.heading("What Claude changed")).toBeVisible();
  };
  const back = async () => {
    await main(ana).getByRole("link", { name: "PAY-1 Paying fails" }).click();
    await expect(ticket).toBeVisible();
  };
  async function fromMyWork(word: "Waiting" | "Needs you" | "Finished") {
    await page.getByRole("link", { name: "My work" }).click();
    await expect(ana.heading("My work")).toBeVisible();
    const row = main(ana).getByRole("listitem").filter({ hasText: "PAY-1" });
    await expect(row).toContainText(word);
    await expect(row).toContainText("Claude");
    await row.getByRole("link").click();
    await expect(ticket).toBeVisible();
    await expect(state).toHaveText(word);
  }
  async function visitChannel(word: "Needs you" | "Finished") {
    await page.getByRole("link", { name: /^# general/ }).click();
    await expect(ana.heading("# general")).toBeVisible();
    await fromMyWork(word);
  }
  async function reload() {
    const accept = (dialog: Dialog) => dialog.accept();
    page.on("dialog", accept);
    await page.reload();
    page.off("dialog", accept);
  }

  await startApp(page);
  await expect(ana.heading("# general")).toBeVisible();
  await laptop.connectClaude();
  await connectComputer(ana, laptop);
  await createAgent(ana, "Claude");
  await startProject(ana);
  await approve(laptop);
  await laptop.showChanges("PAY");
  await laptop.close();
  laptop.letAgentAsk();
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ticket).toBeVisible();
  const start = await listen(page);
  await page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(state).toHaveText("Waiting");
  await expect
    .poll(start)
    .toEqual([expect.stringMatching(/^Run 1 by Claude: it waits/)]);
  await fromMyWork("Waiting");
  const question = await listen(page);
  await laptop.run();
  await expect(state).toHaveText("Needs you", slow);
  await expect(runs).toContainText("Which account should win?");
  await expect.poll(question).toContain("Run 1 by Claude: Needs you");
  expect(
    (await question()).filter((line) => !line.includes("it waits")),
  ).toEqual(["Run 1 by Claude: it works now", "Run 1 by Claude: Needs you"]);
  await expect(log).toContainText("I'm looking at it.");
  await laptop.close();
  const other = runs.getByRole("radio", { name: "Another answer" });
  await other.check();
  const answer = runs.getByLabel("Your answer");
  await answer.fill("Keep the");
  await visitChannel("Needs you");
  await expect(answer).toHaveValue("Keep the");
  await page.clock.install();
  await reload();
  await expect(ticket).toBeVisible();
  await expect(other).toBeChecked();
  await expect(answer).toHaveValue("Keep the");
  const resumed = await listen(page);
  await answer.fill("Keep the newest");
  await ana.button("Answer Claude").click();
  await expect(runs).toContainText("You answered: Keep the newest");
  await expect(state).toHaveText("Waiting");

  const output = log.getByText("Output", { exact: true }).first();
  await output.scrollIntoViewIfNeeded();
  await output.press("Enter");
  await expect(log.getByText("FAIL: TestPaying").first()).toBeVisible();
  const before = await rows.allTextContents();
  // Deliver the resumed command in the background. Its output will be on
  // the next page, so the outage always falls between the two log entries.
  const requests = "**/runs/*/log*";
  await page.route(requests, async (route) => {
    const response = await route.fetch();
    const { lines }: { lines: LogLine[] } = await response.json();
    const outputAt = lines.findIndex((line) => line.kind === "output");
    await route.fulfill({
      response,
      json: {
        lines: outputAt < 0 ? lines : lines.slice(0, outputAt),
        more: false,
      },
    });
  });
  await cover(page, true);
  await laptop.run();
  await expect(state).toHaveText("Working", slow);
  await expect(log.getByText("go test ./...", { exact: true })).toHaveCount(
    2,
    slow,
  );
  await expect(log.getByText("Output", { exact: true })).toHaveCount(1);
  await cover(page, false);
  await expect(output).toBeFocused();
  await expect(output).toBeInViewport();
  expect((await rows.allTextContents()).slice(0, before.length)).toEqual(
    before,
  );
  await expect(log).toHaveAttribute("aria-live", "off");

  // Only the app loses its connection. The computer finishes during that minute.
  await page.unroute(requests);
  await ana.loseConnection("now", false);
  await expect(state).toHaveText("Unknown", slow);
  await expect(runs).toContainText("As it was at the last contact");
  await expect(runs).toContainText("It was working on this ticket.");
  await expect(runs).not.toContainText("It works on this ticket now.");
  await expect(
    runs.getByRole("alert").filter({ hasText: "The server can't be reached" }),
  ).toBeVisible(slow);
  await expect(output).toBeFocused();
  laptop.letAgentFinish();
  await laptop.shows("The agent has ended: finished");
  await page.clock.fastForward(60_000);
  await expect(state).toHaveText("Unknown");
  await expect(log.getByText("FAIL: TestPaying").first()).toBeVisible();
  await expect(log.getByText("Output", { exact: true })).toHaveCount(1);
  await ana.getConnectionBack();
  await expect(state).toHaveText("Finished", slow);
  await expect(runs).not.toContainText("There may be newer runs.");
  // The first answer after the break may still say that it works.
  await expect
    .poll(async () => (await resumed()).at(-1))
    .toBe("Run 1 by Claude: it has finished");
  expect((await resumed()).slice(0, 3)).toEqual([
    "Run 1 by Claude: Waiting. Ana answered.",
    "Run 1 by Claude: it works now",
    "Run 1 by Claude: Unknown",
  ]);
  await expect(log.getByText("Output", { exact: true })).toHaveCount(2, slow);
  await expect(log.locator("details pre")).toHaveText([
    "FAIL: TestPaying",
    "FAIL: TestPaying",
  ]);
  await expect(output).toBeFocused();
  const caughtUp = await rows.allTextContents();
  await page.reload();
  await expect(ticket).toBeVisible();
  await latest.getByText("Log", { exact: true }).click();
  await expect.poll(() => rows.allTextContents()).toEqual(caughtUp);

  await fromMyWork("Finished");
  await read();
  const comments = main(ana).getByRole("region", { name: "Comments" });
  const whole = comments.getByLabel("Comment on the whole result");
  await whole.fill("Check the");
  await visitChannel("Finished");
  await read();
  await expect(whole).toHaveValue("Check the");
  await reload();
  await expect(ana.heading("What Claude changed")).toBeVisible();
  await expect(whole).toHaveValue("Check the");
  await whole.fill("Check the retry count");
  await comments.getByRole("button", { name: "Add comment" }).click();
  await expect(comments).toContainText("Check the retry count");
  const file = main(ana).getByRole("table", { name: "retry.txt" });
  await file.getByRole("button", { name: "Comment on line 1" }).click();
  await file
    .getByRole("textbox", { name: "Comment on line 1" })
    .fill("Twice is enough");
  await file.getByRole("button", { name: "Add comment" }).click();
  await expect(comments.getByRole("listitem")).toHaveText([
    /Check the retry count/,
    /Twice is enough/,
  ]);
  await laptop.close();
  laptop.keepAgentWorking();
  await ana.button("Send back to Claude").click();
  const confirm = page.getByRole("group", { name: /^Send this back/ });
  await expect(
    confirm.getByRole("checkbox", { name: /Check the retry count/ }),
  ).toBeChecked();
  await expect(
    confirm.getByRole("checkbox", { name: /Twice is enough/ }),
  ).toBeChecked();
  await confirm.getByRole("button", { name: "Send back" }).click();
  const next = main(ana).locator(".changes-went-on");
  await expect(next).toBeFocused();
  await expect(next).toContainText("Ana sent this back to Claude.");
  await next.getByRole("link", { name: "See run 2" }).click();
  await expect(ticket).toBeVisible();
  await expect(latest).toBeFocused();
  await expect(latest).toContainText("It goes on from run 1");
  await expect(state).toHaveText("Waiting");
  const revision = await listen(page);
  await laptop.run();
  await expect(state).toHaveText("Working", slow);
  await expect(latest.getByRole("log")).toContainText(
    "I'm looking at it.",
    slow,
  );
  await expect
    .poll(async () =>
      (await revision()).filter((line) => !line.includes("it waits")),
    )
    .toEqual(["Run 2 by Claude: it works now"]);
  // My work lists runs that need Ana. While it works she has nothing to decide.
  await page.getByRole("link", { name: "My work" }).click();
  await expect(ana.heading("Nothing is assigned to you")).toBeVisible();
  await openProject(ana);
  await main(ana).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await expect(ticket).toBeVisible();
  await expect(state).toHaveText("Working");
  const finish = await listen(page);
  laptop.letAgentFinish();
  await expect(state).toHaveText("Finished", slow);
  await expect.poll(finish).toEqual(["Run 2 by Claude: it has finished"]);
  await fromMyWork("Finished");
  const earlier = runs.locator(".ticket-runs > li").last();
  await earlier.getByText("Run 1", { exact: true }).click();
  await earlier.getByRole("link", { name: "Read the changes" }).click();
  await expect(ana.heading("What Claude changed")).toBeVisible();
  await expect(comments).toContainText("sent back with run 2");
  await back();
  await expect(earlier).toBeFocused();
  await read();
  await main(ana).getByText("Sent back with 2 comments").click();
  const sent = main(ana).locator("details", {
    hasText: "Sent back with 2 comments",
  });
  await expect(sent.getByRole("listitem")).toHaveText([
    /Check the retry count/,
    /Twice is enough/,
  ]);
  await ana.button("Accept result").click();
  await page
    .getByRole("group", { name: /^Accept the result/ })
    .getByRole("button", { name: "Accept result" })
    .click();
  await expect(ana.heading("Accepted by Ana")).toBeFocused();
  await back();
  await expect(latest).toContainText("Accepted by Ana");
  await expect(page.getByLabel("Status")).toHaveValue("done");
  await page.getByRole("link", { name: "My work" }).click();
  await expect(ana.heading("Nothing is assigned to you")).toBeVisible();
  await expect(main(ana)).not.toContainText("PAY-1");
  expect(page.context().pages()).toHaveLength(1);
});
