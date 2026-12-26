import { expect } from "@playwright/test";
import { request, test, turnOn } from "./aiHelp";
import type { FakeAI } from "./aiService";
import { type Open, startTeam } from "./journey";
import { threadsOf } from "./thread";
import { startProject, ways } from "./ticketing";

const kinds = ["thread", "channel", "draft"] as const;
type Kind = (typeof kinds)[number];
const first = "Cards fail";
const reply = "Only old cards";
const point = { text: "Check the cards", messages: [2] };
const draft = {
  title: point.text,
  description: "Check payment",
  priority: "high",
  labels: [1],
};

async function prepare(open: Open, fake: FakeAI, kind: Kind) {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  const thread = threadsOf(bo);
  if (kind === "draft") {
    await startProject(ana);
    const { projects } = await request(ana.page, "GET", "projects");
    for (const name of ["Bug", "Payments"])
      await request(ana.page, "POST", `projects/${projects[0].id}/labels`, {
        id: crypto.randomUUID(),
        name,
        color: "teal",
      });
  }
  await turnOn(ana, fake, kind === "draft" ? "drafts" : "summaries");
  const channel = kind === "channel";
  if (channel) {
    await bo.say("Before");
    await bo.hasSentAll();
    await page.getByRole("link", { name: "All channels" }).click();
    await expect(bo.heading("All channels")).toBeVisible();
    await ana.saveAll([first, reply, "Third", "Fourth", "Fifth"]);
    await ways(bo, "Channels").getByRole("link", { name: "# general" }).click();
    await bo.sees("Fifth");
  } else {
    await bo.saveAll([first]);
    await thread.open(first);
    await bo.saveAll([reply]);
    await expect(thread.inThread(reply)).toBeVisible();
  }
  const area = channel ? thread.channel : thread.panel;
  const button = (name: string | RegExp) =>
    area.getByRole("button", { name, exact: true });
  const offer = button(
    channel
      ? /^Summarize new messages/
      : kind === "draft"
        ? "Draft with AI"
        : /^Summarize with/,
  );
  const source = channel ? thread.inChannel(reply) : thread.inThread(reply);
  const summary = area.getByRole("region", { name: "Summary" });
  const more = area.locator("form summary").filter({ hasText: /^More/ });
  const title = area.getByLabel("Title");
  const description = area.getByLabel("Description");
  let requests = 0;
  page.on("request", (r) => {
    if (r.method() === "POST" && /\/(summary|draft)$/.test(r.url())) requests++;
  });
  async function send() {
    await offer.click();
    await button(channel ? "Send messages" : "Send thread").click();
  }
  return {
    ana,
    bo,
    thread,
    area,
    button,
    source,
    summary,
    more,
    title,
    description,
    send,
    requests: () => requests,
  };
}

const formatting = "<b>Check</b> **cards** [here](https://example.com)";
const arabic = "تحقق من البطاقات القديمة";
const unusable = "gave an answer that we can't use";
const another = "Try again, or ask an owner";
const failures = [
  { answer: "", says: unusable, next: another },
  { answer: "Invented, without JSON", says: unusable, next: another },
  { answer: "x".repeat(300_000), says: unusable, next: another },
  {
    answer: '{"title":"Invented","about":[',
    cut: true,
    says: "reached our length limit",
    next: another,
  },
  {
    status: 400,
    says: "didn't accept the question",
    next: "Ask an owner to check",
  },
  {
    status: 429,
    says: "is overloaded",
    next: "Try again in a few minutes.",
  },
  { status: 504, says: "didn't answer in time", next: "Try again." },
  { silent: true, says: "can't be reached", next: "Try again later." },
];

for (const kind of kinds) {
  const ticket = kind === "draft";
  test(`${kind}: each failure says why, costs one request, and a good answer still comes`, async ({
    open,
    fake,
  }) => {
    const at = await prepare(open, fake, kind);
    const { area, button, source, summary, title, description } = at;
    const again = button(ticket ? "Draft with AI" : "Try again");
    for (const [index, failure] of failures.entries()) {
      const { answer = "", cut, status = 0, silent = false } = failure;
      fake.say(answer, cut ? "length" : undefined);
      fake.refuse(status);
      fake.hangUp(silent);
      if (index === 0) {
        const release = fake.hold();
        await at.send();
        const pending = button(ticket ? "Drafting…" : "Summarizing…");
        await expect(pending).toBeDisabled();
        await pending.press("Enter"); // pressing twice asks once
        await expect.poll(() => fake.asked.length).toBe(1);
        release();
      } else await again.click();
      const alert = area.getByRole("alert");
      await expect(alert).toContainText(failure.says);
      await expect(alert).toContainText(failure.next);
      await expect(alert).toContainText(
        `There is no ${ticket ? "draft" : "summary"}.`,
      );
      await expect(area).not.toContainText("Invented");
      await expect(summary).toHaveCount(0);
      await expect(title).toHaveCount(0);
      expect(at.requests()).toBe(index + 1);
      expect(fake.asked).toHaveLength(index + 1);
    }

    fake.hangUp(false);
    const long = "x".repeat(5000);
    if (ticket) {
      fake.say(
        JSON.stringify({
          ...draft,
          title: formatting,
          description: long,
          priority: "Invented",
          labels: [1, 99],
          assignee: "Invented",
        }),
      );
      await again.click();
      await expect(title).toHaveValue(formatting);
      await expect(description).toHaveValue(`${"x".repeat(3999)}…`);
      await expect(area).toContainText("It can be wrong, so check it first.");
      await at.more.click();
      await expect(area.getByLabel("Priority")).toHaveValue("none");
      await expect(area.getByLabel("Assignee")).toHaveValue("");
      await expect(button(/^Remove the label/)).toHaveCount(1);
    } else {
      const texts = [formatting, arabic, long];
      fake.say(
        JSON.stringify({
          about: [{ text: "Invented", messages: [99] }],
          open: texts.map((text) => ({ text, messages: [2, 99] })),
        }),
      );
      await again.click();
      await expect(summary).toContainText(
        "It can be wrong. Only you can see it.",
      );
      await expect(summary.locator("li > span[dir=auto]")).toHaveText([
        formatting,
        arabic,
        `${"x".repeat(299)}…`,
      ]);
      await expect(summary.locator("a, b, strong")).toHaveCount(0);
      const links = summary.getByRole("button", { name: /message of/ });
      await expect(links).toHaveCount(3);
      await links.first().click();
      await expect(source).toBeFocused();
    }
    await expect(area).not.toContainText("Invented");
    expect(fake.asked).toHaveLength(failures.length + 1);
  });
}

test("a late draft keeps the writer's choices and warns about a new reply", async ({
  open,
  fake,
}) => {
  const { bo, thread, area, button, title, description, more, send } =
    await prepare(open, fake, "draft");
  await button("Create ticket").click();
  await title.fill("My title");
  await more.click();
  await area.getByLabel("Priority").selectOption("urgent");
  await area.getByLabel("Assignee").selectOption({ label: "Ana" });
  await area.locator("summary", { hasText: "Labels" }).click();
  await area.getByLabel("Payments").check();
  await bo.page.keyboard.press("Escape");
  await button("Cancel").click();
  await button("Create ticket").click();
  await expect(title).toHaveValue("My title");
  await button("Cancel").click();
  fake.say(JSON.stringify(draft));
  const release = fake.hold();
  try {
    await send();
    await expect.poll(() => fake.asked.length).toBe(1);
    await bo.saveAll(["New cards too"]);
    await expect(thread.inThread("New cards too")).toBeVisible();
    await bo.page.keyboard.press("Escape");
    await expect(area).toHaveCount(0);
    await thread.open(first);
    await expect(button("Drafting…")).toBeVisible();
  } finally {
    release();
  }
  await expect(area).toContainText("The thread has changed since this draft.");
  await expect(title).toHaveValue("My title");
  await expect(more).toContainText("Ana, Urgent, Payments");
  await description.fill("My description");
  await button("Close draft").click();
  await button("Open ticket draft").click();
  await expect(description).toHaveValue("My description");
  await expect(title).toHaveValue("My title");
  await expect(more).toContainText("Ana, Urgent, Payments");
  expect(fake.asked).toHaveLength(1);

  // It was paid, so it can still be copied after nothing can become a ticket any more.
  const message = thread.inChannel(first);
  await message.hover();
  await message.getByRole("button", { name: "Delete", exact: true }).click();
  await message.getByRole("button", { name: "Delete message" }).click();
  await expect(area).toContainText("The first message is gone");
  await expect(title).toHaveValue("My title");
  await expect(description).toHaveValue("My description");
  await expect(button("Create ticket")).toHaveCount(0);
});

for (const kind of kinds) {
  test(`${kind} explains a deletion while the service reads`, async ({
    open,
    fake,
  }) => {
    const { ana, thread, area, button, summary, title, send } = await prepare(
      open,
      fake,
      kind,
    );
    const ticket = kind === "draft";
    fake.say(JSON.stringify(ticket ? draft : { about: [point] }));
    const release = fake.hold();
    try {
      await send();
      await expect.poll(() => fake.asked.length).toBe(1);
      const message =
        kind === "channel"
          ? threadsOf(ana).inChannel(reply)
          : thread.inThread(ticket ? first : reply);
      await message.hover();
      await message
        .getByRole("button", { name: "Delete", exact: true })
        .click();
      await message.getByRole("button", { name: "Delete message" }).click();
      await expect(message).toHaveCount(0);
    } finally {
      release();
    }
    await expect(area.getByRole("alert")).toContainText(
      "Someone deleted a message while the AI read it",
    );
    await expect(summary).toHaveCount(0);
    await expect(title).toHaveCount(0);
    if (kind === "channel") {
      await expect(thread.inChannel(reply)).toHaveCount(0);
      await expect(button("Try again")).toBeEnabled();
    } else {
      await expect(area.getByRole("alert")).toContainText(
        "Someone deleted a message",
      );
      await expect(button(ticket ? "Draft with AI" : "Try again")).toHaveCount(
        0,
      );
      await button("Hide problem").click();
      await expect(area.getByRole("alert")).toHaveCount(0);
    }
    expect(fake.asked).toHaveLength(1);
  });
}

for (const kind of ["thread", "channel"] as const) {
  test(`${kind} marks a summary as old if a message arrives while the service reads`, async ({
    open,
    fake,
  }) => {
    const { ana, bo, thread, button, summary, source, send } = await prepare(
      open,
      fake,
      kind,
    );
    fake.say(JSON.stringify({ about: [point] }));
    const release = fake.hold();
    try {
      await send();
      await expect.poll(() => fake.asked.length).toBe(1);
      const channel = kind === "channel";
      await (channel ? ana : bo).saveAll(["One more"]);
      await expect(
        channel ? thread.inChannel("One more") : thread.inThread("One more"),
      ).toBeVisible();
    } finally {
      release();
    }
    await expect(summary).toContainText(
      kind === "channel"
        ? "there are newer ones"
        : "this summary is out of date",
    );
    await expect(button("Summarize again")).toBeEnabled();
    await summary.getByRole("button", { name: /message of/ }).click();
    await expect(source).toBeFocused();
    expect(fake.asked).toHaveLength(1);
  });
}

test("a failed summary of a channel has no dead button once nothing is new", async ({
  open,
  fake,
}) => {
  const { bo, area, button, send } = await prepare(open, fake, "channel");
  fake.refuse(429);
  await send();
  await expect(area.getByRole("alert")).toContainText("is overloaded");
  await expect(button("Try again")).toBeEnabled();
  await bo.page.getByRole("link", { name: "All channels" }).click();
  await expect(bo.heading("All channels")).toBeVisible();
  await ways(bo, "Channels").getByRole("link", { name: "# general" }).click();
  await expect(area.getByRole("alert")).toContainText("is overloaded");
  await expect(button("Try again")).toHaveCount(0);
  await button("Hide problem").click();
  await expect(area.getByRole("alert")).toHaveCount(0);
  expect(fake.asked).toHaveLength(1);
});
