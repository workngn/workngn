import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { threadsOf } from "./thread";
import { openProject, startProject, title } from "./ticketing";

/** What someone does and sees when they search. */
function searchOf({ page, heading, button }: Person) {
  const field = page
    .getByRole("banner")
    .getByRole("searchbox", { name: "Search" });
  const results = page
    .getByRole("list", { name: "Messages", exact: true })
    .locator("> li");
  const tickets = page
    .getByRole("list", { name: "Tickets", exact: true })
    .locator("> li");
  return {
    field,
    tickets,
    results,
    result: (text: string) => results.filter({ hasText: text }),
    nothing: heading("Nothing found"),
    words: page.getByRole("searchbox", { name: "Words" }),
    writer: page.getByRole("combobox", { name: "Written by" }),
    where: page.getByRole("combobox", { name: "Where" }),
    lastDay: page.getByLabel("Last day"),
    go: button("Search"),
    async find(words: string) {
      await openMenu(page);
      await field.fill(words);
      await field.press("Enter");
      await expect(heading("Search")).toBeVisible();
    },
  };
}

test("a message is found and opens where it stands", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.sayAll(["The **Login** fails", "Something else"]);
  await ana.hasSentAll();
  const search = searchOf(bo);
  await search.find("log");
  await expect(search.results).toHaveCount(1);
  await expect(search.result("Ana wrote in #general")).toContainText(
    "The Login fails",
  );
  await expect(search.results.getByText("Log", { exact: true })).toBeVisible();
  await expect(search.field).toBeFocused();
  await expect(search.words).toHaveValue("log");

  await ana.message("The Login fails").hover();
  await ana
    .message("The Login fails")
    .getByRole("button", { name: "Delete" })
    .click();
  await ana.button("Delete message").click();
  await expect(search.results).toHaveCount(0);
  await search.find("some");
  await search.result("Something").getByRole("link").click();
  await expect(threadsOf(bo).panel).toContainText("Something else");

  // Going back brings the search back too.
  await bo.page.goBack();
  await expect(search.words).toHaveValue("some");
  expect(bo.page.url()).toMatch(/\/search$/); // the words aren't in the address
  await expect(search.results).toHaveCount(1);
});

test("an old reply in a long thread is in view at once", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Lunch?");
  const thread = threadsOf(ana);
  await thread.open("Lunch?");
  await thread.reply("needle");
  for (let n = 1; n <= 55; n++) await thread.reply(`Reply ${n}.`);
  await ana.hasSentAll();
  const search = searchOf(bo);
  await search.find("needle");
  await search.result("Ana replied in a thread").getByRole("link").click();
  const found = threadsOf(bo).inThread("needle");
  await expect(found).toBeInViewport();
  await expect(found).toBeFocused();
});

test("by person, place and day, and nothing hidden", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("A plan from Ana");
  await bo.say("A plan from Bo");
  await bo.hasSentAll();
  await ana.sees("A plan from Bo");
  await ana.page
    .getByRole("navigation", { name: "Channels" })
    .getByRole("link", { name: "All channels" })
    .click();
  await ana.button("Create channel").click();
  await ana.page.getByLabel("Name").fill("secret");
  await ana.page.getByLabel("Who can see it").selectOption("private");
  await ana.button("Create channel").click();
  await expect(ana.heading("# secret Private")).toBeVisible();
  const box = ana.page.getByRole("textbox", { name: "Message #secret" });
  await box.fill("A hidden plan");
  await box.press("Enter");
  await ana.hasSentAll();

  const [anas, bos] = [searchOf(ana), searchOf(bo)];
  await anas.find("plan");
  await expect(anas.results).toHaveCount(3);
  await bos.find("plan");
  await expect(bos.results).toHaveCount(2);

  await bos.writer.selectOption("Ana");
  await bos.where.selectOption("#general");
  await bos.go.click();
  await expect(bos.results).toHaveCount(1);
  await expect(bos.result("A plan from Ana")).toBeVisible();
  await expect(bos.go).toBeFocused();
  await bo.page.reload();
  await expect(bos.results).toHaveCount(1);
  await expect(bos.writer).toHaveValue(/./);

  await bos.lastDay.fill("2020-01-01");
  await bos.go.click();
  await expect(bos.nothing).toBeVisible();
  await expect(
    bo.page.getByRole("region", { name: "Results" }).getByRole("status"),
  ).toHaveText("Nothing found");
});

test("searching fits on a phone", async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await ana.say(`The needle is ${"long".repeat(20)}`);
  await ana.hasSentAll();
  const search = searchOf(bo);
  await search.find("needle");
  await expect(search.results).toHaveCount(1);
  await expect(search.words).toBeInViewport(); // the menu is closed
  const tooWide = await bo.page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth,
  );
  expect(tooWide, "pixels that stick out at the side").toBeLessThanOrEqual(0);
});

test("tickets are found by number and words, above the messages", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Old cards are a problem, see PAY-1");
  await ana.hasSentAll();
  await startProject(ana);
  await title(ana).fill("Paying fails");
  await ana.page.getByLabel("Description").fill("Only with **old** cards");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();

  const search = searchOf(bo);
  await search.find("PAY1");
  await expect(search.tickets.first()).toContainText("PAY-1 Paying fails");
  await search.find("pay-1");
  await expect(search.tickets).toHaveCount(1);
  await expect(search.tickets).toContainText("PAY-1 Paying fails");
  await expect(search.results).toHaveCount(1);
  await search.find("old card");
  await expect(search.tickets).toContainText("Only with old cards");
  await expect(search.results).toHaveCount(1);

  // Somebody changes it, and the list follows.
  await ana.page.getByLabel("Status").selectOption("In progress");
  await expect(search.tickets).toContainText("In progress");
  await search.tickets.getByRole("link").click();
  await expect(bo.heading("Paying fails")).toBeVisible();
  await bo.page.goBack();
  await expect(search.tickets).toHaveCount(1);
});

test("Bo keeps his place when Ana deletes messages in chat and search", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  async function remove(text: string) {
    const row = ana.message(text);
    await row.getByRole("button", { name: "Delete" }).press("Enter");
    await ana.button("Delete message").press("Enter");
    await expect(row).toHaveCount(0);
  }

  await ana.sayAll(["First", "Second", "Third", "Fourth"]);
  await ana.hasSentAll();
  await bo.sees("Fourth");
  await bo.writeBox.focus();
  await remove("Fourth");
  await expect(bo.message("Fourth")).toHaveCount(0);
  await expect(bo.writeBox).toBeFocused();

  await bo.message("Second").getByRole("link", { name: "Reply" }).focus();
  await remove("Second");
  await expect(bo.message("Third")).toBeFocused();
  await bo.message("Third").getByRole("button", { name: "React" }).focus();
  await remove("Third");
  await expect(bo.message("First")).toBeFocused();

  await ana.sayAll(["Plan one", "Plan two", "Plan three", "Plan four"]);
  await ana.hasSentAll();
  const search = searchOf(bo);
  await search.find("plan");
  await expect(search.results).toHaveCount(4);
  await search.words.focus();
  await remove("Plan four");
  await expect(search.results).toHaveCount(3);
  await expect(search.words).toBeFocused();

  const link = (text: string) => search.result(text).getByRole("link");
  await link("Plan two").focus();
  await remove("Plan two");
  await expect(link("Plan one")).toBeFocused();
  await remove("Plan one");
  await expect(link("Plan three")).toBeFocused();
  await remove("Plan three");
  await expect(bo.heading("Search")).toBeFocused();
});

test("search keeps list numbers and literal code", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("7) Check `<@channel>`\n9) Finish");
  await ana.hasSentAll();
  await searchOf(bo).find("Check");
  await expect(searchOf(bo).results).toContainText(
    "7) Check <@channel> 9) Finish",
  );
});

test("Back restores both groups and focuses the result that opened", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.saveAll(Array.from({ length: 53 }, (_, n) => `Parcel note ${n}.`));
  await startProject(ana);
  for (let n = 1; n <= 12; n++) {
    if (n > 1) await openProject(ana);
    await title(ana).fill(`Parcel ticket ${n}`);
    await ana.button("Create ticket").click();
    await expect(ana.heading(`Parcel ticket ${n}`)).toBeVisible();
  }

  const search = searchOf(bo);
  await search.find("Parcel");
  await bo.button("Show more tickets").click();
  await expect(search.tickets).toHaveCount(12);
  await bo.button("Show earlier").click();
  const message = search.result("Parcel note 1.").getByRole("link");
  await message.press("Enter");
  await expect(threadsOf(bo).panel).toContainText("Parcel note 1.");
  await bo.page.goBack();
  await expect(search.results).toHaveCount(53);
  await expect(search.tickets).toHaveCount(12);
  await expect(message).toBeFocused();
  await expect(message).toBeInViewport();

  const ticket = search.tickets.last().getByRole("link");
  await ticket.click();
  await expect(bo.heading("Parcel ticket 1")).toBeVisible();
  await expect(bo.page.getByRole("link", { name: "Next ticket" })).toHaveCount(
    0,
  );
  await expect(
    bo.page.getByRole("link", { name: "Previous ticket" }),
  ).toHaveCount(0);
  await bo.page.goBack();
  await expect(search.results).toHaveCount(53);
  await expect(search.tickets).toHaveCount(12);
  await expect(ticket).toBeFocused();
  await expect(ticket).toBeInViewport();

  await search.go.click();
  await expect(search.results).toHaveCount(50);
  await expect(search.tickets).toHaveCount(10);
});

test("each choice uses the words in view and Back skips the filters", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.sayAll(["Refund today", "Old invoice"]);
  await ana.hasSentAll();
  const search = searchOf(bo);
  await search.find("invoice");
  await expect(search.results).toContainText("Old invoice");
  await search.words.fill("refund");
  await search.writer.selectOption("Ana");
  await expect(search.results).toContainText("Refund today");
  await search.where.selectOption("#general");
  await search.writer.selectOption("Bo");
  await expect(
    bo.page.getByText("Only messages and tickets by Bo, in #general."),
  ).toBeVisible();
  await bo.button("Search without filters").click();
  await expect(search.results).toContainText("Refund today");
  await expect(search.words).toHaveValue("refund");
  await expect(search.where).toHaveValue("");
  await search.writer.selectOption("Bo");
  await expect(search.nothing).toBeVisible();
  await bo.button("Clear filters").click();
  await expect(search.results).toContainText("Refund today");
  await bo.page.goBack();
  await expect(search.words).toHaveValue("invoice");
  await expect(search.results).toContainText("Old invoice");
});

test("narrow and clear with the keyboard, then start fresh from the menu", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Refund today");
  await ana.hasSentAll();
  const search = searchOf(bo);
  await search.find("refund");
  await expect(search.results).toHaveCount(1);
  await search.words.press("Tab");
  await expect(search.writer).toBeFocused();
  await bo.page.keyboard.press("b");
  await expect(search.nothing).toBeVisible();
  await expect(search.writer).toBeFocused();
  await bo.button("Clear filters").press("Enter");
  await expect(search.results).toHaveCount(1);
  await expect(search.writer).toBeFocused();
  await search.writer.selectOption("Bo"); // a second "b" at once would look for "bb" in WebKit
  await expect(search.nothing).toBeVisible();
  await search.find("refund");
  await expect(search.writer).toHaveValue("");
  await expect(search.results).toHaveCount(1);
});

test("days wait for blur or Enter and a backwards range never searches", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Refund today");
  await ana.hasSentAll();
  const search = searchOf(bo);
  await search.find("refund");
  await expect(search.results).toHaveCount(1);
  const requests: string[] = [];
  bo.page.on("request", (request) => {
    if (request.url().endsWith("/search/messages"))
      requests.push(request.url());
  });
  await search.lastDay.focus();
  await search.lastDay.fill("2020-01-01");
  expect(requests).toHaveLength(0);
  await search.lastDay.blur();
  await expect(search.nothing).toBeVisible();
  const first = bo.page.getByLabel("First day", { exact: true });
  await first.fill("2020-01-02");
  await first.press("Enter");
  await expect(
    bo.page.getByText("First day must be on or before Last day."),
  ).toBeVisible();
  await expect(first).toBeFocused();
  expect(requests).toHaveLength(1);
  await first.fill("2020-01-01");
  await first.press("Enter");
  await expect(
    bo.page.getByText("Only messages and tickets on 1 January 2020."),
  ).toBeVisible();
  await expect(first).toBeFocused();
  expect(requests).toHaveLength(2);
});

test("two days typed right after each other both stay", async ({ open }) => {
  const { bo } = await startTeam(open);
  const search = searchOf(bo);
  await search.find("refund");
  await expect(search.nothing).toBeVisible();
  const first = bo.page.getByLabel("First day", { exact: true });
  // Some computers ask for the day first and others for the month, so both are the same number here.
  await search.lastDay.focus();
  await bo.page.keyboard.type("01/01/2020");
  await first.focus();
  await bo.page.keyboard.type("05/05/2020");
  await expect(first).toHaveValue("2020-05-05");
  await expect(search.lastDay).toHaveValue("2020-01-01");
  await expect(
    bo.page.getByText("First day must be on or before Last day."),
  ).toBeVisible();
});

test("a late answer cannot replace a newer choice", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Refund today");
  await ana.hasSentAll();
  const search = searchOf(bo);
  await search.find("refund");
  await expect(search.results).toHaveCount(1);
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await bo.page.route(
    "**/search/messages",
    async (route) => {
      const response = await route.fetch();
      await wait;
      await route.fulfill({ response });
    },
    { times: 1 },
  );
  const slow = bo.page.waitForRequest("**/search/messages");
  await search.writer.selectOption("Ana");
  const request = await slow;
  await expect(search.results).toHaveCount(0);
  await expect(bo.page.getByText("Searching…")).toBeVisible();
  await search.writer.selectOption("Bo");
  await expect(search.nothing).toBeVisible();
  release();
  await (await request.response())?.finished();
  await expect(search.nothing).toBeVisible();
  await expect(search.results).toHaveCount(0);
});

test("phone filters stay open and counts take focus to each group", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await ana.say("Refund today");
  await ana.hasSentAll();
  await startProject(ana);
  await title(ana).fill("Refund tomorrow");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Refund tomorrow")).toBeVisible();
  const search = searchOf(bo);
  await search.find("refund");
  await expect(search.writer).toBeHidden();
  await expect(search.go).toBeInViewport();
  await bo.page.getByText("Filters", { exact: true }).click();
  await search.writer.selectOption("Ana");
  await expect(bo.page.getByText("Filters, 1 set")).toBeVisible();
  await expect(search.writer).toBeVisible();
  await bo.button("1 message").tap();
  await expect(bo.heading("Messages")).toBeFocused();
  await expect(bo.heading("Messages")).toBeInViewport();
  await bo.button("1 ticket").press("Enter");
  await expect(bo.heading("Tickets")).toBeFocused();
  await bo.page.getByText("Filters, 1 set").click();
  await bo.button("Clear filters").press("Enter");
  await expect(search.writer).toBeFocused();
  await expect(search.writer).toHaveValue("");
});

test("all three search fields count the last emoji once", async ({ open }) => {
  const { ana } = await startTeam(open);
  const search = searchOf(ana);
  const full = `${"a".repeat(199)}🙂`;
  await search.find(`${full}x`);
  await expect(search.words).toHaveValue(full);
  await search.words.fill(`🙂${full}`);
  await expect(search.words).toHaveValue(`🙂${"a".repeat(199)}`);
  await ana.page.keyboard.press("ControlOrMeta+k");
  const jump = ana.page.getByRole("dialog", { name: "Jump to" });
  await jump.getByRole("combobox").fill(`${full}x`);
  await expect(jump.getByRole("combobox")).toHaveValue(full);
});

test("wide digits and a nonbreaking hyphen find messages and tickets", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await ana.sayAll([
    "Please check PAY-1 today.",
    "Please check PAY-２ tomorrow.",
  ]);
  await ana.hasSentAll();
  await startProject(ana);
  await title(ana).fill("Check the invoice");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Check the invoice")).toBeVisible();

  const search = searchOf(ana);
  await search.find("PAY‑１");
  await expect(search.tickets.first()).toContainText("Check the invoice");
  await expect(search.result("Please check PAY-1 today.")).toHaveCount(1);
  await expect(search.results.getByText("1", { exact: true })).toBeVisible();
  await expect(search.result("Please check PAY-２ tomorrow.")).toHaveCount(0);
  await expect(search.words).toHaveValue("PAY‑１");
  await search.find("PAY-2");
  await expect(search.result("Please check PAY-２ tomorrow.")).toHaveCount(1);
  await expect(search.results.getByText("２", { exact: true })).toBeVisible();
  await expect(search.result("Please check PAY-1 today.")).toHaveCount(0);
});

test("Search and Jump to explain signs and find quoted names and numbers", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Refund today");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Refund today")).toBeVisible();
  const search = searchOf(ana);
  await search.find("+");
  await expect(ana.heading("Enter a letter or number")).toBeVisible();
  await expect(search.nothing).toHaveCount(0);
  await search.find('"#shop"');
  await expect(
    ana.page.getByRole("list", { name: "Places", exact: true }),
  ).toContainText("shop");
  await search.find('"PAY-1"');
  await expect(search.tickets.first()).toContainText("Refund today");
  await expect(search.words).toHaveValue('"PAY-1"');

  await ana.page.keyboard.press("ControlOrMeta+k");
  const jump = ana.page.getByRole("dialog", { name: "Jump to" });
  const field = jump.getByRole("combobox");
  await field.fill("+");
  await expect(jump).toContainText("Enter a letter or number");
  await field.fill('"#shop"');
  await expect(jump.getByRole("option").first()).toContainText("shop");
  await field.fill('"PAY-1"');
  await expect(jump.getByRole("option").first()).toContainText("Refund today");
  await field.press("Enter");
  await expect(ana.heading("Refund today")).toBeVisible();
});

test("edits remove and add matches while the results stay open", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.sayAll(["First parcel", "Second shipment"]);
  await ana.hasSentAll();
  const search = searchOf(bo);
  await search.find('"parcel"');
  await expect(search.results).toContainText("First parcel");
  async function edit(before: string, after: string) {
    const row = ana.message(before);
    await row.hover();
    await row.getByRole("button", { name: "Edit" }).click();
    await ana.page.getByLabel("Edit message").fill(after);
    await ana.button("Save changes").click();
  }
  await edit("First parcel", "First shipment");
  await expect(search.nothing).toBeVisible();
  await edit("Second shipment", "Second parcel");
  await expect(search.results).toHaveCount(1);
  await search.result("Second parcel").getByRole("link").press("Enter");
  await expect(threadsOf(bo).panel).toContainText("Second parcel");
});

test("an open date filter follows the traveler", async ({
  open,
  browserName,
}) => {
  test.skip(browserName !== "chromium", "Changing zone needs a CDP session.");
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  const session = await page.context().newCDPSession(page);
  async function move(timezoneId: string) {
    await session.send("Emulation.setTimezoneOverride", { timezoneId });
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  }
  await move("Pacific/Honolulu");
  await ana.say("Pineapple");
  await ana.hasSentAll();
  const search = searchOf(bo);
  await search.find("Pineapple");
  const time = search.result("Pineapple").locator("time");
  const day = await time.evaluate((element: HTMLTimeElement) => {
    const sent = new Date(element.dateTime);
    return new Date(+sent - sent.getTimezoneOffset() * 60_000)
      .toISOString()
      .slice(0, 10);
  });
  await search.lastDay.fill(day);
  const filtered = page.waitForResponse(
    (response) =>
      response.url().endsWith("/search/messages") &&
      Boolean(response.request().postDataJSON().until),
  );
  await search.lastDay.blur();
  await filtered;
  await expect(bo.button("Clear filters")).toBeVisible();
  await expect(time).toBeVisible();

  // The same moment is a day later across the date line.
  await move("Pacific/Kiritimati");
  await expect(search.nothing).toBeVisible();
  await expect(search.lastDay).toHaveValue(day);
  await move("Pacific/Honolulu");
  await expect(time).toBeVisible();

  // A short trip on the same day moves the end of that day too.
  const untilAfter = async (timezoneId: string) => {
    const request = page.waitForRequest(/\/search\/messages$/);
    await move(timezoneId);
    return Date.parse((await request).postDataJSON().until);
  };
  const inKolkata = await untilAfter("Asia/Kolkata");
  const inKarachi = await untilAfter("Asia/Karachi");
  expect(inKarachi - inKolkata).toBe(30 * 60_000);
  await session.detach();
});

test("Back restores the third page after Show earlier twice", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.saveAll(Array.from({ length: 103 }, (_, n) => `Dispatch ${n}.`));
  const search = searchOf(bo);
  await search.find("dispatch");
  for (const count of [100, 103]) {
    await bo.button("Show earlier").press("Enter");
    await expect(search.results).toHaveCount(count);
  }
  const link = search.result("Dispatch 1.").getByRole("link");
  await link.press("Enter");
  await expect(threadsOf(bo).panel).toContainText("Dispatch 1.");
  await bo.page.goBack();
  await expect(search.results).toHaveCount(103);
  await expect(link).toBeFocused();
  await expect(link).toBeInViewport();
});

test("a deletion brings the next earlier match into the list", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.saveAll(Array.from({ length: 51 }, (_, n) => `Receipt ${n}.`));
  const search = searchOf(bo);
  await search.find("receipt");
  await expect(search.results).toHaveCount(50);
  await expect(search.result("Receipt 0.")).toHaveCount(0);
  const row = ana.message("Receipt 50.");
  await row.hover();
  await row.getByRole("button", { name: "Delete" }).click();
  await ana.button("Delete message").click();
  await expect(search.result("Receipt 50.")).toHaveCount(0);
  await expect(search.result("Receipt 0.")).toBeVisible();
  await expect(search.results).toHaveCount(50);
  await expect(bo.button("Show earlier")).toHaveCount(0);
});

test("what a person loses with a channel goes from every page of the results", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const at = `/workspaces/${/\/w\/([^/]+)/.exec(ana.page.url())?.[1]}`;
  const { members } = await ana.ask("GET", `${at}/members`);
  const bos = members.find((one: { name: string }) => one.name === "Bo").id;
  const { channels } = await ana.ask("GET", `${at}/channels`);
  const plans = await ana.ask("POST", `${at}/channels`, {
    name: "plans",
    private: true,
  });
  await ana.ask("PUT", `${at}/channels/${plans.id}/members/${bos}`);
  const startIn = (name: string, prefix: string, homeChannelId: string) =>
    ana.ask("POST", `${at}/projects`, {
      id: crypto.randomUUID(),
      name,
      prefix,
      homeChannelId,
    });
  const hidden = await startIn("Plans", "PLA", plans.id);
  const shop = await startIn("Shop", "SHO", channels[0].id);
  // The first page has only the shop. What Bo loses stands on the second one, with more of the shop below it.
  for (const [name, project, tickets, messages] of [
    ["Shop", shop, 1, 1],
    ["Plans", hidden, 2, 2],
    ["Shop", shop, 10, 50],
  ]) {
    for (let n = 0; n < tickets; n++)
      await ana.ask("POST", `${at}/projects/${project.id}/tickets`, {
        id: crypto.randomUUID(),
        title: `${name} ticket ${n}`,
      });
    for (let n = 0; n < messages; n++)
      await ana.ask(
        "POST",
        `${at}/channels/${project.homeChannelId}/messages`,
        { id: crypto.randomUUID(), text: `${name} message ${n}` },
      );
  }
  const search = searchOf(bo);
  await search.find("ticket");
  await search.words.fill("");
  await search.writer.selectOption({ label: "Ana" });
  await search.go.click();
  await expect(search.tickets).toHaveCount(10);
  await expect(search.results).toHaveCount(50);
  await bo.button("Show more tickets").click();
  await bo.button("Show earlier").click();
  await expect(search.tickets.filter({ hasText: "Plans" })).toHaveCount(2);
  await expect(search.result("Plans message")).toHaveCount(2);
  await ana.ask("DELETE", `${at}/channels/${plans.id}/members/${bos}`);
  await expect(search.tickets.filter({ hasText: "Plans" })).toHaveCount(0);
  await expect(search.result("Plans message")).toHaveCount(0);
  await expect(search.tickets.filter({ hasText: "Shop" })).toHaveCount(11);
  await expect(search.result("Shop message")).toHaveCount(51);
});

test("a writer narrows the search to content and clearing brings places back", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("A general question");
  await ana.hasSentAll();
  const search = searchOf(bo);
  const places = bo.page.getByRole("list", { name: "Places", exact: true });
  await search.find("general");
  await expect(places).toContainText("general");
  await search.writer.selectOption("Ana");
  await expect(places).toHaveCount(0);
  await expect(search.results).toContainText("A general question");
  await bo.button("Clear filters").click();
  await expect(places).toContainText("general");
  await expect(search.results).toContainText("A general question");
});
