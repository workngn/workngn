import { expect, type Page, type Route } from "@playwright/test";
import { startTeam, test } from "./journey";
import { createPerson, type Person } from "./person";
import { threadsOf } from "./thread";
import { main, openProject, startProject, title, ways } from "./ticketing";

/** The same person in a second tab, at the same address. */
async function secondTab(person: Person) {
  const page = await person.page.context().newPage();
  await page.goto(person.page.url());
  return createPerson(person.name, page);
}
const box = (person: Person) => person.page.getByLabel("Edit message");

async function edit(person: Person, message: string, text: string) {
  await person.message(message).hover();
  await person
    .message(message)
    .getByRole("button", { name: "Edit", exact: true })
    .click();
  await box(person).fill(text);
}
async function remove(person: Person, message: string) {
  await person.message(message).hover();
  await person
    .message(message)
    .getByRole("button", { name: "Delete", exact: true })
    .click();
  await person.button("Delete message").click();
}

test("Ana edits a message in two tabs, and chooses", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Lunch at 12");
  await ana.hasSentAll();
  const other = await secondTab(ana);
  await edit(ana, "Lunch at 12", "Lunch at 1");
  await edit(other, "Lunch at 12", "Lunch at 2");
  await ana.button("Save changes").click();
  await ana.sees("Lunch at 1");

  // The second tab shows both, and saves nothing until she has chosen.
  await expect(main(other)).toContainText(
    "changed this message in another tab",
  );
  await expect(other.page.locator(".meanwhile")).toContainText("Lunch at 1");
  await expect(box(other)).toHaveValue("Lunch at 2");
  await box(other).press("Enter");
  await expect(box(other)).toHaveValue("Lunch at 2");
  await bo.sees("Lunch at 1");
  await other.button("Keep mine").click();
  await expect(box(other)).toBeFocused();
  await box(other).press("Enter");
  await bo.sees("Lunch at 2");

  // The other way round. Then the box holds the new text.
  await edit(ana, "Lunch at 2", "Lunch at 3");
  await edit(other, "Lunch at 2", "Lunch at 4");
  await ana.button("Save changes").click();
  await other.button("Use the new one").click();
  await expect(box(other)).toHaveValue("Lunch at 3");
  await expect(box(other)).toBeFocused();
});

test("two saves at the same moment don't replace each other", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Lunch at 12");
  await ana.hasSentAll();
  const other = await secondTab(ana);
  await edit(ana, "Lunch at 12", "Lunch at 1");
  await edit(other, "Lunch at 12", "Lunch at 2");
  // With the keyboard, because a click would wait if the other save were faster.
  await Promise.all([box(ana).press("Enter"), box(other).press("Enter")]);
  // One is saved. The other still stands in its box, below the saved one.
  const keep = (person: Person) => person.button("Keep mine");
  await expect
    .poll(async () => (await keep(ana).count()) + (await keep(other).count()))
    .toBe(1);
  const [loser, saved, typed] = (await keep(ana).count())
    ? [ana, "Lunch at 2", "Lunch at 1"]
    : [other, "Lunch at 1", "Lunch at 2"];
  await expect(loser.page.locator(".meanwhile")).toContainText(saved);
  await expect(box(loser)).toHaveValue(typed);
  await bo.sees(saved);
});

test("what someone wrote survives the message", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.sayAll(["First", "Second", "Third"]);
  await ana.hasSentAll();
  const other = await secondTab(ana);

  await edit(other, "Second", "Second, with much more to say");
  await remove(ana, "Second");
  await bo.doesNotSee("Second");
  await expect(main(other)).toContainText("This message was deleted while");
  await expect(box(other)).toHaveValue("Second, with much more to say");
  await box(other).press("Escape"); // too easy to press by mistake
  await expect(box(other)).toBeVisible();
  await other.button("Discard my text").click();
  await expect(box(other)).toHaveCount(0);
  await expect(main(other)).not.toContainText("Message deleted");

  // Without a change there is nothing to keep.
  await edit(other, "Third", "Third");
  await remove(ana, "Third");
  await expect(box(other)).toHaveCount(0);
  await other.sees("First");

  // The same in a thread.
  const [here, there] = [threadsOf(ana), threadsOf(other)];
  await here.open("First");
  await here.reply("A reply");
  await expect(here.inThread("A reply")).toBeVisible();
  await ana.hasSentAll();
  await there.open("First");
  const reply = there.inThread("A reply");
  await reply.hover();
  await reply.getByRole("button", { name: "Edit", exact: true }).click();
  await box(other).fill("A better reply");
  await here.inThread("A reply").hover();
  await here
    .inThread("A reply")
    .getByRole("button", { name: "Delete", exact: true })
    .click();
  await ana.button("Delete message").click();
  await expect(there.panel).toContainText("This message was deleted while");
  await expect(box(other)).toHaveValue("A better reply");
});

test("Bo can copy his edit after Ana deletes the last reply", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("First");
  await bo.sees("First");
  await bo.say("Unchanged");
  await bo.hasSentAll();
  await edit(bo, "Unchanged", "Unchanged");
  await remove(ana, "Unchanged");
  await expect(box(bo)).toHaveCount(0);
  await expect(bo.message("First")).toBeFocused();
  await expect(bo.button("Copy the text")).toHaveCount(0);

  const here = threadsOf(bo);
  const there = threadsOf(ana);
  await here.open("First");
  await there.open("First");
  await here.reply("Last reply");
  await bo.hasSentAll();
  const reply = here.inThread("Last reply");
  await reply.hover();
  await reply.getByRole("button", { name: "Edit", exact: true }).click();
  const text = "A longer reply\nwith a second line";
  await box(bo).fill(text);
  await expect(there.inThread("Last reply")).toBeVisible();
  await there.inChannel("First").hover();
  await there.inChannel("First").getByText("Delete", { exact: true }).click();
  await ana.button("Delete message").click();
  await remove(ana, "Last reply");
  await expect(here.panel).toContainText("This message was deleted while");
  await expect(box(bo)).toHaveValue(text);
  await expect(box(bo)).toBeFocused();
  await bo.page.evaluate(() => {
    Object.defineProperty(navigator, "clipboard", {
      value: {
        writeText: (value: string) => {
          document.body.dataset.copied = value;
        },
      },
    });
  });
  await bo.button("Copy the text").click();
  await expect(bo.page.locator("body")).toHaveAttribute("data-copied", text);
  await bo.button("Discard my text").click();
  await expect(here.panel.getByText("This message was deleted.")).toBeFocused();
});

test("two people change a ticket's title", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await expect(bo.heading("Paying fails")).toBeVisible();
  for (const person of [ana, bo])
    await person.button("Edit title and description").click();
  await title(bo).fill("Paying is slow");
  await title(ana).fill("Paying is broken");
  await ana.button("Save changes").click();
  await expect(bo.page.locator(".meanwhile")).toContainText("Paying is broken");
  await expect(bo.page.getByLabel("Your title")).toHaveValue("Paying is slow");
  await bo.page.getByLabel("Your title").press("Enter"); // he must choose first
  await expect(ana.heading("Paying is broken")).toBeVisible();
  await bo.button("Keep mine").click();
  await bo.button("Save changes").click();
  await expect(ana.heading("Paying is slow")).toBeVisible();
});

test("two people change a project, and a late answer brings nothing back", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await openProject(bo);
  const form = (person: Person) =>
    person.page.locator("form", { hasText: "Name and prefix" });
  for (const { page } of [ana, bo])
    await page.getByText("Project settings").click();
  const name = (person: Person) =>
    form(person).getByRole("textbox", { name: /name/i });
  await name(bo).fill("Shop");
  await name(ana).fill("Payments");
  await ana.button("Save changes").click();
  await expect(form(bo).locator(".meanwhile")).toContainText("Payments");
  await expect(name(bo)).toHaveValue("Shop");
  await bo.button("Use the new one").click();
  await expect(name(bo)).toHaveValue("Payments");

  // Ana's answer arrives after Bo has changed the name again.
  const letGo = await holdAnswer(ana.page, /\/projects\/[^/]+$/);
  await name(ana).fill("Cash desk");
  await ana.button("Save changes").click();
  await expect(bo.heading("Cash desk")).toBeVisible();
  await name(bo).fill("Till");
  await bo.button("Save changes").click();
  const inMenu = ways(ana, "Projects");
  await expect(inMenu.getByRole("link", { name: "PAY Till" })).toBeVisible();
  letGo();
  await expect(
    ana.page.getByText(
      "You saved Cash desk (PAY). The project is now Till (PAY).",
    ),
  ).toBeVisible();
  await expect(ana.page.getByText("The changes are saved.")).toHaveCount(0);
  await expect(ana.heading("Till")).toBeVisible();
  await expect(inMenu.getByRole("link", { name: "PAY Till" })).toBeVisible();
});

test("a new channel name stays while someone else renames it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await bo.page.getByRole("link", { name: "All channels" }).click();
  await main(bo).getByRole("link", { name: "# shop" }).click();
  await bo.button("Join channel").click();
  await ways(ana, "Channels").getByRole("link", { name: "# shop" }).click();
  for (const person of [ana, bo]) {
    await expect(person.heading("# shop")).toBeVisible();
    await person.page.getByText("Channel settings").click();
  }
  const name = (person: Person) =>
    person.page.locator(".name-form").getByRole("textbox");
  await name(bo).fill("store");
  await name(ana).fill("market");
  await ana.button("Rename").click();
  await expect(bo.heading("# market")).toBeVisible();
  await expect(name(bo)).toHaveValue("store");
  await expect(bo.page.locator(".meanwhile")).toContainText("market");
  await bo.button("Keep mine").click();
  await expect(name(bo)).toBeFocused();
  await bo.button("Rename").click();
  await expect(ana.heading("# store")).toBeVisible();
  await expect(name(ana)).toHaveValue("store"); // she typed nothing since
});

test("the workspace gets two new names", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const other = await secondTab(ana);
  const name = (person: Person) =>
    person.page.locator(".name-form").getByRole("textbox");
  for (const { page } of [ana, other])
    await page.getByRole("link", { name: "Workspace settings" }).click();
  await name(other).fill("Acme Shop");
  await name(ana).fill("Acme Ltd");
  await ana.button("Rename workspace").click();
  await expect(other.page.locator(".meanwhile")).toContainText("Acme Ltd");
  await expect(name(other)).toHaveValue("Acme Shop");
  await other.button("Keep mine").click();
  await other.button("Rename workspace").click();
  await expect(name(ana)).toHaveValue("Acme Shop");
  await expect(
    bo.page.getByRole("combobox", { name: "Workspace", exact: true }),
  ).toContainText("Acme Shop");
});

/** Holds back the first answer to a change, after the server has saved it. */
async function holdAnswer(page: Page, url: RegExp) {
  let letGo = () => {};
  const free = new Promise<void>((done) => {
    letGo = done;
  });
  await page.route(url, async (route: Route) => {
    if (route.request().method() !== "PATCH") return route.fallback();
    const response = await route.fetch();
    await free;
    await route.fulfill({ response });
  });
  return letGo;
}

test("an edit in a thread survives a reload and ends on Cancel or Discard", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("First");
  await bo.sees("First");
  const here = threadsOf(bo);
  await here.open("First");
  await here.reply("Answer");
  await bo.hasSentAll();
  const reply = here.inThread("Answer");
  await reply.hover();
  await reply.getByRole("button", { name: "Edit", exact: true }).click();
  await box(bo).fill("Better answer");
  await bo.page.reload();
  await expect(box(bo)).toHaveValue("Better answer");
  await box(bo).press("Escape");
  await expect(bo.button("Keep editing")).toBeFocused();
  await bo.button("Keep editing").press("Escape");
  await expect(box(bo)).toBeFocused();
  await expect(box(bo)).toHaveValue("Better answer");
  await here.panel.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(bo.button("Keep editing")).toBeFocused();
  await bo.button("Discard changes").press("Enter");
  await expect(box(bo)).toHaveCount(0);
  await expect(reply).toBeVisible();
  await bo.page.reload();
  await expect(reply).toBeVisible();
  await expect(box(bo)).toHaveCount(0);
  await reply.hover();
  await reply.getByRole("button", { name: "Edit", exact: true }).click();
  await box(bo).fill("Another answer");
  await bo.button("Close").click();
  const there = threadsOf(ana);
  await there.open("First");
  await expect(there.inThread("Answer")).toBeVisible();
  await remove(ana, "Answer");
  await expect(there.inThread("Answer")).toHaveCount(0);
  await ana.button("Close").click();
  await remove(ana, "First");
  await here.channel
    .getByRole("link", { name: "You didn't finish an edit" })
    .click();
  await expect(box(bo)).toHaveValue("Another answer");
  await bo.button("Discard my text").click();
  await bo.page.reload();
  await expect(here.panel.getByRole("alert")).toBeVisible();
  await expect(box(bo)).toHaveCount(0);
});

test("returning checks the saved version even beyond the newest messages", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await ana.say("Before");
  await ana.hasSentAll();
  const other = await secondTab(ana);
  await edit(ana, "Before", "My change");
  await ana.page.getByRole("link", { name: "Members" }).click();
  await edit(other, "Before", "Other change");
  await other.button("Save changes").click();
  await other.sees("Other change");
  await other.sayAll(Array.from({ length: 51 }, (_, i) => `Later ${i}`));
  await other.hasSentAll();
  await ana.page.goBack();
  await expect(box(ana)).toHaveValue("My change");
  await expect(ana.page.locator(".meanwhile")).toContainText("Other change");
  await ana.button("Use the new one").click();
  await expect(box(ana)).toHaveValue("Other change");
  await ana.page.reload();
  await expect(ana.message("Later 50")).toBeVisible();
  await expect(box(ana)).toHaveCount(0);
});

test("a deleted edit above a link doesn't take its focus", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await bo.say("Changing");
  await ana.sees("Changing");
  await ana.say("Target");
  await bo.sees("Target");
  const target = bo.message("Target");
  const id = await target.getAttribute("data-message-id");
  await edit(bo, "Changing", "Still writing");
  await remove(ana, "Changing");
  await expect(box(bo)).toHaveValue("Still writing");
  await bo.page.goto(`${bo.page.url()}?message=${id}`);
  await expect(box(bo)).toHaveValue("Still writing");
  await expect(target).toBeFocused();
});

test("a reply survives deletion of its starter while Bo edits it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("A question");
  await bo.sees("A question");
  const thread = threadsOf(bo);
  await thread.open("A question");
  await thread.reply("Early answer", true);
  await bo.hasSentAll();
  await ana.sees("Early answer");
  const reply = thread.inThread("Early answer");
  await reply.hover();
  await reply.getByRole("button", { name: "Edit", exact: true }).click();
  await box(bo).fill("Final answer");
  await remove(ana, "A question");
  await expect(thread.panel.getByText("Message deleted")).toBeVisible();
  await expect(box(bo)).toHaveValue("Final answer");
  await expect(box(bo)).toBeFocused();
  await box(bo).press("Enter");
  await ana.sees("Final answer");
  await expect(thread.inChannel("Final answer")).toHaveCount(1);
  const edited = thread.inThread("Final answer");
  await expect(edited).toHaveCount(1);
  await edited.hover();
  await edited.getByRole("button", { name: "Delete", exact: true }).click();
  await bo.button("Delete message").click();
  await expect(edited).toHaveCount(0);
  await expect(thread.inChannel("Final answer")).toHaveCount(0);
  await ana.doesNotSee("Final answer");
});

test("seeing a deleted edit does not read the message below it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await bo.say("Keep this edit");
  await ana.sees("Keep this edit");
  await edit(bo, "Keep this edit", "Still writing");
  await remove(ana, "Keep this edit");
  await expect(main(bo)).toContainText("This message was deleted while");
  await bo.page.evaluate(() => {
    document.hasFocus = () => false;
  });
  await ana.say(`${"Long answer\n".repeat(80)}Last line`);
  const end = bo.page.getByText(/Last line/).last();
  await expect(end).toBeVisible();
  const newLink = bo.page.getByRole("link", { name: "# general New" });
  await expect(newLink).toBeVisible();
  await bo.page.evaluate(() => {
    scrollTo(0, 0);
    document.hasFocus = () => true;
    window.dispatchEvent(new Event("focus"));
  });
  await expect(box(bo)).toBeInViewport();
  await expect(bo.button("Go to new messages")).toHaveCount(0);
  await expect(newLink).toBeVisible();
  await bo.page.evaluate(() => scrollTo(0, document.body.scrollHeight));
  await expect(newLink).toHaveCount(0);
});
