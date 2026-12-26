import { expect, type Route } from "@playwright/test";
import { type Open, startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { threadsOf } from "./thread";
import { afterAnswer } from "./wait";

/** What someone does and sees with the people of a channel. */
function peopleOf({ page, button }: Person, channel: string) {
  const panel = page.getByRole("complementary", {
    name: `People in #${channel}`,
  });
  return {
    panel,
    opener: page.getByRole("link", { name: "Show people" }),
    person: (name: string) =>
      panel.getByRole("listitem").filter({ hasText: name }),
    async add(name: string) {
      await panel
        .getByLabel("Add someone from the workspace")
        .selectOption(name);
      await button("Add person").click();
      await expect(panel.getByText(`You added ${name}.`)).toBeVisible();
    },
    async remove(name: string) {
      await button(`Remove ${name}`).click();
      await button(`Remove ${name}`).click(); // the question
      await expect(panel.getByText(`You removed ${name}.`)).toBeVisible();
    },
  };
}

const sideLink = ({ page }: Person, channel: string) =>
  page
    .getByRole("navigation")
    .getByRole("link", { name: new RegExp(`^# ${channel}\\b`) });
const unknown = ({ heading }: Person) => heading("This channel doesn't exist");
const isGone = ({ heading }: Person) =>
  heading("You can't see this channel any more");

async function createChannel(person: Person, name: string, hidden: boolean) {
  const { page, button } = person;
  await page.getByRole("link", { name: "All channels" }).first().click();
  await button("Create channel").click();
  await page.getByLabel("Name").fill(name);
  if (hidden)
    await page
      .getByLabel("Who can see it")
      .selectOption("Only you and people who are added");
  await button("Create channel").click();
  await expect(
    person.heading(hidden ? `# ${name} Private` : `# ${name}`),
  ).toBeVisible();
}

/** Ana's private channel #plans, with Bo in it. Both have it open. */
async function startPlans(open: Open, phone = false) {
  const { ana, bo } = await startTeam(open, { phone });
  await createChannel(ana, "plans", true);
  const people = peopleOf(ana, "plans");
  await people.opener.click();
  await people.add("Bo");
  await openMenu(bo.page); // closed on a phone
  await sideLink(bo, "plans").click();
  await expect(bo.heading("# plans Private")).toBeVisible();
  return { ana, bo, people };
}

/** The server does what this request says, but its answer only comes after a call of the result. */
async function holdAnswer({ page }: Person, address: string) {
  let answer = () => {};
  const waiting = new Promise<void>((go) => {
    answer = go;
  });
  await page.route(address, async (route) => {
    const response = await route.fetch();
    await waiting;
    await route.fulfill({ response });
  });
  return () => afterAnswer(page, page.waitForResponse(address), answer);
}

test("Bo hears once about losing #plans while reading My work", async ({
  open,
}) => {
  const { ana, bo, people } = await startPlans(open);
  const { page } = bo;
  await page.getByRole("link", { name: "My work" }).click();
  await expect(bo.heading("My work")).toBeVisible();
  await people.remove("Bo");
  await expect(sideLink(bo, "plans")).toHaveCount(0);
  const box = ana.page.getByRole("textbox", { name: "Message #plans" });
  await box.fill("Only for those still in #plans");
  await box.press("Enter");
  await ana.sees("Only for those still in #plans");
  await page.reload();
  await page.getByRole("link", { name: /^Inbox 1\b/ }).click();
  const items = page.getByRole("list", { name: "Your inbox" });
  const note =
    "You were removed from #plans. Anyone in the channel can add you again.";
  await expect(items.getByText(note, { exact: true })).toBeVisible();
  await expect(items.getByRole("link")).toHaveCount(0);
  await expect(items).not.toContainText("Only for those still in #plans");
  await items.getByRole("button", { name: `Mark as done: ${note}` }).click();
  await expect(items.getByRole("button", { name: /Take back/ })).toBeVisible();
  await page.reload();
  await expect(bo.heading("Nothing waits for you")).toBeVisible();
  await expect(page.getByText(note, { exact: true })).toHaveCount(0);
});

test("only the people in a private channel see it", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await createChannel(ana, "plans", true);
  await ana.page.getByRole("textbox", { name: "Message #plans" }).fill("One");
  await ana.page.keyboard.press("Enter");
  await ana.sees("One");

  const address = new URL(ana.page.url()).pathname;
  await bo.page.goto(address);
  await expect(unknown(bo)).toBeVisible();
  await expect(isGone(bo)).toHaveCount(0);
  await expect(sideLink(bo, "plans")).toHaveCount(0);
  // It says what to do, and the same for an address that never existed.
  const said = await bo.page.getByRole("main").innerText();
  expect(said).toContain("If somebody sent you the link, ask them");
  await bo.page.goto(
    address.replace(/[^/]+$/, "00000000-0000-0000-0000-000000000000"),
  );
  await expect(unknown(bo)).toBeVisible();
  expect(await bo.page.getByRole("main").innerText()).toBe(said);
  await bo.page.goto(address);

  const people = peopleOf(ana, "plans");
  await people.opener.click();
  await expect(people.panel.getByText("1 person")).toBeVisible();
  await people.add("Bo");
  await expect(people.person("Bo")).toBeVisible();
  // Bo was the last one who could be added, so the form is gone. The keyboard has a new place.
  await expect(
    people.panel.getByRole("heading", { name: "2 people" }),
  ).toBeFocused();

  // Bo's page finds it by itself, marks it as new, and shows what was written before.
  await expect(sideLink(bo, "plans")).toContainText("Private");
  await bo.sees("One");
  await bo.sees("Ana added Bo, who can now read the earlier messages too.");

  // A removed person loses it at once, also from the side.
  await people.remove("Bo");
  await expect(isGone(bo)).toBeVisible({ timeout: 1000 });
  await expect(bo.page.getByRole("main")).toContainText(
    "Anyone in the channel can add you.",
  );
  await expect(sideLink(bo, "plans")).toHaveCount(0);
  await expect(bo.page.getByText("One", { exact: true })).toHaveCount(0);
});

test("a new private channel says that nobody else is in it, and leads to adding people", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const alone = page.getByText("Only you are in this channel.");
  const usual = page.getByText("The first one can be a question");
  await createChannel(ana, "news", false);
  await expect(usual).toBeVisible();
  await expect(alone).toHaveCount(0);

  await createChannel(ana, "plans", true);
  await expect(alone).toBeVisible();
  await expect(usual).toHaveCount(0);
  await page.getByRole("link", { name: "Add people" }).click();
  const people = peopleOf(ana, "plans");
  await people.add("Bo");
  await expect(people.person("Bo")).toBeVisible();
  await expect(alone).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Add people" })).toHaveCount(0);
});

test("whoever is alone in the workspace isn't sent to add people", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await createChannel(ana, "plans", true);
  await expect(
    ana.page.getByText("The first one can be a question"),
  ).toBeVisible();
  await expect(ana.page.getByRole("link", { name: "Add people" })).toHaveCount(
    0,
  );
});

for (const change of ["archive", "remove"]) {
  test(`Bo can copy an unfinished message after a channel change (${change})`, async ({
    open,
  }) => {
    const { ana, bo, people } = await startPlans(open);
    const text = "First line\nStill writing";
    await ana.page.getByLabel("Message #plans").fill("Private news");
    await ana.page.getByLabel("Message #plans").press("Enter");
    await bo.sees("Private news");
    const box = bo.page.getByRole("textbox", { name: "Message #plans" });
    await box.fill(text);
    if (change === "archive") {
      await ana.page.getByText("Channel settings").click();
      await ana.button("Archive channel").click();
      await ana.button("Archive channel").click();
      await expect(bo.button("Restore channel")).toBeVisible();
    } else {
      await people.remove("Bo");
      await expect(isGone(bo)).toBeVisible();
      await expect(bo.page.getByText("Private news")).toHaveCount(0);
      await expect(bo.page.getByText("plans", { exact: true })).toHaveCount(0);
      await expect(bo.page).not.toHaveTitle(/plans/);
    }
    await expect(box).toHaveCount(0);
    const draft = bo.page.getByRole("textbox", {
      name: "Your unfinished message",
    });
    await expect(draft).toBeVisible();
    await expect(draft).toHaveValue(text);
    await expect(draft).toHaveAttribute("readonly", "");
    if (change === "remove") {
      await bo.page.getByRole("link", { name: "# general" }).click();
      await expect(bo.heading("# general")).toBeVisible();
      await bo.page.goBack();
      await expect(unknown(bo)).toBeVisible();
      await expect(draft).toHaveCount(0);
    }
  });
}

test("a private channel that someone loses leaves nothing unread", async ({
  open,
}) => {
  const { ana, bo, people } = await startPlans(open);
  await bo.page.getByRole("link", { name: "# general" }).click();
  await ana.page.getByRole("textbox", { name: "Message #plans" }).fill("New");
  await ana.page.keyboard.press("Enter");
  await expect(sideLink(bo, "plans")).toHaveAccessibleName(/unread|new/i);
  await people.remove("Bo");
  await expect(sideLink(bo, "plans")).toHaveCount(0);
  await expect(bo.heading("# general")).toBeVisible(); // nothing else moves
});

test("Ana makes a channel private", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await createChannel(ana, "plans", false);
  await bo.page.getByRole("link", { name: "All channels" }).click();
  await bo.page.getByRole("link", { name: "# plans" }).click();
  await expect(bo.heading("# plans")).toBeVisible();

  const people = peopleOf(ana, "plans");
  await people.opener.click();
  const make = ana.button("Make channel private");
  await make.click();
  await expect(people.panel).toContainText("Nobody can make it public again.");
  await ana.button("Keep channel public").click();
  await expect(make).toBeFocused();
  await make.click();
  await make.click(); // the question
  await expect(ana.heading("# plans Private")).toBeVisible();
  await expect(people.panel.getByText("#plans is private now.")).toBeVisible();
  await expect(make).toHaveCount(0);
  await expect(isGone(bo)).toBeVisible();

  // Only an owner can do this, and Bo isn't one.
  await createChannel(bo, "lunch", false);
  await peopleOf(bo, "lunch").opener.click();
  await expect(bo.button("Add person")).toBeVisible();
  await expect(make).toHaveCount(0);
  await expect(bo.button("Make channel private")).toHaveCount(0);
  await expect(peopleOf(bo, "lunch").panel).toContainText(
    "Only an owner of the workspace who is in this channel can make it private. Add Ana first.",
  );
  await peopleOf(bo, "lunch").add("Ana");
  await expect(peopleOf(bo, "lunch").panel).toContainText(
    "Only an owner of the workspace who is in this channel can make it private. Ask Ana.",
  );
});

test("leaving a private channel asks first, and the last person stays", async ({
  open,
}) => {
  const { ana, bo } = await startPlans(open);
  await bo.page.getByText("Channel settings").click();
  await bo.button("Leave channel").click();
  await expect(
    bo.page.getByText("Only someone in it can add you again."),
  ).toBeVisible();
  await bo.button("Stay in channel").click();
  await expect(bo.heading("# plans Private")).toBeVisible();
  await bo.button("Leave channel").click();
  await bo.button("Leave channel").click(); // the question
  await expect(bo.heading("All channels")).toBeVisible();
  await expect(sideLink(bo, "plans")).toHaveCount(0);

  await ana.page.getByText("Channel settings").click();
  await ana.button("Leave channel").click();
  await ana.button("Leave channel").click();
  await expect(ana.page.getByRole("alert")).toBeVisible();
  await expect(ana.heading("# plans Private")).toBeVisible();
});

for (const elsewhere of [false, true]) {
  test(`a slow answer to leaving, ${elsewhere ? "elsewhere" : "still there"}`, async ({
    open,
  }) => {
    const { bo } = await startPlans(open);
    const answer = await holdAnswer(bo, "**/membership");
    await bo.page.getByText("Channel settings").click();
    await bo.button("Leave channel").click();
    await bo.button("Leave channel").click();
    await expect(isGone(bo)).toBeVisible(); // the live update was faster
    if (elsewhere)
      await bo.page.getByRole("link", { name: "# general" }).click();
    await answer();
    await expect(
      bo.heading(elsewhere ? "# general" : "All channels"),
    ).toBeVisible();
  });
}

test("late answers don't change who sees a channel", async ({ open }) => {
  const { bo, people } = await startPlans(open);
  // Bo leaves, and is there again before his page hears that he left.
  let answer = await holdAnswer(bo, "**/membership");
  await bo.page.getByText("Channel settings").click();
  await bo.button("Leave channel").click();
  await bo.button("Leave channel").click();
  await expect(sideLink(bo, "plans")).toHaveCount(0);
  await people.add("Bo");
  await expect(sideLink(bo, "plans")).toBeVisible();
  await answer();
  await expect(bo.heading("All channels")).toBeVisible();
  await expect(sideLink(bo, "plans")).toBeVisible();

  // He archives it, and is removed before his page hears that it's archived.
  await sideLink(bo, "plans").click();
  answer = await holdAnswer(bo, "**/archive");
  await bo.page.getByText("Channel settings").click();
  await bo.button("Archive channel").click();
  await bo.button("Archive channel").click();
  await expect(people.panel).toContainText("This channel is archived");
  await people.remove("Bo");
  await expect(isGone(bo)).toBeVisible();
  await answer();
  await expect(sideLink(bo, "plans")).toHaveCount(0);
  await expect(isGone(bo)).toBeVisible();
});

test("a half edit is stored no longer once Bo loses the channel", async ({
  open,
}) => {
  const { bo, people } = await startPlans(open);
  const { page } = bo;
  const box = page.getByLabel("Message #plans");
  await box.fill("The offer");
  await box.press("Enter");
  await bo.hasSentAll();
  await bo.message("The offer").hover();
  await bo
    .message("The offer")
    .getByRole("button", { name: "Edit", exact: true })
    .click();
  await page.getByLabel("Edit message").fill("The offer is 40");
  const stored = () => page.evaluate(() => JSON.stringify(sessionStorage));
  expect(await stored()).toContain("The offer is 40");
  await people.remove("Bo");
  await expect(isGone(bo)).toBeVisible();
  await expect.poll(stored).not.toContain("The offer");
});

test("trying again after a lost answer creates only one channel", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page, button } = ana;
  await page.getByRole("link", { name: "All channels" }).first().click();
  const lose = (route: Route) =>
    route.request().method() === "POST"
      ? route.fetch().then(() => route.abort())
      : route.continue();
  const who = page.getByLabel("Who can see it");
  for (const kind of ["private", "public"]) {
    await page.route("**/channels", lose);
    await page.getByRole("link", { name: "All channels" }).first().click();
    await button("Create channel").click();
    await page.getByLabel("Name").fill(`${kind}-plans`);
    await who.selectOption(kind);
    await button("Create channel").click();
    await expect(page.getByRole("alert")).toBeVisible();
    await page.unroute("**/channels");
    await button("Create channel").click();
    await expect(page).toHaveURL(/\/c\//);
    await expect(
      ana.heading(
        kind === "private" ? "# private-plans Private" : "# public-plans",
      ),
    ).toBeVisible();
    await expect(sideLink(ana, `${kind}-plans`)).toHaveCount(1);
  }
  // The same words again are a new channel, not the one from before.
  await createChannel(ana, "private-plans", true);
  await expect(sideLink(ana, "private-plans")).toHaveCount(2);
});

for (const phone of [true, false]) {
  test(`the panel of a channel with a long name, ${phone ? "narrow" : "wide"}`, async ({
    open,
  }) => {
    const { ana } = await startTeam(open);
    const name = "a".repeat(80);
    await createChannel(ana, name, true);
    await ana.page.setViewportSize({ width: phone ? 320 : 1280, height: 720 });
    const lock = ana.heading(`# ${name} Private`).locator("svg");
    expect((await lock.boundingBox())?.width).toBeGreaterThan(12);
    const { opener, panel } = peopleOf(ana, name);
    await opener.click();
    const close = panel.getByRole("button", { name: "Close" });
    await expect(close).toBeInViewport({ ratio: 1 });
    const lines = () =>
      close.evaluate((button) => {
        const range = document.createRange();
        range.selectNodeContents(button);
        return range.getClientRects().length;
      });
    // The page draws the panel again once it has the people. A button that just went has no lines.
    await expect.poll(lines, "lines of the word Close").toBe(1);
    const tooWide = await panel.evaluate(
      (place) => place.scrollWidth - place.clientWidth,
    );
    expect(tooWide, "pixels that stick out").toBeLessThanOrEqual(0);
  });
}

test("the people open and close with the keyboard, in the place of a thread", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const { opener, panel } = peopleOf(ana, "general");
  const thread = threadsOf(ana);
  await ana.say("Hello");
  await ana.sees("Hello");

  await opener.focus();
  await page.keyboard.press("Enter");
  await expect(panel.getByRole("heading", { name: "2 people" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(panel).toHaveCount(0);
  await expect(opener).toBeFocused();

  await opener.click();
  await expect(panel).toBeVisible();
  await thread.open("Hello");
  await expect(panel).toHaveCount(0);
  await opener.click();
  await expect(thread.panel).toHaveCount(0);
  await expect(panel).toBeVisible();
  await page.goBack(); // to the channel, not through everything that was open
  await expect(panel).toHaveCount(0);
  await expect(thread.panel).toHaveCount(0);
  await expect(ana.heading("# general")).toBeVisible();
});

test("on a phone the people cover the channel", async ({ open }) => {
  const { bo } = await startPlans(open, true);
  const { opener, panel, person } = peopleOf(bo, "plans");
  await opener.tap();
  await expect(person("Bo (you)")).toBeInViewport();
  await expect(bo.heading("# plans Private")).toBeHidden();
  const tooWide = await bo.page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth,
  );
  expect(tooWide, "pixels that stick out at the side").toBeLessThanOrEqual(0);
  await bo.page.goBack();
  await expect(panel).toHaveCount(0);
  await expect(bo.heading("# plans Private")).toBeVisible();
});

test("Ana learns that a name typed by hand reaches nobody", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await createChannel(ana, "secret", true);
  const says = (text: string) => ana.page.getByText(text, { exact: true });
  const box = ana.page.getByLabel("Message #secret");
  await box.pressSequentially("@Bo, can you look?");
  const before = says("Bo can't see this, so this doesn't tell them.");
  await expect(before).toBeVisible();
  await box.press("Enter");
  // Whoever types fast sees it afterwards too, until they write the next message.
  const after = says("Bo can't see this, so they weren't told.");
  await expect(after).toBeVisible();
  await expect(before).toHaveCount(0);
  await box.pressSequentially("Never mind");
  await expect(after).toHaveCount(0);
});

test("Next skips a lost channel without counting it", async ({ open }) => {
  const { ana, bo, people } = await startPlans(open);
  const general = sideLink(ana, "general");
  await general.click();
  await ana.saveAll(["<@channel> Last stop"]);
  await sideLink(ana, "plans").click();
  await ana.saveAll(["<@channel> Private stop"]);
  await general.click();
  await ana.saveAll(["<@channel> First stop"]);
  const { page } = bo;
  await page.getByRole("link", { name: /^Inbox 3/ }).click();
  const items = page.getByRole("list", { name: "Your inbox" });
  await items.getByRole("link").first().click();
  const strip = page.locator(".inbox-strip");
  await expect(strip).toContainText("Inbox, 1 of 3");
  await sideLink(ana, "plans").click();
  await people.opener.click();
  await people.remove("Bo");
  await expect(strip).toContainText("Inbox, 1 of 2");
  await strip.getByRole("button", { name: "Next" }).click();
  await expect(strip).toContainText("Inbox, 2 of 2");
  await expect(threadsOf(bo).panel).toContainText("Last stop");
  await expect(page.getByRole("main")).not.toContainText("Private stop");
});

test("nothing covers the button that closes the list of people", async ({
  open,
}) => {
  const { ana, people } = await startPlans(open);
  const close = people.panel.getByRole("button", { name: "Close" });
  await close.click({ position: { x: 5, y: 3 } }); // near its upper edge
  await expect(people.panel).toHaveCount(0);
  await expect(ana.heading("# plans Private")).toBeVisible();
});
