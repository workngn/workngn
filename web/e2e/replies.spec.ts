import { expect, type Page } from "@playwright/test";
import { numbered } from "./conversation";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { refuse } from "./refusal";
import { threadsOf } from "./thread";
import { afterMessage } from "./wait";

// What someone writes in a thread is never lost, and an open thread shows what the server knows.

const close = (person: Person) => person.button("Close").click();
async function deleteMessage(person: Person, text: string) {
  await person.message(text).last().hover();
  await person.message(text).last().getByText("Delete").click();
  await person.button("Delete message").click();
}
/** Refuses replies, as if the connection was gone for a moment. Reading still works. */
const refuseReplies = (page: Page) =>
  page.route("**/replies", (route) =>
    route.request().method() === "POST" ? refuse(route) : route.continue(),
  );

test("replies that Bo couldn't send, or didn't finish, never vanish", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const bos = threadsOf(bo);
  await ana.sayAll(["One", "Two", "Three"]);
  await bo.sees("Three");
  await refuseReplies(bo.page);

  await bos.open("One");
  await bos.reply("Lost?");
  await expect(bo.button("Try again")).toBeVisible();
  await bos.open("Two");
  await bos.box.fill("Half a rep");
  await close(bo);
  const unsent = bos.channel.getByRole("link", {
    name: "Your reply wasn't sent",
  });
  const unfinished = bos.channel.getByRole("link", {
    name: "You didn't finish a reply",
  });
  await expect(unsent).toHaveCount(1); // at its message
  await expect(unfinished).toHaveCount(0); // the message leads to it

  await deleteMessage(ana, "One");
  await deleteMessage(ana, "Two");
  await bo.doesNotSee("Two");
  await expect(unsent).toBeInViewport({ ratio: 1 });
  await expect(unfinished).toBeInViewport({ ratio: 1 });
  await expect(bos.channel.getByText("Half a rep")).toBeVisible();

  // Both threads still open, although the server doesn't know them any more.
  await unfinished.click();
  await expect(bos.panel.getByRole("alert")).toHaveText(
    "This message doesn't exist, or it was deleted.",
  );
  await expect(bos.box).toHaveValue("Half a rep");
  await expect(unfinished).toHaveCount(0); // it is open now
  await bos.box.fill("");
  await unsent.click();
  await expect(bos.panel.getByText("Lost?")).toBeVisible();
  await bo.button("Discard").click();
  await bo.button("Discard message").click();
  await close(bo);
  await expect(bos.panel).toHaveCount(0);
  await expect(unsent).toHaveCount(0);
  await expect(unfinished).toHaveCount(0);
});

for (const end of ["archived", "left"] as const) {
  test(`a draft can be read and removed when its message is deleted and the channel is ${end}`, async ({
    open,
  }) => {
    const { ana, bo } = await startTeam(open);
    await ana.page.getByRole("link", { name: "All channels" }).click();
    await ana.button("Create channel").click();
    await ana.page.getByLabel("Name").fill("app");
    await ana.button("Create channel").click();
    await expect(ana.heading("# app")).toBeVisible();
    const write = (person: Person) =>
      person.page.getByRole("textbox", { name: "Message #app" });
    await write(ana).fill("Lunch?");
    await write(ana).press("Enter");
    await bo.page.goto(ana.page.url());
    await bo.button("Join channel").click();
    const panel = bo.page.getByRole("complementary");
    await bo.message("Lunch?").hover();
    await bo
      .message("Lunch?")
      .getByRole("link", { name: "Reply", exact: true })
      .click();
    const middle = numbered(bo, 1, 60).join("\n"); // more than the screen shows
    const text = `First line\n**second** line\n\n${middle}`;
    await panel.getByRole("textbox", { name: "Reply" }).fill(text);
    await close(bo);

    await deleteMessage(ana, "Lunch?");
    const actor = end === "archived" ? ana : bo;
    await actor.page.getByText("Channel settings").click();
    await actor
      .button(end === "archived" ? "Archive channel" : "Leave channel")
      .click();
    if (end === "archived") await actor.button("Archive channel").click();
    const notice = bo.page.getByRole("link", {
      name: "You didn't finish a reply",
    });
    await expect(
      bo.page
        .locator(".channel")
        .getByText(
          end === "archived" ? "This channel is archived" : "Join this channel",
        ),
    ).toBeVisible();
    await notice.click();
    const draft = panel.getByRole("textbox", { name: "Your unfinished reply" });
    await expect(draft).toHaveValue(text);
    await expect(draft).toHaveAttribute("readonly", "");
    // All of it is there, without scrolling inside the box.
    expect(
      await draft.evaluate((box) => box.scrollHeight - box.clientHeight),
    ).toBeLessThanOrEqual(1);

    // It is still there after closing without a decision.
    await close(bo);
    await notice.click();
    await panel.getByRole("button", { name: "Discard reply" }).press("Enter");
    await expect(draft).toHaveCount(0);
    expect(
      await panel.evaluate((box) => box.contains(document.activeElement)),
    ).toBe(true);
    await close(bo);
    await expect(notice).toHaveCount(0);
  });
}

test("a reply to a message further up stays in sight too", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const bos = threadsOf(bo);
  await ana.say("Old question");
  await bo.sees("Old question");
  await refuseReplies(bo.page);
  await bos.open("Old question");
  await bos.reply("Lost?");
  await expect(bo.button("Try again")).toBeVisible();
  await close(bo);
  await bo.page.unroute("**/replies");

  // When Bo opens the channel again, it has only the newest 50.
  await ana.sayAll(numbered(ana, 1, 51));
  await ana.hasSentAll();
  await bo.sees("Ana 51");
  await reloadList(bo);
  await bo.doesNotSee("Old question");
  await bos.channel
    .getByRole("link", { name: "Your reply wasn't sent" })
    .click();
  await bo.button("Try again").click();
  await expect(bos.inThread("Lost?")).toContainText("Edit"); // it is saved
});

/** Opens the channel afresh, without losing what the page keeps. */
async function reloadList({ page }: Person) {
  await page.getByRole("link", { name: "Members" }).click();
  await expect(page.getByRole("heading", { name: "Members" })).toBeVisible();
  await page.getByRole("link", { name: "# general" }).click();
}

test("a draft opens as Ana left it", async ({ open }) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const threads = threadsOf(ana);
  const also = threads.panel.getByRole("checkbox");
  await ana.say("Lunch?");
  await threads.open("Lunch?");
  await threads.box.fill("hello");
  await also.check();
  await close(ana);
  await threads.open("Lunch?");
  await expect(also).toBeChecked();
  await ana.page.keyboard.type(" world");
  await expect(threads.box).toHaveValue("hello world");

  // The box stays when the thread can't be loaded, because there is something in it.
  await ana.page.route("**/replies", refuse);
  await close(ana);
  const reply = threads
    .inChannel("Lunch?")
    .getByRole("link", { name: "Reply", exact: true });
  await reply.click();
  await expect(threads.panel.getByRole("alert")).toBeVisible();
  await ana.page.keyboard.type("!");
  await expect(threads.box).toHaveValue("hello world!");
  await ana.page.unroute("**/replies");
  await expect(threads.panel.getByRole("alert")).toHaveCount(0);

  await threads.box.press("Enter");
  await expect(threads.inChannel("hello world!")).toHaveCount(1);
  await close(ana);
  await threads.open("Lunch?");
  await expect(also).not.toBeChecked();
  await expect(threads.box).toHaveValue("");

  // An empty box goes away until the thread is there. What Ana types before that stays.
  await close(ana);
  let fail = () => {};
  const typed = new Promise<void>((done) => {
    fail = done;
  });
  await ana.page.route("**/replies", async (route) => {
    await typed;
    await refuse(route);
  });
  await reply.click();
  await expect(threads.box).toBeFocused();
  await ana.page.keyboard.type("See");
  fail();
  await expect(threads.panel.getByRole("alert")).toBeFocused();
  await ana.page.unroute("**/replies");
  await expect(threads.box).toBeFocused();
  await ana.page.keyboard.type(" you");
  await expect(threads.box).toHaveValue("See you");
});

test("Close closes the thread and nothing more", async ({ open }) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const { page } = ana;
  const threads = threadsOf(ana);
  await ana.say("Lunch?");
  await reloadList(ana);
  const channel = page.url();
  const visits = await page.evaluateHandle(() => {
    const urls: string[] = [];
    window.addEventListener("popstate", () => urls.push(location.href));
    return urls;
  });
  for (let round = 0; round < 2; round++) {
    await threads.open("Lunch?");
    await ana.button("Close").evaluate((button: HTMLButtonElement) => {
      button.click();
      button.click();
    });
    await expect(threads.panel).toHaveCount(0);
    await expect(page).toHaveURL(channel);
  }
  // The same thread again with the browser's own button, which keeps its place in the history.
  await page.goForward();
  await expect(threads.panel).toBeVisible();
  expect(await visits.jsonValue()).toEqual([channel, channel, page.url()]);
  await close(ana);
  await expect(threads.panel).toHaveCount(0);
  // Closing went back. So one more step leaves the channel, instead of opening the thread.
  await page.goBack();
  await expect(ana.heading("Members")).toBeVisible();
});

test("the button knows whether Ana follows, as the server decides it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const anas = threadsOf(ana);
  const bos = threadsOf(bo);
  await ana.sayAll(["Lunch?", "Coffee?"]);
  await bo.sees("Coffee?");
  await anas.open("Lunch?");
  await bos.open("Lunch?");
  await expect(ana.button("Follow thread")).toBeVisible();
  await bos.reply("At 12");
  // The author follows from the first reply on, until she stops.
  await ana.button("Stop following").click();
  await expect(ana.button("Follow thread")).toBeVisible();
  await deleteMessage(bo, "At 12");
  await expect(anas.inThread("At 12")).toHaveCount(0);
  // The first reply after a deletion makes the page ask who follows again.
  const following = ana.page.waitForResponse("**/replies");
  await bos.reply("At 1");
  await expect(anas.inThread("At 1")).toBeVisible();
  await (await following).finished();
  await afterMessage(bo, ana, "Still at 1", "thread");
  await expect(ana.button("Follow thread")).toBeVisible();
  await ana.page.reload();
  await expect(ana.button("Follow thread")).toBeVisible();
});

test("an open thread stays still for a reader, and follows for others", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const anas = threadsOf(ana);
  const bos = threadsOf(bo);
  await ana.say("Lunch?");
  await bo.sees("Lunch?");
  await anas.open("Lunch?");
  await bos.open("Lunch?");
  await ana.saveAll(numbered(ana, 1, 45));
  await expect(bos.inThread("Ana 45")).toBeInViewport({ ratio: 1 });

  await bos.inThread("Ana 15").scrollIntoViewIfNeeded();
  // The page hears about scrolling only when it draws again.
  const place = await bos.body.evaluate(async (box) => {
    for (let frame = 0; frame < 2; frame++)
      await new Promise((drawn) => requestAnimationFrame(drawn));
    return box.scrollTop;
  });
  expect(place).toBeGreaterThan(0);
  await anas.reply("Ana 46");
  await expect(bos.inThread("Ana 46")).toHaveCount(1);
  await expect(bos.inThread("Ana 46")).not.toBeInViewport();
  expect(await bos.body.evaluate((box) => box.scrollTop)).toBe(place);
  await bos.reply("Bo 1"); // whoever writes sees their own words
  await expect(bos.inThread("Bo 1")).toBeInViewport({ ratio: 1 });
});

test("a thread loads again when the server can't say what was missed", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const anas = threadsOf(ana);
  const bos = threadsOf(bo);
  await ana.say("Lunch?");
  await bo.sees("Lunch?");
  let silent = false;
  let tell = (_: string) => {};
  await bo.page.routeWebSocket(/\/live/, (socket) => {
    const server = socket.connectToServer();
    server.onMessage((text) => {
      if (!silent) socket.send(text);
    });
    tell = (text) => socket.send(text);
  });
  await bo.page.reload();
  await bos.open("Lunch?");
  await anas.open("Lunch?");
  await anas.reply("Ana 1");
  await expect(bos.inThread("Ana 1")).toBeVisible();
  silent = true;
  await anas.reply("Ana 2");
  await expect(anas.inThread("Ana 2")).toContainText("Edit");
  await expect(bos.inThread("Ana 2")).toHaveCount(0);
  tell(JSON.stringify({ kind: "ready", number: 1_000_000, reload: true }));
  await expect(bos.inThread("Ana 2")).toBeVisible();
});

test("changes that come while older replies load aren't lost", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const anas = threadsOf(ana);
  const bos = threadsOf(bo);
  await ana.say("Lunch?");
  await bo.sees("Lunch?");
  await anas.open("Lunch?");
  for (const text of numbered(ana, 1, 53)) await anas.reply(text);
  await ana.hasSentAll();
  await bos.open("Lunch?");
  await expect(bos.inThread("Ana 53")).toBeVisible();
  await expect(bos.inThread("Ana 2")).toHaveCount(0);

  // The answer is ready, but arrives only after Ana's changes.
  let arrive = () => {};
  const changed = new Promise<void>((done) => {
    arrive = done;
  });
  let ready = () => {};
  const answered = new Promise<void>((done) => {
    ready = done;
  });
  await bo.page.route("**/replies?before=*", async (route) => {
    const response = await route.fetch();
    ready();
    await changed;
    await route.fulfill({ response });
  });
  await bo.button("Show earlier replies").click();
  await answered;
  await deleteMessage(ana, "Ana 2");
  await expect(anas.inThread("Ana 2")).toHaveCount(0);
  await anas.reply("Bye"); // whoever sees this has heard everything before it
  await expect(bos.inThread("Bye")).toHaveCount(1);
  arrive();
  await expect(bos.inThread("Ana 1")).toHaveCount(1);
  await expect(bos.inThread("Ana 2")).toHaveCount(0);
});

test("a reply that was deleted while the thread was closed doesn't come back", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const bos = threadsOf(bo);
  await ana.say("Lunch?");
  await bo.sees("Lunch?");
  await bos.open("Lunch?");
  await bos.reply("At 12");
  await expect(bos.inThread("At 12")).toContainText("Edit");

  // Bo closes the thread before his next reply is saved.
  let go = () => {};
  const closed = new Promise<void>((done) => {
    go = done;
  });
  await bo.page.route("**/replies", async (route) => {
    if (route.request().method() === "POST") await closed;
    await route.continue();
  });
  await bos.reply("Or at 1");
  await expect(bo.page.getByText("Sending…")).toBeVisible();
  await close(bo);
  go();
  await expect(bos.inChannel("Lunch?")).toContainText("2 replies");
  const anas = threadsOf(ana);
  await anas.open("Lunch?");
  await deleteMessage(ana, "Or at 1");
  await expect(bos.inChannel("Lunch?")).toContainText("1 reply");
  await bos.open("Lunch?");
  await expect(bos.inThread("At 12")).toBeVisible();
  await expect(bos.inThread("Or at 1")).toHaveCount(0);
  await afterMessage(ana, bo, "See you then", "thread");
  await expect(bos.inThread("Or at 1")).toHaveCount(0);
});
