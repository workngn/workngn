import { execFileSync } from "node:child_process";
import { expect } from "@playwright/test";
import { link, openAgents } from "./agentPages";
import { agentTeam, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { signIn } from "./signing";
import { threadsOf } from "./thread";
import { main, startProject } from "./ticketing";
import { databaseName } from "./worker";

const day = 86_400_000;
const inbox = (person: Person) => link(person, /^Inbox( |$)/);
const general = (person: Person) => link(person, /^# general/);

// Only this worker's test database. The session was near its end before Bo left.
function ageHistory() {
  const database = new URL(process.env.E2E_MAIN_DATABASE_URL ?? "");
  database.pathname = `/${databaseName}`;
  const sql = `
      UPDATE sessions SET last_used_at = now() - interval '31 days'
        WHERE user_id = (SELECT id FROM users WHERE name = 'Bo');
      UPDATE messages SET sent_at = sent_at - interval '10 days';
      UPDATE messages SET sent_at = sent_at - interval '4 days'
        WHERE text = 'Before the trip';
      UPDATE inbox_items SET created_at = created_at - interval '10 days';
      UPDATE events SET created_at = created_at - interval '10 days';
      UPDATE runs SET created_at = created_at - interval '10 days',
        taken_at = taken_at - interval '10 days',
        ended_at = ended_at - interval '10 days',
        accepted_at = accepted_at - interval '10 days'
        WHERE accepted_at IS NOT NULL;
    `;
  execFileSync(
    "psql",
    ["-X", "-q", "-v", "ON_ERROR_STOP=1", database.href, "-c", sql],
    { stdio: "pipe" },
  );
}

test("two weeks away with an expired tab and a fresh browser", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  const { page } = bo;
  const workspace = new URL(page.url()).pathname.split("/")[2];
  const acme = `/workspaces/${workspace}`;
  const bosId = (await bo.ask("GET", "/me")).id;
  const old = await ana.ask("POST", `${acme}/channels`, {
    name: "holiday",
    private: true,
  });
  await ana.ask("PUT", `${acme}/channels/${old.id}/members/${bosId}`);
  const cy = await open("Cy");
  const invite = await ana.ask("POST", `${acme}/invitations`);
  await cy.createAccount({ invitation: invite.code });
  const talk = await cy.ask("POST", `${acme}/direct-messages`, {
    people: [bosId],
  });

  let version = "1.0.0";
  const health = "**/api/v1/health";
  await page.route(health, (route) =>
    route.fulfill({ json: { database: "ok", version } }),
  );
  await page.clock.setFixedTime(Date.now() - 14 * day);
  await page.reload();
  await page.waitForResponse(health);
  await expect(link(bo, /^# holiday/)).toBeVisible();
  await bo.say("Before the trip");
  await bo.hasSentAll();
  await bo.writeBox.fill("I was thinking");
  await bo.loseConnection("now", true);
  version = "1.0.1";
  await ana.ask("PUT", `${acme}/channels/${old.id}/archive`);

  const channel = new URL(ana.page.url()).pathname.split("/")[4];
  const messages = `${acme}/channels/${channel}/messages`;
  const id = crypto.randomUUID();
  await ana.ask("POST", messages, { id, text: "<@channel> Check this?" });
  for (let i = 1; i <= 60; i++)
    await ana.ask("POST", `${messages}/${id}/replies`, {
      id: crypto.randomUUID(),
      text: `Answer ${i}.`,
    });
  await ana.saveAll(Array.from({ length: 199 }, (_, i) => `News ${i + 2}.`));
  await cy.ask("POST", `${acme}/channels/${talk.id}/messages`, {
    id: crypto.randomUUID(),
    text: "My last day",
  });
  const cyId = (await cy.ask("GET", "/me")).id;
  await ana.ask("DELETE", `${acme}/members/${cyId}`);
  await startProject(ana);
  const { projects } = await ana.ask("GET", `${acme}/projects`);
  for (const title of ["Already fixed", "Still open"]) {
    const tickets = `${acme}/projects/${projects[0].id}/tickets`;
    const ticket = await ana.ask("POST", tickets, {
      id: crypto.randomUUID(),
      title,
    });
    const path = `${acme}/tickets/${ticket.id}`;
    await ana.ask("PATCH", path, { assigneeId: bosId });
    if (title === "Already fixed")
      await ana.ask("PATCH", path, { status: "done" });
  }
  ageHistory();
  await page.clock.setFixedTime(Date.now());
  await bo.getConnectionBack();
  await expect(page.getByLabel("Password")).toBeVisible();
  await signIn(page, "bo");
  await expect(bo.button("Reload page")).toBeVisible();
  await expect(main(bo).getByText(/Check this\?/)).toBeInViewport();
  const fresh = await open("Bo");
  await fresh.page.goto("/");
  await signIn(fresh.page, "bo");
  await expect(fresh.writeBox).toHaveValue("");
  const both = [bo, fresh];
  async function counts(n: number) {
    for (const person of both)
      await expect(inbox(person)).toHaveAccessibleName(
        n ? `Inbox ${n} waiting for you` : "Inbox",
      );
  }

  await counts(3);
  for (const person of both) {
    await expect(link(person, /^# holiday/)).toHaveCount(0);
    // The start page opened #general at the first new message, so the mention there is read.
    await expect(general(person)).toHaveAccessibleName(/New$/);
    await expect(link(person, /^Cy\b/)).toHaveAccessibleName(/New/);
    await inbox(person).click();
    const rows = person.page.getByRole("list", { name: "Your inbox" });
    await expect(rows.locator("> li")).toHaveCount(3);
    await expect(rows).not.toContainText("Already fixed");
    await expect(rows).toContainText("Still open");
    const mention = rows
      .getByRole("listitem")
      .filter({ hasText: "Check this?" });
    await expect(mention.locator("time")).toHaveText(/[A-Z][a-z]{2}/);
    await mention.getByRole("link", { name: "Open message" }).click();
    const { panel } = threadsOf(person);
    await expect(panel.getByText(/Check this\?/)).toBeInViewport();
    await expect(panel.getByText("Answer 60.")).not.toBeInViewport();
    await inbox(person).click();
    await link(person, "Done items").click();
    await expect(person.page.getByRole("list", { name: "Done" })).toContainText(
      "Already fixed",
    );
  }
  await counts(3);

  for (const person of both) {
    await general(person).click();
    await expect(person.message("News 200.")).not.toBeInViewport();
    await expect(
      person.page.getByRole("separator", { name: "New messages" }),
    ).toBeInViewport();
    if (person === bo) {
      // Both browsers have read part of the channel. The mention can be on an earlier page.
      await person.showAll();
      await expect(main(person).getByText(/Check this\?/)).toBeAttached();
      const before = person.message("Before the trip");
      await expect(before.locator("time")).toHaveText(/[A-Z][a-z]{2}/);
    }
    const latest = person.page.getByRole("button", {
      name: /^Go to newest \(\d+\)$/,
    });
    await latest.press("Enter");
    await expect(person.message("News 200.")).toBeInViewport();
    await person.button("Go to new messages").press("Enter");
    await expect(person.page.locator(".channel .new-line")).toBeInViewport();
    await latest.press("Enter");
    await expect(person.message("News 200.")).toBeInViewport();
    await expect(person.message("News 200.")).toBeFocused();
    await expect(general(person)).toHaveAccessibleName(/New/);
  }
  await counts(3);
  await bo.button("Mark channel as read").click();
  for (const person of both)
    await expect(general(person)).toHaveAccessibleName("# general");
  await counts(3);
  await inbox(fresh).click();
  await main(fresh)
    .getByRole("listitem")
    .filter({ hasText: "Check this?" })
    .getByRole("button", { name: "Mark as done" })
    .click();
  await counts(2);
  for (const person of both) {
    await link(person, /^Cy\b/).click();
    await person.sees("My last day");
    await expect(main(person)).toContainText(
      "isn't in this workspace any more",
    );
    await expect(
      person.page.getByRole("textbox", { name: "Message Cy" }),
    ).toHaveCount(0);
  }
  await counts(1);
  for (const person of both) {
    await expect(link(person, /^Cy\b/)).toHaveAccessibleName(/Closed/);
    await expect(link(person, /^Cy\b/)).not.toHaveAccessibleName(/New/);
    await general(person).click();
    await expect(person.writeBox).toHaveValue(
      person === bo ? "I was thinking" : "",
    );
    await link(person, "My work").click();
    await expect(main(person)).toContainText("Still open");
    await expect(main(person)).not.toContainText("Already fixed");
  }
  await counts(1);
  await general(ana).click();
  await ana.sees("News 200.");
  await ana.doesNotSee("I was thinking");
});

test("the starter can see who accepted the result while he was away", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(open, laptop, true, { cable: true });
  await openAgents(ana);
  await link(ana, "Claude").click();
  await ana.page.getByLabel("Share with").selectOption("Bo");
  await ana.button("Share agent").click();
  await expect(main(ana)).toContainText("Bo can use Claude now.");
  await laptop.showChanges("PAY");
  await laptop.run();

  const workspace = new URL(ana.page.url()).pathname.split("/")[2];
  const acme = `/workspaces/${workspace}`;
  const { projects } = await ana.ask("GET", `${acme}/projects`);
  const project = projects[0].id;
  const ticket = await ana.ask("POST", `${acme}/projects/${project}/tickets`, {
    id: crypto.randomUUID(),
    title: "Card refunds",
  });
  const path = `/w/${workspace}/p/${project}/t/${ticket.id}`;
  await bo.page.goto(new URL(path, bo.page.url()).href);
  await bo.page.getByLabel("Assignee").selectOption("Claude");
  await bo.button("Start Claude").click();
  await expect(work(bo)).toContainText("It works on this ticket now.");
  await inbox(bo).click();
  // That Ana shared the agent.
  await main(bo).getByRole("button", { name: "Mark as done" }).click();
  await expect(inbox(bo)).toHaveAccessibleName("Inbox");
  await bo.loseConnection("now", true);
  laptop.letAgentFinish();
  await ana.page.goto(path);
  await main(ana).getByRole("link", { name: "Read the changes" }).click();
  await ana.button("Accept result").click();
  await ana.page
    .getByRole("group", { name: /^Accept the result/ })
    .getByRole("button", { name: "Accept result" })
    .click();
  await expect(ana.heading("Accepted by Ana")).toBeVisible();

  ageHistory();
  await bo.getConnectionBack();
  await signIn(bo.page, "bo");
  const fresh = await open("Bo");
  await fresh.page.goto("/");
  await signIn(fresh.page, "bo");
  for (const person of [bo, fresh]) {
    await expect(inbox(person)).toHaveAccessibleName("Inbox 1 waiting for you");
    await inbox(person).click();
    await main(person).getByRole("link", { name: "Open run" }).click();
    await main(person).getByRole("link", { name: "Read the changes" }).click();
    await expect(person.heading("Accepted by Ana")).toBeVisible();
    await expect(person.button("Accept result")).toHaveCount(0);
  }
  await fresh.button("Mark as done").click();
  for (const person of [bo, fresh])
    await expect(inbox(person)).toHaveAccessibleName("Inbox");
});

test("a queued answer needs a new press after two weeks", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  let posts = 0;
  await page.route("**/messages", async (route) => {
    if (route.request().method() === "POST" && ++posts === 1) await held;
    await route.continue();
  });
  try {
    await bo.sayAll(["First", "Still today?"]);
    await expect(page.getByText("Sending…")).toHaveCount(2);
    await page.clock.setFixedTime(Date.now() + 14 * day);
  } finally {
    release();
  }
  await ana.sees("First");
  await expect(bo.message("Still today?")).toContainText("12 hours");
  expect(posts).toBe(1);
  await ana.doesNotSee("Still today?");
  await bo.button("Try again").click();
  await ana.sees("Still today?");
  expect(posts).toBe(2);
});
