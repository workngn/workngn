import { expect } from "@playwright/test";
import { connectComputer, createAgent, fits, link, main } from "./agentPages";
import { type Open, startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { pretendComputer } from "./pretendComputer";
import { threadsOf } from "./thread";

const names = (who: Person) =>
  who.page.getByRole("listbox", { name: "People to mention" });

/** Bo's agent Claude can answer about the project in #general, but only Bo may use it. */
async function startAsking(open: Open, pretend = true) {
  const { ana, bo } = await startTeam(open);
  const projects: string[] = [];
  const createProject = async (name: string, prefix: string) => {
    await link(ana, "All projects").click();
    await ana.button("Create project").click();
    await ana.page.getByLabel("Name").fill(name);
    await ana.page.getByLabel("Prefix").fill(prefix);
    await ana.page.getByLabel("Home channel").selectOption("# general");
    await ana.button("Create project").click();
    await expect(ana.heading(name)).toBeVisible();
    projects.push(/\/p\/([^/]+)/.exec(ana.page.url())?.[1] ?? "");
  };
  const computer = pretendComputer();
  if (pretend) {
    await createProject("Web app", "APP");
    await computer.connect(bo);
    await createAgent(bo, "Claude");
  }
  const toChannel = async (person: Person) => {
    await openMenu(person.page);
    await person.page.getByRole("link", { name: "general" }).first().click();
    await expect(person.writeBox).toBeVisible();
  };
  if (pretend) {
    await toChannel(ana);
    await toChannel(bo);
  }
  return { ana, bo, computer, projects, createProject, toChannel };
}

/** Names Claude in the box, with the names loaded anew. */
async function nameClaude(who: Person, box = who.writeBox) {
  await box.blur();
  const loaded = who.page.waitForResponse(/\/channels\/[^/]+\/agents$/);
  await box.focus();
  await loaded;
  await box.pressSequentially("@cla");
  await expect(names(who).getByRole("option")).toHaveText([/Claude/]);
  await expect(names(who).getByRole("option")).toContainText(
    "Agent (AI program)",
  );
  await box.press("Enter");
}

test("Bo retries a draft with Claude without leaving the box", async ({
  open,
}) => {
  const { ana, bo, computer, projects } = await startAsking(open);
  await computer.approve(true, projects[0] ?? "");
  await nameClaude(bo);
  await bo.writeBox.pressSequentially("why does this fail?");

  // Both restoring the draft and focusing the box can ask for the list.
  const agents = /\/channels\/[^/]+\/agents$/;
  const offline = () =>
    bo.page.waitForResponse(
      (response) => agents.test(response.url()) && response.status() === 503,
    );
  await bo.page.route(agents, (route) => route.fulfill({ status: 503 }));
  const restored = offline();
  await bo.page.reload();
  await restored;
  await expect(bo.writeBox).toHaveValue("@Claude why does this fail?");
  await bo.writeBox.blur();
  const focused = offline();
  await bo.writeBox.focus();
  await focused;
  await bo.page.unroute(agents);

  const retried = bo.page.waitForResponse(agents);
  await bo.page.keyboard.press("Enter");
  expect((await retried).ok()).toBe(true);
  await expect(bo.page.getByText(/Claude answers here/)).toBeVisible();
  await expect(bo.writeBox).toBeFocused();
  await expect(bo.writeBox).toHaveValue("@Claude why does this fail?");
  const question = ana.page
    .locator(".channel .message")
    .filter({ hasText: "why does this fail?" });
  await expect(question).toHaveCount(0);
  await bo.page.keyboard.press("Enter");
  await expect(question).toContainText("Waiting for Claude's computer.");
});

test("Bo asks Claude in the channel, and its answer comes into the thread", async ({
  open,
}) => {
  const { ana, bo, computer, projects } = await startAsking(open);
  const [app = ""] = projects;

  // While answers are off, the list offers no agent. Whoever types its name anyway reads that it won't answer.
  await computer.approve(false, app);
  await bo.writeBox.blur();
  const loaded = bo.page.waitForResponse(/\/channels\/[^/]+\/agents$/);
  await bo.writeBox.focus();
  await loaded;
  await bo.writeBox.pressSequentially("@cla");
  await expect(names(bo)).toHaveCount(0);
  const silent = bo.page.getByText(
    "Agents work on tickets, and don't answer in channels yet.",
  );
  await expect(silent).toHaveCount(0);
  await bo.writeBox.pressSequentially("ude which file checks the date?");
  await expect(silent).toBeVisible();
  await bo.writeBox.fill("");
  await expect(silent).toHaveCount(0);

  // Ana may not use it, and reads that before she sends.
  await computer.approve(true, app);
  await nameClaude(ana);
  await expect(
    ana.page.getByText(
      "Claude can't answer here: only people whom Bo has chosen can use it. This sends only your message.",
    ),
  ).toBeVisible();
  await ana.writeBox.fill("");

  await nameClaude(bo);
  await expect(
    bo.page.getByText(
      "Claude answers here, on Bos-MacBook, for up to US$1. That computer is offline, so your question waits for it, for up to an hour.",
    ),
  ).toBeVisible();
  await bo.writeBox.pressSequentially("where do we check the email?");
  await bo.writeBox.press("Enter");
  const question = ana.page
    .locator(".channel .message")
    .filter({ hasText: "where do we check" });
  await expect(question.locator(".w-mention-agent")).toHaveText("@Claude");
  await expect(question).toContainText("Waiting for Claude's computer.");

  const { id, thread } = await computer.take(app);
  expect(thread.at(-1)?.text).toBe("@Claude where do we check the email?");
  await expect(question).toContainText("Claude is looking for an answer.");
  await computer.answer(
    id,
    "In `login.go`, see [the docs](https://example.com/docs) <@channel>",
  );
  await expect(question).not.toContainText("looking for an answer");
  await question.getByRole("link", { name: "1 reply" }).click();
  const { panel } = threadsOf(ana);
  const answer = panel.locator(".message").filter({ hasText: "login.go" });
  await expect(answer.locator(".byline")).toContainText("Claude Agent");
  await expect(answer).toContainText("the docs (https://example.com/docs)");
  await expect(answer.getByRole("link")).toHaveCount(0);
  await expect(answer.locator(".w-mention")).toHaveCount(0);
  await expect(answer).toContainText(
    /From Web app, main at 3f2a91c\. \d+ s, about US\$0\.05\./,
  );

  // The search shows it as Claude's, also to Bo, who asked.
  for (const person of [ana, bo]) {
    await openMenu(person.page);
    const field = person.page
      .getByRole("banner")
      .getByRole("searchbox", { name: "Search" });
    await field.fill("login.go");
    await field.press("Enter");
    const found = person.page
      .getByRole("list", { name: "Messages", exact: true })
      .locator("> li");
    await expect(found).toHaveCount(1);
    await expect(found).toContainText("Claude replied in a thread in #general");
    expect(await found.ariaSnapshot()).toMatch(/\bAgent\b/);
    await expect(found).not.toContainText(/You|Bo/);
  }
  await ana.page
    .getByRole("link", { name: "Open message from Claude" })
    .click();
  await expect(answer).toBeVisible();

  // It leads on to a ticket, and nobody can change its words.
  await answer.hover();
  await expect(answer.getByRole("button", { name: "Edit" })).toHaveCount(0);
  await answer.getByRole("button", { name: "Create ticket" }).click();
  await expect(panel.getByLabel("Title")).toBeVisible();

  // Bo asked, so it is in his inbox, and he can delete it.
  await openMenu(bo.page);
  await link(bo, /^Inbox/).click();
  await expect(main(bo)).toContainText("Claude");
  await expect(main(bo)).toContainText("login.go");
  await bo.page.getByRole("link", { name: "Open thread from Claude" }).click();
  const mine = threadsOf(bo)
    .panel.locator(".message")
    .filter({ hasText: "login.go" });
  await mine.hover();
  await mine.getByRole("button", { name: "Delete" }).click();
  await mine.getByRole("button", { name: "Delete message" }).click();
  await expect(mine).toHaveCount(0);
  await expect(answer).toHaveCount(0);
});

test("the page asks about which project, and says why nothing came", async ({
  open,
}) => {
  const { bo, computer, projects, createProject } = await startAsking(open);
  await createProject("Website", "WEB");
  await computer.approve(true, ...projects);
  await nameClaude(bo);
  await bo.writeBox.pressSequentially("why?");
  await bo.writeBox.press("Enter");
  await expect(
    bo.page.getByText("Nothing was sent. Choose a project first."),
  ).toBeVisible();
  await bo.page.getByLabel("Project", { exact: true }).selectOption("Website");
  await expect(bo.page.getByText("Nothing was sent.")).toHaveCount(0);
  await fits(bo);
  await bo.writeBox.press("Enter");
  await expect(bo.writeBox).toHaveValue("");
  const question = bo.page.locator(".message").filter({ hasText: "why?" });
  await expect(question).toContainText("Waiting for Claude's computer.");
  const { id } = await computer.take(...projects);
  await computer.fail(id, "time");
  await expect(question).toContainText(
    "Claude found no answer in the time it has.",
  );

  // Editing never asks again.
  await question.hover();
  await question.getByRole("button", { name: "Edit" }).click();
  await bo.page.getByLabel("Edit message").pressSequentially(" really?");
  await expect(bo.page.getByText("Claude answers here")).toHaveCount(0);
  await bo.page.getByLabel("Edit message").press("Enter");
  await expect(question).toContainText("(edited)");
  await expect(question).toContainText("found no answer");
});

test("if answers are switched off meanwhile, the message isn't lost", async ({
  open,
}) => {
  const { bo, computer, projects } = await startAsking(open);
  await computer.approve(true, ...projects);
  await nameClaude(bo);
  await bo.writeBox.pressSequentially("where?");
  await computer.approve(false, ...projects);
  await bo.writeBox.press("Enter");
  await expect(
    bo.page.getByText(
      "Not sent. The agent can't answer here any more. Try again to send only your message.",
    ),
  ).toBeVisible();
  await bo.button("Try again").click();
  await expect(bo.page.getByText("Not sent.")).toHaveCount(0);
  const sent = bo.page.locator(".message").filter({ hasText: "where?" });
  await expect(sent).toHaveCount(1);
  await expect(sent).not.toContainText("Waiting for");
});

test("the runner on a real computer takes the question and sends the answer", async ({
  open,
  newRunner,
}) => {
  const { ana, bo, createProject, toChannel } = await startAsking(open, false);
  await createProject("Web app", "APP");
  const laptop = newRunner();
  await connectComputer(bo, laptop);
  await createAgent(bo, "Claude");
  await laptop.connectClaude();
  await laptop.command("allow", "APP", laptop.newProject("web-app"));
  await laptop.close();
  laptop.allowAnswers();
  await laptop.run();

  await toChannel(ana);
  await toChannel(bo);
  await nameClaude(bo);
  await bo.writeBox.pressSequentially("where do we check the email?");
  await bo.writeBox.press("Enter");
  await expect(main(ana).getByText(/^1 reply/)).toBeVisible({
    timeout: 45_000,
  });
  await main(ana)
    .getByText(/^1 reply/)
    .click();
  const answer = threadsOf(ana)
    .panel.locator(".message")
    .filter({ hasText: "login.go" });
  await expect(answer).toContainText(/From Web app, main at [0-9a-f]{7}\./);
  await expect(answer).toContainText("about US$0.02");
  await laptop.close();
});
