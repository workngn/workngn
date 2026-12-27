import { expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { threadsOf } from "./thread";
import { pastReadWindow, wheel } from "./wait";

/** What someone sees of their unread marks. */
function marksOf({ page }: Person) {
  const menu = page.getByRole("navigation", { name: "Channels" });
  return {
    channel: menu.getByRole("link", { name: "# general", exact: true }),
    newInChannel: menu.getByRole("link", { name: "# general New" }),
    newReplies: menu.getByRole("link", { name: "New replies in a thread" }),
    line: page
      .getByRole("listitem")
      .filter({ has: page.getByRole("separator", { name: "New messages" }) }),
    goThere: page.getByRole("button", { name: "Go to new messages" }),
    markAsRead: page.getByRole("button", { name: "Mark channel as read" }),
    /** Goes to a page without messages. */
    leave: async () => {
      await openMenu(page);
      await menu.getByRole("link", { name: "All channels" }).click();
    },
  };
}

/** Pretends that the person works in another window, or comes back. */
const setFocus = (page: Page, focused: boolean) =>
  page.evaluate((has) => {
    document.hasFocus = () => has;
    window.dispatchEvent(new Event(has ? "focus" : "blur"));
  }, focused);

/** Many lines, so that only a few messages fit on the screen. */
const tall = (text: string) => `${text}\nsecond line\nthird line\nlast line`;

test("Bo reads on one device, and the other one knows", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const phone = await open("Bo", { phone: true });
  await phone.signIn("some other random words");
  const laptops = marksOf(bo);
  const phones = marksOf(phone);
  await laptops.leave();
  await phones.leave();
  await expect(laptops.channel).toBeVisible(); // nothing is new

  await ana.sayAll(["One", "Two"]);
  await expect(laptops.newInChannel).toBeVisible();
  await openMenu(phone.page); // a phone's menu is closed until it's asked for
  await expect(phones.newInChannel).toBeVisible();
  await expect(marksOf(ana).channel, "her own aren't new").toBeVisible();

  await laptops.newInChannel.click();
  await bo.sees("Two");
  await expect(laptops.line).toBeInViewport();
  const lines = await bo.page
    .getByRole("main")
    .getByRole("listitem")
    .allInnerTexts();
  const at = lines.indexOf("New");
  expect(lines[at + 1]).toContain("One");
  await expect(laptops.channel).toBeVisible();
  await expect(phones.channel, "read on the other device").toBeVisible();

  // Both see what comes while they look, and neither calls it new.
  await phones.channel.click();
  await phone.sees("Two");
  await expect(phones.line).toHaveCount(0);
  await ana.say("Three");
  await phone.sees("Three");
  await openMenu(phone.page);
  await expect(phones.channel).toBeVisible();

  // Nobody reads in a window that somebody else has the attention of.
  await phones.leave();
  await setFocus(bo.page, false);
  await ana.say("Four");
  await bo.sees("Four");
  await openMenu(phone.page);
  await expect(phones.newInChannel).toBeVisible();
  await expect(laptops.newInChannel).toBeVisible();
  // Coming back is enough. It doesn't have to wait for anything to load again.
  await bo.page.route("**/api/**", (route) => {
    if (route.request().method() !== "GET") route.continue();
  });
  await setFocus(bo.page, true);
  await expect(laptops.channel).toBeVisible();
  await expect(phones.channel).toBeVisible();
  await bo.page.unroute("**/api/**");

  // It stays read, also after opening the page again.
  await phone.page.reload();
  await openMenu(phone.page); // a page that opens again has its menu closed
  await expect(phones.channel).toBeVisible();
  await ana.say("Five");
  await expect(phones.newInChannel).toHaveCount(0);
});

test("a long absence: Bo starts where the new messages start", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const marks = marksOf(bo);
  await ana.say("Before");
  await bo.sees("Before");
  await expect(marks.channel).toBeVisible();
  await marks.leave();
  await ana.saveAll(Array.from({ length: 12 }, (_, i) => tall(`Ana ${i + 1}`)));

  await marks.newInChannel.click();
  await expect(marks.line).toBeInViewport();
  await expect(bo.message(tall("Ana 1"))).toBeInViewport();
  await expect(bo.message(tall("Ana 12"))).not.toBeInViewport();
  await expect(marks.newInChannel, "the rest is still new").toBeVisible();

  // Jumping to the end reads what is there, but not what was skipped.
  await bo.page.evaluate(() => scrollTo(0, document.body.scrollHeight));
  await expect(bo.message(tall("Ana 12"))).toBeInViewport();
  await expect(marks.goThere).toBeVisible();
  await expect(marks.newInChannel).toBeVisible();
  await marks.goThere.press("Enter");
  await expect(marks.line).toBeInViewport();
  await expect(marks.line).toBeFocused();
  await expect(marks.goThere).toHaveCount(0);
  for (let i = 0; i < 40; i++) {
    await bo.page.mouse.move(600, 300);
    await wheel(bo.page, 200);
  }
  await expect(marks.channel).toBeVisible();

  // More than the page loads at once.
  await marks.leave();
  await ana.saveAll(Array.from({ length: 60 }, (_, i) => `More ${i + 1}`));
  const earlier = /\/messages\?before=/;
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  await bo.page.route(earlier, async (route) => {
    await held;
    await route.continue();
  });
  try {
    await marks.newInChannel.click();
    await bo.sees("More 60");
    await expect(bo.message("More 1")).toHaveCount(0);
  } finally {
    release();
  }
  await expect(bo.message("More 1")).toBeInViewport();
  await bo.page.unroute(earlier);
  await expect(bo.message("More 60")).not.toBeInViewport();
  await bo.page.getByRole("button", { name: /^Go to newest \(\d+\)$/ }).click();
  await expect(bo.message("More 60")).toBeInViewport();
  await marks.goThere.click();
  await expect(marks.line).toBeInViewport();
  await expect(marks.line).toBeFocused();
  await expect(marks.line).toHaveCount(1);
  await bo.page.evaluate(() => scrollTo(0, document.body.scrollHeight));
  await marks.markAsRead.click();
  await expect(marks.channel).toBeVisible();
  await expect(marks.markAsRead).toHaveCount(0);
  await expect(bo.heading("# general")).toBeFocused();
});

test("new replies lead to their thread, on a phone too", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const phone = await open("Bo", { phone: true });
  await phone.signIn("some other random words");
  await bo.say("Lunch?");
  await ana.sees("Lunch?");
  const laptops = marksOf(bo);
  const phones = marksOf(phone);
  const anas = threadsOf(ana);
  await anas.open("Lunch?");
  await anas.reply("Yes");
  await expect(laptops.newReplies).toBeVisible();
  await openMenu(phone.page);
  await expect(phones.newReplies).toBeVisible();
  await expect(laptops.channel, "the channel has nothing new").toBeVisible();
  await expect(threadsOf(bo).inChannel("Lunch?")).toContainText("New");

  await phones.newReplies.click();
  const phoneThread = threadsOf(phone);
  await expect(phoneThread.inThread("Yes")).toBeInViewport();
  await expect(phoneThread.panel.getByRole("separator")).toBeVisible();
  await expect(laptops.newReplies).toHaveCount(0);

  // The thread covers the channel on the phone, so nothing there is read.
  await laptops.leave();
  await ana.say("In the channel");
  await expect(laptops.newInChannel).toBeVisible();
  await expect(
    phoneThread.channel.locator(".message", { hasText: "In the channel" }),
  ).toHaveCount(1);
  await pastReadWindow(phone.page);
  await expect(laptops.newInChannel).toBeVisible();
  // Closing the thread brings the phone back to the channel, with the message in view.
  // So it is read at once.
  await phoneThread.panel.getByRole("button", { name: "Close" }).click();
  await phone.sees("In the channel");
  await expect(laptops.channel).toBeVisible();

  // Now the place where the next message comes is in view, but still under the thread.
  await phone.page.evaluate(() => scrollTo(0, document.body.scrollHeight));
  await phoneThread.channel.getByRole("link", { name: /^1 reply/ }).tap();
  await expect(phoneThread.box).toBeVisible();
  await ana.say("Under the thread");
  await expect(laptops.newInChannel).toBeVisible();
  await expect(
    phoneThread.channel.locator(".message", { hasText: "Under the thread" }),
  ).toHaveCount(1);
  await pastReadWindow(phone.page);
  await expect(laptops.newInChannel).toBeVisible();
  await phoneThread.panel.getByRole("button", { name: "Close" }).click();
  await expect(laptops.channel).toBeVisible();

  // A thread that is open and seen has nothing new.
  await laptops.channel.click();
  await threadsOf(bo).open("Lunch?");
  await anas.reply("At noon");
  await expect(threadsOf(bo).inThread("At noon")).toBeVisible();
  await expect(phones.newReplies).toHaveCount(0);
});

test("a thread opens at the first of 300 new replies", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await bo.say("Where do we start?");
  await ana.sees("Where do we start?");
  await threadsOf(ana).open("Where do we start?");
  await ana.saveAll(Array.from({ length: 300 }, (_, i) => `Answer ${i + 1}`));
  await marksOf(bo).newReplies.click();
  const thread = threadsOf(bo);
  await expect(thread.inThread("Answer 300")).toBeVisible();
  await expect(thread.inThread("Answer 1")).toBeInViewport();
  await expect(thread.panel.getByRole("separator")).toBeInViewport();
  await expect(thread.inThread("Answer 300")).not.toBeInViewport();
  await expect(marksOf(bo).newReplies).toBeVisible();
});

test("the new line leaves a deleted thread starter", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await setFocus(bo.page, false);
  await ana.say("First question");
  const thread = threadsOf(ana);
  await thread.open("First question");
  await thread.reply("Keep this thread");
  await expect(thread.inChannel("First question")).toContainText("1 reply");
  await ana.say("Second question");
  await bo.sees("Second question");
  const after = bo.page.locator(".new-line + .message");
  await expect(after).toContainText("First question");
  const row = thread.inChannel("First question");
  await row.hover();
  await row.getByText("Delete", { exact: true }).click();
  await ana.button("Delete message").click();
  await expect(bo.page.getByText("Message deleted")).toBeVisible();
  await expect(after).toContainText("Second question");
  await expect(marksOf(bo).newInChannel).toBeVisible();
});

test("deleting the first loaded message keeps the new line in view", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const marks = marksOf(bo);
  await marks.leave();
  await ana.saveAll(Array.from({ length: 50 }, (_, i) => `News ${i + 1}`));
  await setFocus(bo.page, false);
  await marks.newInChannel.click();
  await expect(bo.button("Show earlier messages")).toBeVisible();
  const after = bo.page.locator(".new-line + .message");
  await expect(after).toContainText("News 1");
  const first = ana.message("News 1");
  await first.hover();
  await first.getByText("Delete", { exact: true }).click();
  await ana.button("Delete message").click();
  await bo.doesNotSee("News 1");
  await expect(after).toContainText("News 2");
  await expect(marks.newInChannel).toBeVisible();
});
