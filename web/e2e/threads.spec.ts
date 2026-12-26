import { expect } from "@playwright/test";
import { numbered, problems } from "./conversation";
import { startTeam, test } from "./journey";
import { openMore } from "./more";
import { refuse } from "./refusal";
import { threadsOf } from "./thread";
import { afterPaint } from "./wait";

const numberedText = /^(Ana|Bo) \d+$/;

test("Ana and Bo talk in a thread while Bo loses the connection", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  const anas = threadsOf(ana);
  const bos = threadsOf(bo);
  await ana.say("Lunch?");
  await bo.sees("Lunch?");
  await anas.open("Lunch?");
  await bos.open("Lunch?");
  // A thread that never loaded has no box to write in once the connection is lost.
  await expect(bos.inThread("Lunch?")).toBeVisible();

  // With these, the thread has more replies than the page loads at once.
  const older = Array.from({ length: 12 }, (_, i) => `Before ${i + 1}`);
  await ana.saveAll(older);
  await expect(bos.inThread("Before 12")).toHaveCount(1);

  // Each time, both write 5 replies. Bo misses the end of Ana's, and has to send some again.
  // The last ones of each go to the channel too.
  const losses = 4;
  const last = losses * 5;
  for (let loss = 0; loss < losses; loss++) {
    const from = loss * 5 + 1;
    const [anasReplies, bosReplies] = [ana, bo].map((person) =>
      numbered(person, from, from + 4),
    ) as [string[], string[]];
    // Every second time, a reply is saved but Bo doesn't hear so.
    const when = loss % 2 ? "before an answer" : "now";
    async function bosPart() {
      for (const text of bosReplies.slice(0, 2)) await bos.reply(text);
      const lost = bo.loseConnection(when, loss % 4 !== 3);
      for (const text of bosReplies.slice(2, 4)) await bos.reply(text);
      await bos.reply(`Bo ${from + 4}`, true);
      await lost;
    }
    async function anasPart() {
      for (const text of anasReplies.slice(0, 3)) await anas.reply(text);
    }
    await Promise.all([bosPart(), anasPart()]);
    await anas.reply(`Ana ${from + 3}`);
    await anas.reply(`Ana ${from + 4}`, true);
    await ana.hasSentAll();
    await expect(bos.inThread(`Ana ${from + 4}`)).toHaveCount(0);
    await bo.getConnectionBack();
    await bo.sendAgain();
    await expect(bos.inThread(`Ana ${from + 4}`)).toHaveCount(1);
  }

  // Changes arrive in order. So whoever sees the other's last words has got everything before.
  await anas.reply("Bye from Ana");
  await expect(bos.inThread("Bye from Ana")).toBeVisible();
  await bos.reply("Bye from Bo");
  await expect(anas.inThread("Bye from Bo")).toBeVisible();
  const count = `${older.length + 2 * last + 2} replies, last`;

  const written = [...numbered(ana, 1, last), ...numbered(bo, 1, last)];
  const inChannelToo = written.filter(
    (text) => Number(text.split(" ")[1]) % 5 === 0,
  );
  const inThread = (threads: typeof anas) =>
    threads.panel.getByText(numberedText).allTextContents();
  const inChannel = (threads: typeof anas) =>
    threads.channel.getByText(numberedText).allTextContents();
  for (const threads of [anas, bos]) {
    await expect(threads.inChannel("Lunch?")).toContainText(count);
    expect(problems(await inThread(threads), written)).toEqual([]);
    expect((await inChannel(threads)).sort()).toEqual(inChannelToo.sort());
  }
  const order = await inThread(anas);
  expect(await inThread(bos), "Bo has the same order as Ana").toEqual(order);
  const channelOrder = await inChannel(anas);
  expect(await inChannel(bos)).toEqual(channelOrder);

  // Some replies came so fast that Bo never had them in view. Those are still new for him.
  const { panel } = bos;
  const markAsRead = panel.getByRole("button", { name: "Mark thread as read" });
  if (await markAsRead.count()) await markAsRead.click();
  await expect(markAsRead).toHaveCount(0);

  // The address opens the same thread again, with the newest replies first.
  await bo.page.reload();
  await expect(bos.inThread("Bye from Bo")).toBeInViewport();
  await bos.standsStill();
  const lines = panel.getByRole("listitem");
  const before = await lines.count();
  const top = panel.getByText(numberedText).first();
  const text = (await top.textContent()) ?? "";
  await bos.body.evaluate((box) => box.scrollTo(0, 0));
  const place = (await top.boundingBox())?.y ?? 0;
  await panel.getByRole("button", { name: "Show earlier replies" }).click();
  await expect(lines).not.toHaveCount(before);
  const now = await bos
    .inThread(text)
    .getByText(text, { exact: true })
    .boundingBox();
  expect(Math.abs((now?.y ?? 0) - place), "pixels it moved").toBeLessThan(3);
  expect(await inThread(bos), "the server saved the same").toEqual(order);
  expect(await inChannel(bos)).toEqual(channelOrder);
});

test("a deleted message keeps its thread, also for someone who was away", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  const anas = threadsOf(ana);
  const bos = threadsOf(bo);
  async function askAndDelete(question: string) {
    await anas.open(question);
    await anas.reply(`Answer to ${question}`);
    await expect(anas.inThread(`Answer to ${question}`)).toBeVisible();
    await anas.inChannel(question).hover();
    await anas.inChannel(question).getByText("Delete", { exact: true }).click();
    await ana.button("Delete message").click();
  }
  const gone = bos.channel.getByText("Message deleted");

  await ana.say("One");
  await bo.sees("One");
  await askAndDelete("One");
  await expect(gone).toHaveCount(1);

  // Bo hears about this one only when it's deleted already.
  await bo.loseConnection("now", true);
  await ana.say("Two");
  await askAndDelete("Two");
  await expect(anas.channel.getByText("Message deleted")).toHaveCount(2);
  await bo.getConnectionBack();
  await expect(gone).toHaveCount(2);
  await expect(bo.page.getByText("Two", { exact: true })).toHaveCount(0);

  // The last reply takes the deleted message with it.
  await bos.channel
    .getByRole("link", { name: /1 reply/ })
    .last()
    .click();
  await expect(bos.panel.getByText("Message deleted")).toBeVisible();
  await bos.box.fill("Too late");
  await anas.inThread("Answer to Two").hover();
  await anas.inThread("Answer to Two").getByText("Delete").click();
  await ana.button("Delete message").click();
  await expect(gone).toHaveCount(1);
  // What Bo wrote stays until he throws it away, although the server refuses it.
  await expect(bos.inThread("Answer to Two")).toHaveCount(0);
  await expect(bos.box).toHaveValue("Too late");
  await bos.box.press("Enter");
  await expect(bos.inThread("Too late")).toContainText("Not sent.");
  await bo.button("Discard").click();
  await bo.button("Discard message").click();
  await expect(bos.panel.getByText("This message was deleted.")).toBeVisible();
});

test("Ana uses threads with the keyboard, and her channel stays still", async ({
  open,
}) => {
  const ana = await open("Ana");
  const { page } = ana;
  const threads = threadsOf(ana);
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const long = "a long message that needs more lines beside a thread ".repeat(
    4,
  );
  await ana.sayAll(numbered(ana, 1, 18).flatMap((text) => [text, long]));
  await ana.hasSentAll();
  const channelAddress = page.url();

  // The first message in view is the one that stays where it is.
  const message = threads.inChannel("Ana 7");
  const y = async () => (await message.boundingBox())?.y ?? 0;
  const name = await page.locator(".channel > header").boundingBox();
  const under = Math.ceil(name?.height ?? 0) + 30; // room for its buttons
  await page.evaluate((by) => window.scrollBy(0, by), (await y()) - under);
  await expect.poll(async () => Math.round(await y())).toBe(under);
  await message.getByRole("link", { name: "Reply" }).focus();
  const start = await y();
  await page.keyboard.press("Enter");
  await expect(threads.box).toBeFocused();
  expect(Math.abs((await y()) - start), "pixels it moved").toBeLessThan(3);
  await page.keyboard.type("Answer");
  await page.keyboard.press("Enter");
  await expect(threads.inThread("Answer")).toContainText("Edit"); // it is saved
  await expect(message).toContainText("1 reply");

  // Escape ends an edit first, and then closes the thread.
  await threads.inThread("Answer").getByText("Edit").press("Enter");
  await page.keyboard.press("Escape");
  await expect(threads.panel).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(threads.panel).toHaveCount(0);
  await expect(
    message.getByRole("link", { name: "Reply", exact: true }),
  ).toBeFocused();
  await expect(page).toHaveURL(channelAddress);
  expect(Math.abs((await y()) - start), "pixels it moved").toBeLessThan(3);

  // The thread can't be loaded at first. The page tries again by itself.
  await page.route("**/replies", refuse);
  await message.getByRole("link", { name: /1 reply/ }).press("Enter");
  await expect(threads.panel.getByRole("alert")).toBeFocused();
  await page.unroute("**/replies");
  await expect(threads.box).toBeFocused();

  // Text that couldn't be sent stays, and the channel says so.
  await page.route("**/replies", (route) =>
    route.request().method() === "POST" ? refuse(route) : route.continue(),
  );
  await threads.reply("Another");
  await expect(ana.button("Try again")).toBeVisible();
  await page.keyboard.press("Escape");
  await page.unroute("**/replies");
  await message.getByRole("link", { name: "Your reply wasn't sent" }).click();
  await ana.button("Try again").click();
  await expect(message).toContainText("2 replies");
  await expect(threads.inThread("Another")).toHaveCount(1);

  // Whoever replies follows the thread, and can stop.
  await ana.button("Stop following").click();
  await expect(ana.button("Follow thread")).toBeVisible();
  await page.reload();
  await expect(ana.button("Follow thread")).toBeVisible();
});

test("a thread covers the channel on Bo's phone", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const { page } = bo;
  const threads = threadsOf(bo);
  await ana.sayAll(numbered(ana, 1, 20)); // more than fits on the screen
  await bo.sees("Ana 20");
  const message = threads.inChannel("Ana 14");
  // Clear of the channel's name at the top, or the tap would scroll before it taps.
  await message.evaluate((row) => row.scrollIntoView({ block: "center" }));
  const place = await page.evaluate(() => window.scrollY);

  await openMore(message);
  await message.getByRole("link", { name: "Reply" }).tap();
  await expect(threads.box).toBeInViewport();
  await expect(threads.box).toBeFocused();
  await expect(bo.heading("# general")).toBeHidden();
  await threads.standsStill();
  const uncovered = await threads.panel.evaluate((panel) => {
    const { top, left, right, bottom } = panel.getBoundingClientRect();
    return [top, left, window.innerWidth - right, window.innerHeight - bottom];
  });
  expect(uncovered.map(Math.round), "pixels around it").toEqual([0, 0, 0, 0]);
  await threads.box.fill("On my way");
  await bo.button("Send").tap();
  await expect(threads.inThread("On my way")).toBeInViewport();

  // Wait for the new line in the channel, behind the thread. If it came after going back, the
  // page would scroll by its height, to keep the text below it still.
  await expect(
    page.locator(".channel .thread-links", { hasText: "1 reply" }),
  ).toHaveCount(1);
  await page.goBack(); // the phone's own button
  await expect(threads.panel).toHaveCount(0);
  await expect(message).toContainText("1 reply");
  await expect(message).toBeInViewport();
  expect(await page.evaluate(() => window.scrollY)).toBe(place);
});

test("the end of a thread stays in view when there is less space", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const threads = threadsOf(ana);
  await ana.say("Lunch?");
  await threads.open("Lunch?");
  for (const text of numbered(ana, 1, 20)) await threads.reply(text);
  await ana.hasSentAll();
  const last = threads.inThread("Ana 20");
  await expect(last).toBeInViewport({ ratio: 1 });
  await ana.page.setViewportSize({ width: 1280, height: 480 });
  await expect(last).toBeInViewport({ ratio: 1 });

  // Whoever reads further up stays there.
  await threads.body.evaluate((box) => box.scrollTo(0, 200));
  await expect(last).not.toBeInViewport();
  const height = await threads.body.evaluate((box) => box.clientHeight);
  await ana.page.setViewportSize({ width: 1280, height: 400 });
  await expect
    .poll(() => threads.body.evaluate((box) => box.clientHeight))
    .not.toBe(height);
  await afterPaint(ana.page);
  expect(await threads.body.evaluate((box) => box.scrollTop)).toBe(200);
});

test("on a phone, opening a thread to read it brings up no keyboard", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const threads = threadsOf(bo);
  await ana.say("Lunch?");
  await threadsOf(ana).open("Lunch?");
  await threadsOf(ana).reply("At 12");
  await threads
    .inChannel("Lunch?")
    .getByRole("link", { name: /^1 reply/ })
    .tap();
  await expect(threads.inThread("At 12")).toBeVisible();
  await expect(
    threads.panel.getByRole("heading", { name: "Thread in #general" }),
  ).toBeFocused();
});
