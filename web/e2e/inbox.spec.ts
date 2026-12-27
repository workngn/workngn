import { expect } from "@playwright/test";
import { type Open, startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { threadsOf } from "./thread";
import { openForm, startProject, title } from "./ticketing";

/** What someone does and sees in their inbox. */
function inboxOf({ page, heading, button }: Person) {
  const link = page.getByRole("link", { name: /^Inbox/ });
  const items = page.getByRole("list", { name: "Your inbox" }).locator("> li");
  const item = (text: string) => items.filter({ hasText: text });
  return {
    link,
    item,
    items,
    empty: heading("Nothing waits for you"),
    done: (text: string) => item(text).getByText("Done", { exact: true }),
    async open() {
      await link.click();
      await expect(heading("Inbox")).toBeVisible();
    },
    async counts(open: number) {
      await expect(link).toHaveAccessibleName(
        open === 0 ? "Inbox" : `Inbox ${open} waiting for you`,
      );
    },
    press: (text: string, name: string) =>
      item(text).getByRole("button", { name }).click(),
    all: button("Mark all as done"),
  };
}

/** Everyone in the channel is mentioned, because the page can't choose a name yet. */
async function mention(person: Person, ...texts: string[]) {
  for (const text of texts) await person.say(`<@channel> ${text}`);
  await person.hasSentAll();
}

async function startInbox(open: Open, phone = false) {
  const { ana, bo } = await startTeam(open, { phone });
  return { ana, bo, inbox: inboxOf(bo) };
}

test("a mention arrives live, is opened, done and taken back", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await inbox.counts(0);
  await inbox.open();
  await expect(inbox.empty).toBeVisible();

  await mention(ana, "Can you look?");
  await inbox.counts(1);
  await expect(inbox.item("Ana mentioned you in #general")).toContainText(
    "@channel Can you look?",
  );
  await expect(inbox.empty).toHaveCount(0);

  // The button keeps the keyboard, so a mistake is one press away.
  await inbox.press("look?", "Mark as done");
  await expect(inbox.done("look?")).toBeVisible();
  await inbox.counts(0);
  await expect(
    inbox.item("look?").getByRole("button", { name: "Take back" }),
  ).toBeFocused();
  await bo.page.keyboard.press("Enter");
  await expect(inbox.done("look?")).toHaveCount(0);
  await inbox.counts(1);

  await inbox.item("look?").getByRole("link", { name: "Open message" }).click();
  await expect(threadsOf(bo).panel).toContainText("Can you look?");
  await inbox.counts(1); // someone may wait for an answer
  await inbox.open();
  await inbox.press("look?", "Mark as done");
  await inbox.counts(0);
  await bo.page.getByRole("link", { name: "# general" }).click();
  await inbox.open();
  await expect(inbox.empty).toBeVisible();
});

test("each item marked as done updates the same live region", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await mention(ana, "First", "Second");
  await inbox.open();
  const status = bo.page.locator('.inbox > [role="status"]');
  await inbox.press("First", "Mark as done");
  await expect(status).toHaveText("Marked as done.");
  const first = await status.evaluateHandle((node) => node.firstChild);
  await inbox.press("Second", "Mark as done");
  await expect(inbox.done("Second")).toBeVisible();
  await expect(status).toHaveText("Marked as done.");
  expect(
    await status.evaluate((node, old) => node.firstChild !== old, first),
  ).toBe(true);
});

test("a reply opens its thread, and reading it there is enough", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await bo.say("Lunch?");
  await bo.hasSentAll();
  await inbox.open();
  const thread = threadsOf(ana);
  await ana.sees("Lunch?");
  await thread.open("Lunch?");
  await thread.reply("At twelve");
  await expect(inbox.item("Ana replied in a thread in #general")).toContainText(
    "At twelve",
  );
  await inbox.counts(1);
  await inbox
    .item("At twelve")
    .getByRole("link", { name: "Open thread" })
    .click();
  await expect(threadsOf(bo).panel).toContainText("At twelve");
  await inbox.counts(0);
});

test("a thread is one row, and opens the first reply that Bo hasn't read", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await bo.say("Lunch?");
  await bo.hasSentAll();
  await ana.sees("Lunch?");
  await threadsOf(ana).open("Lunch?");
  const reply = (n: number) => `${n === 3 ? "<@channel> " : ""}Reply ${n}.`;
  await ana.saveAll(Array.from({ length: 70 }, (_, n) => reply(n + 1)));
  await inbox.counts(1);
  const threads = bo.page.getByRole("link", {
    name: /^New replies in a thread/,
  });
  await expect(threads).toHaveAccessibleName(/Mentions you$/);
  await expect(
    bo.page.getByRole("link", { name: /^# general/ }),
  ).not.toHaveAccessibleName(/Mentions you/);

  await inbox.open();
  await expect(inbox.items).toHaveCount(1);
  await expect(inbox.items).toContainText("70 messages, 1 mentions you");
  await inbox.items.getByRole("link", { name: "Open thread" }).click();
  const { panel } = threadsOf(bo);
  await expect(panel.getByText("Reply 1.", { exact: true })).toBeInViewport();
  await expect(panel.getByText("Reply 70.")).not.toBeInViewport();
  // Only what he saw is read. The rest and the mention still wait.
  await inbox.open();
  await expect(inbox.items).toContainText(/\b[4-6]\d messages, 1 mentions you/);
  await inbox.items.getByRole("link", { name: "Open thread" }).click();
  // The first ones can still be in view above it.
  const next = panel.locator(".new-line + .message:focus");
  await expect(next).toBeInViewport();
  await expect(next).toContainText(/Reply (?!1\.)\d+\./);
});

test("nothing moves when something new comes, and clearing leaves it alone", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await mention(ana, "First", "Second");
  await inbox.open();
  await expect(inbox.items).toHaveCount(2);
  const before = await inbox.item("First").boundingBox();
  await mention(ana, "Third");
  const show = bo.button("Show 1 new");
  await expect(show).toBeVisible();
  await expect(inbox.items).toHaveCount(2);
  expect(await inbox.item("First").boundingBox()).toEqual(before);

  await inbox.all.click();
  await expect(inbox.done("First")).toBeVisible();
  await expect(inbox.done("Second")).toBeVisible();
  await inbox.counts(1);
  await expect(bo.heading("Inbox")).toBeFocused();
  await show.click();
  await expect(inbox.items).toHaveCount(1);
  await expect(inbox.item("Third")).toBeVisible();
  await expect(inbox.done("Third")).toHaveCount(0);
});

test("something new still waits if the answer to clearing comes late", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await mention(ana, "First", "Second");
  await inbox.open();
  await expect(inbox.items).toHaveCount(2);
  await mention(ana, "Third");
  await expect(bo.button("Show 1 new")).toBeVisible();
  // The live news arrives first, and the list loads again without the two.
  await bo.page.route("**/inbox/done", async (route) => {
    const answer = await route.fetch();
    await inbox.counts(1);
    await expect(inbox.item("First")).toHaveCount(0);
    await route.fulfill({ response: answer });
  });
  await inbox.all.click();
  await expect(inbox.done("First")).toBeVisible();
  await expect(inbox.done("Second")).toBeVisible();
  await expect(inbox.item("Third")).toHaveCount(0);
  await bo.button("Show 1 new").click();
  await expect(inbox.items).toHaveCount(1);
  await expect(inbox.item("Third")).toBeVisible();
});

test("an edited message changes, and a deleted one goes", async ({ open }) => {
  const { ana, inbox } = await startInbox(open);
  await mention(ana, "One", "Two");
  await inbox.open();
  await expect(inbox.items).toHaveCount(2);
  const row = (text: string) => ana.page.locator(".message", { hasText: text });
  await row("Two").hover();
  await row("Two").getByRole("button", { name: "Edit" }).click();
  await ana.page.getByLabel("Edit message").fill("<@channel> Second");
  await ana.button("Save changes").click();
  await expect(inbox.item("Second")).toBeVisible();
  await expect(inbox.item("Two")).toHaveCount(0);
  await row("One").hover();
  await row("One").getByRole("button", { name: "Delete" }).click();
  await ana.button("Delete message").click();
  await expect(inbox.items).toHaveCount(1);
  await inbox.counts(1);
});

test("clearing everything is undone with one press", async ({ open }) => {
  const { ana, bo, inbox } = await startInbox(open);
  const texts = Array.from({ length: 55 }, (_, n) => `Item ${n + 1}.`);
  await mention(ana, ...texts);
  await inbox.counts(55);
  await inbox.open();
  await inbox.press("Item 54.", "Mark as done"); // on purpose, so it stays done
  await inbox.counts(54);
  await inbox.all.click();
  await inbox.counts(0);
  await expect(
    bo.page.getByText("Everything is marked as done."),
  ).toBeVisible();
  await expect(bo.heading("Inbox")).toBeFocused();
  // Something new in the meantime has nothing to do with it.
  await mention(ana, "Meanwhile");
  await inbox.counts(1);
  await bo.button("Undo").click();
  await inbox.counts(55);
  await expect(bo.button("Undo")).toHaveCount(0);
  await expect(inbox.done("Item 55.")).toHaveCount(0);
  await expect(inbox.done("Item 54.")).toBeVisible();
  // Also what was too old to be on the page comes back, down to the oldest one.
  await expect(
    inbox.items.filter({ hasText: /Item 1\.$|Item 1\.\D/ }),
  ).toHaveCount(1);
  await expect(inbox.all).toBeVisible();
});

test("earlier items, and clearing them all", async ({ open }) => {
  const { ana, bo, inbox } = await startInbox(open);
  const texts = Array.from({ length: 55 }, (_, n) => `Item ${n + 1}.`);
  await mention(ana, ...texts);
  await inbox.counts(55);
  await inbox.open();
  // On a slow computer, the next frame can come before the new items are there.
  await bo.page.evaluate(() => {
    window.requestAnimationFrame = (then) => {
      then(performance.now());
      return 0;
    };
  });
  await bo.button("Show earlier").click();
  await expect(inbox.items).toHaveCount(55);
  await expect(inbox.item("Item 5.")).toBeFocused();
  await expect(bo.button("Show earlier")).toHaveCount(0);
  await inbox.all.click();
  await inbox.counts(0);
  await expect(inbox.done("Item 1.")).toBeVisible();
});

test("a refusal is shown, and nothing looks done", async ({ open }) => {
  const { ana, bo, inbox } = await startInbox(open);
  await mention(ana, "One");
  await inbox.open();
  await bo.page.route("**/inbox/**", (route) => route.abort());
  await inbox.press("One", "Mark as done");
  await expect(bo.page.getByRole("alert")).toContainText("can't be reached");
  await expect(inbox.done("One")).toHaveCount(0);
  await inbox.counts(1);
});

test("the inbox fits on a phone", async ({ open }) => {
  const { ana, bo, inbox } = await startInbox(open, true);
  await mention(ana, `One ${"long".repeat(60)}`);
  await openMenu(bo.page);
  await inbox.link.tap();
  await expect(inbox.item("One")).toBeVisible();
  const tooWide = await bo.page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth,
  );
  expect(tooWide, "pixels that stick out at the side").toBeLessThanOrEqual(0);

  // Marking something as done moves nothing.
  const height = async () => (await inbox.item("One").boundingBox())?.height;
  const before = await height();
  await inbox.press("One", "Mark as done");
  await expect(inbox.done("One")).toBeVisible();
  expect(await height()).toBe(before);
});

test("a conversation is one row, and a new message stays when it is done", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  const { page } = ana;
  await page.getByRole("link", { name: "All direct messages" }).click();
  await ana.button("New message").click();
  await page.getByRole("combobox", { name: "Write to" }).fill("Bo");
  await page.keyboard.press("Enter");
  await ana.button("Start conversation").click();
  const box = page.getByRole("textbox", { name: "Message Bo", exact: true });
  const write = async (text: string) => {
    await box.fill(text);
    await box.press("Enter");
  };
  await write("Do you have a minute?");
  await write("It's about Thursday");
  await inbox.counts(1);
  await inbox.open();
  await expect(inbox.items).toHaveCount(1);
  await expect(inbox.item("It's about Thursday")).toContainText("2 messages");

  // The third one waits behind the button, and the row keeps standing for the first two.
  await write("Never mind, solved");
  await inbox.counts(1);
  await expect(bo.button("Show 1 new")).toBeVisible();
  await expect(inbox.items).toHaveCount(1);
  await inbox.press("Thursday", "Mark as done");
  await expect(inbox.done("Thursday")).toBeVisible();
  await inbox.counts(1);
  await inbox.press("Thursday", "Take back");
  await inbox.counts(1);
  await expect(inbox.item("Thursday")).toContainText("2 messages");

  await bo.button("Show 1 new").click();
  await expect(inbox.items).toHaveCount(1);
  await expect(inbox.item("Never mind")).toContainText("3 messages");
  await inbox.press("Never mind", "Mark as done");
  await inbox.counts(0);
});

test("a ticket for Bo arrives, opens, and goes when it's taken back", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await startProject(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  const assignee = ana.page.getByLabel("Assignee");
  await inbox.open();
  await assignee.selectOption("Bo");
  await inbox.counts(1);
  const item = inbox.item("Ana assigned PAY-1 to you: Paying fails");
  await expect(item).toBeVisible();
  await ana.button("Edit title and description").click();
  await title(ana).fill("Old cards fail");
  await ana.button("Save changes").click();
  await expect(
    inbox.item("Ana assigned PAY-1 to you: Old cards fail"),
  ).toBeVisible();
  await expect(item).toHaveCount(0);
  await inbox.items.getByRole("link", { name: "Open ticket" }).click();
  await expect(bo.heading("Old cards fail")).toBeVisible();
  await inbox.counts(1); // like a mention, it stays until it's done
  await assignee.selectOption("Nobody");
  await inbox.counts(0);
  await inbox.open();
  await expect(inbox.empty).toBeVisible();
});

test("a mention and a ticket assignment still count separately after reload", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await mention(ana, "Check the receipts");
  await startProject(ana);
  await title(ana).fill("Missing receipt");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Missing receipt")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Bo");
  await inbox.counts(2);
  await inbox.open();
  await bo.page.reload();
  await inbox.counts(2);
  await expect(inbox.items).toHaveText([
    /Ana assigned PAY-1 to you: Missing receipt/,
    /Check the receipts/,
  ]);
  await bo.page.getByRole("link", { name: "My work" }).click();
  await expect(bo.page.getByRole("main")).toContainText("Missing receipt");
});

test("Bo finds what he finished, and takes it back", async ({ open }) => {
  const { ana, bo, inbox } = await startInbox(open);
  await mention(ana, "First", "Second");
  await inbox.counts(2);
  await inbox.open();
  await inbox.press("First", "Mark as done");
  await inbox.counts(1);

  // Without this list, the item is out of reach as soon as he looks elsewhere.
  await bo.page.getByRole("link", { name: "Done items" }).click();
  await expect(bo.heading("Done")).toBeVisible();
  const items = bo.page.getByRole("list", { name: "Done" }).locator("> li");
  await expect(items).toHaveCount(1);
  await expect(items).toContainText("First");
  await items.getByRole("button", { name: "Take back" }).click();
  await inbox.counts(2);
  await expect(
    items.getByRole("button", { name: "Mark as done" }),
  ).toBeFocused();

  await bo.page.getByRole("link", { name: "Back to the inbox" }).click();
  await expect(inbox.items).toHaveCount(2);
  await bo.page.getByRole("link", { name: "Done items" }).click();
  await expect(bo.heading("Nothing is done yet")).toBeVisible();
});

test("marking an item as done shows the server's own message", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await mention(ana, "One");
  await inbox.open();
  const message = "This item changed. Try again.";
  await bo.page.route("**/inbox/*/done", (route) =>
    route.fulfill({ status: 409, json: { code: "conflict", message } }),
  );
  await inbox.press("One", "Mark as done");
  await expect(bo.page.getByRole("alert")).toContainText(message);
  await expect(inbox.done("One")).toHaveCount(0);
});

test("a direct message that is done opens in view, with many after it", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await ana.page.getByRole("link", { name: "All direct messages" }).click();
  await ana.button("New message").click();
  const choice = ana.page.getByRole("combobox", { name: "Write to" });
  await choice.fill("Bo");
  await choice.press("Enter");
  await ana.button("Start conversation").click();
  await ana.page.getByRole("textbox", { name: "Message Bo" }).fill("At twelve");
  await ana.page.keyboard.press("Enter");
  await inbox.open();
  await inbox.press("At twelve", "Mark as done");
  await expect(inbox.done("At twelve")).toBeVisible();
  await ana.hasSentAll();
  await ana.saveAll(Array.from({ length: 70 }, (_, n) => `Later ${n + 1}.`));

  await bo.page.getByRole("link", { name: "Done items" }).click();
  await bo.page
    .getByRole("listitem")
    .filter({ hasText: "At twelve" })
    .getByRole("link", { name: "Open conversation" })
    .click();
  const message = bo.message("At twelve");
  await expect(message).toBeInViewport();
  await expect(message).toBeFocused();
});

test("Back restores the open and done lists without bringing back finished items", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await ana.saveAll(
    Array.from({ length: 54 }, (_, n) => `<@channel> Parcel ${n}.`),
  );
  await inbox.counts(54);
  await inbox.open();
  await bo.button("Show earlier").click();
  await inbox.press("Parcel 2.", "Mark as done");
  await inbox.counts(53);
  const link = inbox.item("Parcel 1.").getByRole("link");
  await link.press("Enter");
  await expect(threadsOf(bo).panel).toContainText("Parcel 1.");
  await bo.page.goBack();
  await expect(inbox.items).toHaveCount(53);
  await expect(inbox.item("Parcel 2.")).toHaveCount(0);
  await expect(link).toBeFocused();
  await expect(link).toBeInViewport();

  await link.click();
  await expect(threadsOf(bo).panel).toContainText("Parcel 1.");
  await inbox.open();
  await expect(inbox.items).toHaveCount(50);
  await inbox.all.click();
  await inbox.counts(0);
  await bo.page.getByRole("link", { name: "Done items" }).click();
  await bo.button("Show earlier").click();
  const done = bo.page.getByRole("list", { name: "Done" }).locator("> li");
  const again = done.filter({ hasText: "Parcel 1." }).getByRole("link");
  await again.click();
  await expect(threadsOf(bo).panel).toContainText("Parcel 1.");
  await bo.page.goBack();
  await expect(done).toHaveCount(54);
  await expect(again).toBeFocused();
  await expect(again).toBeInViewport();
});

test("done and take back name the message after the visible words", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await mention(ana, "First", "Second");
  await inbox.open();
  for (const text of ["First", "Second"]) {
    const about = `Ana: @channel ${text}`;
    await bo.button(`Mark as done, ${about}`).click();
    await expect(bo.button(`Take back, ${about}`)).toBeVisible();
  }
});

test("the inbox only links complete addresses", async ({ open }) => {
  const { ana, bo, inbox } = await startInbox(open);
  const { page } = ana;
  await page.getByRole("link", { name: "All direct messages" }).click();
  await ana.button("New message").click();
  await page.getByRole("combobox", { name: "Write to" }).fill("Bo");
  await page.keyboard.press("Enter");
  await ana.button("Start conversation").click();
  const box = page.getByRole("textbox", { name: "Message Bo", exact: true });
  const long = `https://example.com/${"a".repeat(420)}/report`;
  await box.fill(long);
  await box.press("Enter");
  await inbox.counts(1);
  await inbox.open();
  const preview = inbox.items.locator(".message");
  await expect(preview).toContainText(long.slice(0, 100));
  await expect(preview.getByRole("link")).toHaveCount(0);

  const short = "https://example.com/report";
  await box.fill(short);
  await box.press("Enter");
  await bo.button("Show 1 new").click();
  await expect(preview.getByRole("link")).toHaveAttribute("href", short);
});

test("Ana creates an urgent ticket with a label for Bo", async ({ open }) => {
  const { ana, bo, inbox } = await startInbox(open);
  await startProject(ana);
  const { page } = ana;
  const settings = page.getByText("Project settings");
  await settings.click();
  await ana.button("New label").click();
  await page.getByLabel("Name of the new label").fill("Bug");
  await ana.button("Add label").click();
  await expect(ana.button("Change the label Bug")).toBeVisible();
  await page.getByRole("link", { name: "Back to list" }).click();
  await expect(ana.button("Create ticket")).toBeVisible();
  await openForm(ana);
  await page.setViewportSize({ width: 360, height: 640 });
  await title(ana).fill("Paying fails");
  const more = page.locator("form summary").filter({ hasText: /^More/ });
  await more.press("Enter");
  await page.getByLabel("Assignee").selectOption("Bo");
  await page.getByLabel("Priority").selectOption("Urgent");
  await page.locator("form summary").filter({ hasText: "Labels" }).click();
  await page.getByRole("checkbox", { name: "Bug" }).check();
  await page.keyboard.press("Escape");
  await more.press("Enter");
  await expect(more).toContainText("Bo, Urgent, Bug");
  await page.reload();
  await expect(more).toContainText("Bo, Urgent, Bug");
  await expect(ana.button("Close")).toBeVisible();
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await inbox.open();
  await inbox.counts(1);
  await inbox
    .item("Ana assigned PAY-1 to you: Paying fails")
    .getByRole("link", { name: "Open ticket" })
    .click();
  await expect(bo.heading("Paying fails")).toBeVisible();
  await expect(bo.page.getByLabel("Priority")).toHaveValue("urgent");
  await expect(bo.button("Remove the label Bug")).toBeVisible();
});

test("Ana assigns an urgent ticket to Bo from a thread in another channel", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana, bo, inbox } = await startInbox(open);
  await startProject(ana);
  const { page } = ana;
  await page.getByText("Project settings").click();
  await ana.button("New label").click();
  await page.getByLabel("Name of the new label").fill("Bug");
  await ana.button("Add label").click();
  await expect(ana.button("Change the label Bug")).toBeVisible();
  await page.getByRole("link", { name: "# general" }).first().click();
  await ana.say("Cards fail");
  const thread = threadsOf(ana);
  await thread.open("Cards fail");
  await page.setViewportSize({ width: 360, height: 640 });
  const { panel } = thread;
  const create = panel.getByRole("button", { name: "Create ticket" });
  await create.press("Enter");
  const more = panel.locator("form summary").filter({ hasText: /^More/ });
  await expect(panel.getByLabel("Assignee")).toHaveCount(0);
  await more.press("Enter");
  await panel.getByLabel("Assignee").selectOption("Bo");
  await panel.getByLabel("Priority").selectOption("Urgent");
  const labels = panel.locator("summary", { hasText: "Labels" });
  await labels.press("Enter");
  await panel.getByRole("checkbox", { name: "Bug" }).check();
  await page.keyboard.press("Escape");
  await expect(labels).toBeFocused();
  await expect(create).toBeInViewport();
  await page.keyboard.press("Escape");
  await expect(create).toBeFocused();
  await expect(more).toHaveCount(0);
  await create.press("Enter");
  await expect(more).toContainText("Bo, Urgent, Bug");
  page.once("dialog", (dialog) => dialog.accept());
  await page.reload();
  await create.press("Enter");
  await expect(more).toContainText("Bo, Urgent, Bug");
  await create.press("Enter");
  await expect(
    panel.getByRole("link", { name: "PAY-1 Cards fail" }),
  ).toBeVisible();
  await inbox.open();
  await inbox.counts(1);
  await inbox
    .item("Ana assigned PAY-1 to you: Cards fail")
    .getByRole("link", { name: "Open ticket" })
    .click();
  await expect(bo.heading("Cards fail")).toBeVisible();
  await expect(bo.page.getByLabel("Priority")).toHaveValue("urgent");
  await expect(bo.button("Remove the label Bug")).toBeVisible();
});

test("Ana sees who finished her ticket until Bo reopens it", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await startProject(ana);
  await title(ana).fill("Refunds fail");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Bo");
  await inbox.open();
  await inbox.items.getByRole("link", { name: "Open ticket" }).click();
  const creator = inboxOf(ana);
  await creator.open();
  await bo.page.getByLabel("Status").selectOption("Done");
  await creator.counts(1);
  const line = creator.item("Bo finished PAY-1: Refunds fail");
  await line.getByRole("link", { name: "Open ticket" }).click();
  await expect(ana.heading("Refunds fail")).toBeVisible();
  await creator.open();
  await expect(line).toBeVisible();
  await bo.page.getByLabel("Status").selectOption("Todo");
  await creator.counts(0);
  await expect(line).toHaveCount(0);
  await expect(creator.empty).toBeVisible();
});

test("Show new keeps edits and a deleted message leaves Take back", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await mention(ana, "First");
  await inbox.open();
  await expect(inbox.item("First")).toBeVisible();
  await mention(ana, "Second");
  await expect(bo.button("Show 1 new")).toBeVisible();
  const row = (text: string) => ana.page.locator(".message", { hasText: text });
  await row("First").hover();
  await row("First").getByRole("button", { name: "Edit" }).click();
  await ana.page.getByLabel("Edit message").fill("<@channel> Revised");
  await ana.button("Save changes").click();
  await expect(inbox.item("Revised")).toBeVisible();
  await bo.button("Show 1 new").click();
  await expect(inbox.items).toHaveCount(2);
  await inbox.press("Revised", "Mark as done");
  await expect(inbox.done("Revised")).toBeVisible();
  await inbox.counts(1);
  await row("Revised").hover();
  await row("Revised").getByRole("button", { name: "Delete" }).click();
  await ana.button("Delete message").click();
  await expect(inbox.items).toHaveCount(1);
  await expect(inbox.item("Second")).toBeVisible();
  await inbox.counts(1);
});

test("giving a ticket back leaves one assignment", async ({ open }) => {
  const { ana, inbox } = await startInbox(open);
  await startProject(ana);
  await title(ana).fill("Check receipts");
  await ana.button("Create ticket").click();
  const assignee = ana.page.getByLabel("Assignee");
  await inbox.open();
  await assignee.selectOption("Bo");
  await inbox.counts(1);
  await inbox.press("Check receipts", "Mark as done");
  await inbox.counts(0);
  await expect(inbox.done("Check receipts")).toBeVisible();
  await assignee.selectOption("Nobody");
  await expect(inbox.empty).toBeVisible();
  await assignee.selectOption("Bo");
  await inbox.counts(1);
  await expect(inbox.items).toHaveCount(1);
  await inbox.press("Check receipts", "Mark as done");
  await inbox.counts(0);
});

test("taking back a thread restores one inbox row and its unread mention", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await bo.say("Which day?");
  await bo.hasSentAll();
  await ana.sees("Which day?");
  await threadsOf(ana).open("Which day?");
  await ana.saveAll(["Monday?", "<@channel> Tuesday works too"]);
  const replies = bo.page.getByRole("link", {
    name: /^New replies in a thread/,
  });
  await expect(replies).toHaveAccessibleName(/Mentions you$/);
  await inbox.counts(1);
  await inbox.open();
  await expect(inbox.items).toHaveCount(1);
  await expect(inbox.items).toContainText("2 messages, 1 mentions you");

  await inbox.press("Tuesday works too", "Mark as done");
  await inbox.counts(0);
  await expect(replies).toBeVisible();
  await expect(replies).not.toHaveAccessibleName(/Mentions you/);
  await inbox.press("Tuesday works too", "Take back");
  await inbox.counts(1);
  await expect(replies).toHaveAccessibleName(/Mentions you$/);
  await expect(inbox.items).toHaveCount(1);
  await expect(inbox.items).toContainText("2 messages, 1 mentions you");
});

test("the inbox and its Done button use the words of a formatted message", async ({
  open,
}) => {
  const { ana, bo, inbox } = await startInbox(open);
  await mention(
    ana,
    "**Check** [the plan](https://example.com/plan) with `Bo`",
  );
  await inbox.open();
  const row = inbox.item("Check the plan with Bo");
  await expect(row.getByRole("link", { name: "the plan" })).toHaveAttribute(
    "href",
    "https://example.com/plan",
  );
  await expect(
    bo.button("Mark as done, Ana: @channel Check the plan with Bo"),
  ).toBeVisible();
});
