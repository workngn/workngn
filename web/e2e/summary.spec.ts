import { expect } from "@playwright/test";
import { request, test, turnOn } from "./aiHelp";
import { goodKey } from "./aiService";
import { startTeam } from "./journey";
import { openMore } from "./more";
import type { Person } from "./person";
import { threadsOf } from "./thread";

const answer = JSON.stringify({
  about: [{ text: "The login is slow <b>today</b>", messages: [1] }],
  decided: [{ text: "Bo looks at it, see https://example.com", messages: [2] }],
  open: [],
});

/** The summary at the top of the open thread. */
function summaryOf(person: Person) {
  const { panel } = threadsOf(person);
  const button = (name: string | RegExp) => panel.getByRole("button", { name });
  return {
    panel,
    button,
    offer: button(/^Summarize with/),
    text: panel.getByRole("region", { name: "Summary" }),
  };
}

test("Bo summarizes a thread, and it goes when a message is deleted", async ({
  open,
  fake,
}) => {
  fake.say(answer);
  const { ana, bo } = await startTeam(open);
  await ana.say("The login is slow");
  const hers = threadsOf(ana);
  await hers.open("The login is slow");
  await expect(summaryOf(ana).offer).toHaveCount(0); // summaries are off
  await turnOn(ana, fake, "summaries");

  const his = threadsOf(bo);
  await his.open("The login is slow");
  const { offer, button, text, panel } = summaryOf(bo);
  await expect(offer).toHaveCount(0); // no replies
  await his.reply("I look at it");
  await expect(offer).toBeVisible();

  // The question starts on the safe answer. Escape closes it, and not the thread.
  await offer.click();
  await expect(panel.getByRole("group")).toContainText(
    "It gets the text of 2 messages, and the names of their writers and of attached files.",
  );
  await expect(button("Cancel")).toBeFocused();
  await bo.page.keyboard.press("Escape");
  await expect(offer).toBeFocused();
  expect(fake.asked).toHaveLength(0);

  // Bo closes the thread while the AI reads, writes elsewhere, and comes back.
  const goOn = fake.hold();
  await offer.click();
  await button("Send thread").click();
  await expect(
    panel.getByText("is reading 2 messages. This can take up to 2 minutes."),
  ).toBeVisible();
  await expect(button("Summarizing…")).toBeFocused();
  await bo.page.keyboard.press("Escape");
  await expect(panel).toHaveCount(0);
  await his.open("The login is slow");
  await expect(button("Summarizing…")).toBeVisible();
  goOn();
  await expect(text).toContainText("It can be wrong. Only you can see it.");
  await expect(his.box).toBeFocused();
  expect(fake.asked).toHaveLength(1);
  expect(fake.asked[0]).not.toContain("example.com");

  // It's plain text, and only our own buttons work.
  await expect(text).toContainText("The login is slow <b>today</b>");
  await expect(text.getByRole("link")).toHaveCount(0);
  await expect(text).toContainText("2 messages were sent to");
  await text.getByRole("button", { name: /message of Bo/ }).click();
  await expect(his.inThread("I look at it")).toBeFocused();
  await expect(his.inThread("I look at it")).toHaveCSS(
    "outline-style",
    "solid",
  ); // also after a click
  await expect(summaryOf(ana).text).toHaveCount(0);

  // Escape hides it first. It's paid, so it comes back without a new request.
  await his.box.focus();
  await bo.page.keyboard.press("Escape");
  await expect(text).toHaveCount(0);
  await expect(his.box).toBeFocused();
  await button("Show summary").click();
  await expect(text).toBeVisible();

  // A new reply makes it old.
  await hers.reply("Thanks");
  await expect(text).toContainText("this summary is out of date");
  await button("Summarize again").click();
  await expect(text).toContainText("3 messages were sent to");
  await expect(text).not.toContainText("out of date");
  expect(fake.asked).toHaveLength(2);

  const first = hers.inThread("The login is slow");
  await first.getByRole("button", { name: "Delete" }).click();
  await first.getByRole("button", { name: "Delete message" }).click();
  await expect(text).toHaveCount(0);
  await expect(
    panel.getByText("Someone deleted a message that this summary"),
  ).toBeVisible();
});

test("a summary that fails says why, and another service needs a new yes", async ({
  open,
  fake,
}) => {
  fake.say(answer);
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const id = await turnOn(ana, fake, "summaries");
  await ana.say("The login is slow");
  const { open: openThread, reply, panel } = threadsOf(ana);
  await openThread("The login is slow");
  await reply("I look at it");
  const { offer, button, text } = summaryOf(ana);
  fake.refuse(429);
  await offer.click();
  await button("Send thread").click();
  await expect(panel.getByRole("alert")).toContainText(
    "is overloaded. There is no summary.",
  );
  await ana.page.keyboard.press("Escape");
  await expect(panel.getByRole("alert")).toHaveCount(0);
  await expect(offer).toBeVisible();
  fake.refuse(0);
  await offer.click(); // the yes still counts
  await expect(text).toBeVisible();
  await button("Hide summary").click();

  // A new try that fails takes nothing away.
  await reply("Thanks");
  await button("Show summary").click();
  await expect(text).toContainText("out of date");
  fake.refuse(503);
  await button("Summarize again").click();
  await expect(panel.getByRole("alert")).toContainText(
    "You still have the summary from before.",
  );
  await expect(text).toContainText("The login is slow");
  await expect(panel.getByText("The summary is ready.")).toHaveCount(0);
  fake.refuse(0);
  await ana.page.keyboard.press("Escape"); // closes what went wrong
  await button("Hide summary").click();
  await reply("One more");

  // An owner gives the service another path. Someone else could be behind it.
  await request(ana.page, "PUT", `ai/services/${id}`, {
    address: `http://${fake.address}/other/v1`,
    key: goodKey,
    paid: true,
  });
  await expect(button("Show summary")).toBeVisible(); // summaries are off, but this one is paid
  await request(ana.page, "PUT", `ai/services/${id}/price`, {
    model: "small",
    price: { input: 1000, output: 1000 },
  });
  await request(ana.page, "PUT", "ai/summaries", {
    serviceId: id,
    model: "small",
  });
  await button("Show summary").click();
  const before = fake.asked.length;
  await button("Summarize again").click();
  await expect(panel.getByRole("group")).toContainText("/other/v1?");
  expect(fake.asked).toHaveLength(before);

  // If the service changes under the question, a click can't be a yes to the new one.
  await request(ana.page, "PUT", `ai/services/${id}`, {
    address: `http://${fake.address}/third/v1`,
    key: goodKey,
    paid: true,
  });
  await expect(panel.getByRole("group")).toHaveCount(0);
  await expect(button("Hide summary")).toBeFocused();
  await request(ana.page, "PUT", `ai/services/${id}/price`, {
    model: "small",
    price: { input: 1000, output: 1000 },
  });
  await request(ana.page, "PUT", "ai/summaries", {
    serviceId: id,
    model: "small",
  });
  await expect(button("Summarize again")).toBeVisible();
  await expect(panel.getByRole("group")).toHaveCount(0);
  await request(ana.page, "DELETE", "ai/summaries");
  await expect(button("Summarize again")).toHaveCount(0);
  await expect(text).toBeVisible();
});

test("an owner reads what went wrong, what it may have cost, and what to do", async ({
  open,
  fake,
}) => {
  fake.say(answer);
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await turnOn(ana, fake, "summaries");
  await ana.say("The login is slow");
  const { open: openThread, reply, panel } = threadsOf(ana);
  await openThread("The login is slow");
  await reply("I look at it");
  const { offer, button, text } = summaryOf(ana);
  const alert = panel.getByRole("alert");
  const here = ana.page.url();
  const help = `${here.split("/").slice(0, 5).join("/")}/ai`;

  fake.breakOff(true);
  await offer.click();
  await button("Send thread").click();
  await expect(alert).toContainText(
    "broke off in the middle of its answer. There is no summary. It may still have cost money. Try again.",
  );
  fake.breakOff(false);

  fake.refuse(402);
  await button("Try again").click();
  await expect(alert).toContainText(
    "has no money left or reached a limit. There is no summary. Check the account there.",
  );
  const inbox = ana.page.getByRole("link", { name: /^Inbox/ });
  await inbox.click();
  const news = ana.page.getByRole("listitem").filter({ hasText: fake.address });
  await expect(news).toContainText(
    "the money is used up or a limit is reached. Check your account there.",
  );
  await news.getByRole("link", { name: "Open AI help" }).press("Enter");
  await expect(ana.page).toHaveURL(help);
  await ana.page.goto(help);
  const services = ana.page.getByRole("region", { name: "Services" });
  await expect(services.getByText("Doesn't work")).toBeVisible();
  await expect(services.getByRole("alert")).toContainText(
    "the money is used up or a limit is reached. Check your account there.",
  );
  await expect(
    ana.page.getByText("1 request counts with its highest possible cost"),
  ).toBeVisible();

  // The limit is reached before the next try. Nothing is sent then.
  await request(ana.page, "PUT", "ai/limit", { monthly: 0 });
  await expect(
    ana.page.getByRole("region", { name: "Use of AI help", exact: true }),
  ).toContainText("AI help has stopped until the next month");
  const asked = fake.asked.length;
  await ana.page.goto(here);
  await openThread("The login is slow");
  await offer.click();
  await button("Send thread").click();
  await expect(alert).toContainText(
    "limit for AI help is reached, so nothing was sent. You can raise it on the AI help page.",
  );
  expect(fake.asked).toHaveLength(asked);

  await request(ana.page, "PUT", "ai/limit", { monthly: 50_000_000_000 });
  fake.refuse(0);
  await button("Try again").click();
  await expect(text).toBeVisible();
  await ana.page.goto(help);
  await expect(services.getByText("Works", { exact: true })).toBeVisible();

  // Before she removes the service, she reads what ends with it.
  await services.getByRole("button", { name: /^Remove/ }).click();
  await expect(services.getByRole("group")).toContainText(
    "This also turns off summaries for everyone.",
  );
  await services.getByRole("button", { name: /^Keep/ }).click();
  await expect(services.getByRole("group")).toHaveCount(0);
  await inbox.click();
  await expect(ana.heading("Inbox")).toBeVisible();
  await expect(news).toHaveCount(0);
});

test("a point leads to an old message that isn't loaded yet", async ({
  open,
  fake,
}) => {
  test.setTimeout(90_000);
  const ana = await open("Ana", { phone: true });
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await turnOn(ana, fake, "summaries");
  await ana.say("The login is slow");
  const threads = threadsOf(ana);
  await ana.sees("The login is slow");
  await openMore(ana.message("The login is slow"));
  await ana
    .message("The login is slow")
    .getByRole("link", { name: "Reply", exact: true })
    .click();
  await expect(ana.page).toHaveURL(/\/t\//);
  const parts = new URL(ana.page.url()).pathname.split("/");
  const [channelId, threadId] = [parts[4], parts[6]];
  for (let n = 1; n <= 120; n++)
    await request(
      ana.page,
      "POST",
      `channels/${channelId}/messages/${threadId}/replies`,
      {
        id: `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`,
        text: `Reply ${n}`,
      },
    );
  await ana.page.reload();
  await expect(threads.inThread("Reply 120")).toBeVisible();
  await expect(threads.inThread("Reply 3")).toHaveCount(0);
  fake.say(
    JSON.stringify({
      about: [{ text: "Many replies", messages: [4] }],
      decided: [{ text: "x".repeat(300), messages: [5, 6, 7] }],
      open: [{ text: "Is it still slow?", messages: [1] }],
    }),
  );
  const { offer, button, text, panel } = summaryOf(ana);
  await offer.click();
  await expect(panel.getByRole("group")).toContainText("up to 121 messages");
  await button("Send thread").click();
  await expect(text).toContainText("121 messages were sent");
  // The summary scrolls by itself, and nothing is wider than the phone.
  const { width, height } = ana.page.viewportSize() ?? { width: 0, height: 0 };
  const top = await panel.locator(".w-panel-top").boundingBox();
  expect(top?.height).toBeLessThanOrEqual(height * 0.4 + 1);
  expect(
    await ana.page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(width);
  expect(
    await panel
      .locator(".w-panel-top")
      .evaluate((box) => box.scrollWidth - box.clientWidth),
  ).toBe(0);
  await text
    .getByRole("listitem")
    .filter({ hasText: "Many replies" })
    .getByRole("button")
    .click();
  await expect(threads.inThread("Reply 3")).toBeFocused();
  await expect(threads.inThread("Reply 3")).toBeInViewport();
});

test("a thread offers no summary once its channel is private", async ({
  open,
  fake,
}) => {
  fake.say(answer);
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await turnOn(ana, fake, "summaries");
  const { page } = ana;
  const app = await request(page, "POST", "channels", { name: "app" });
  const first = "00000000-0000-4000-8000-000000000001";
  const inApp = `channels/${app.id}/messages`;
  await request(page, "POST", inApp, { id: first, text: "The login is slow" });
  await request(page, "POST", `${inApp}/${first}/replies`, {
    id: "00000000-0000-4000-8000-000000000002",
    text: "I look at it",
  });
  const workspace = new URL(page.url()).pathname.split("/c/")[0];
  await page.goto(`${workspace}/c/${app.id}/t/${first}`);
  const panel = page.getByRole("complementary", { name: "Thread in #app" });
  const offer = panel.getByRole("button", { name: /^Summarize with/ });
  await expect(offer).toBeVisible();
  await request(page, "PUT", `channels/${app.id}/private`);
  await expect(offer).toHaveCount(0);
  await expect(panel.getByText("I look at it")).toBeVisible();
});

test("an owner turns summaries on and off, and someone else gets the button", async ({
  open,
  fake,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("The login is slow");
  const his = threadsOf(bo);
  await his.open("The login is slow");
  await his.reply("I look at it");
  const { offer } = summaryOf(bo);
  await turnOn(ana, fake, "summaries"); // connects the service, with a price
  await request(ana.page, "DELETE", "ai/summaries");

  await ana.page.goto(`/w/${ana.page.url().split("/")[4]}/ai`);
  const section = ana.page.getByRole("region", {
    name: "Summaries",
    exact: true,
  });
  const button = (name: string | RegExp) =>
    section.getByRole("button", { name });
  await expect(section).toContainText("AI summaries are off");
  await button(/^Set up summaries with/).click();
  await expect(section).toContainText("Private channels are left out");
  const menu = bo.page.getByRole("link", { name: "AI help", exact: true });
  await expect(offer).toHaveCount(0); // nothing is on yet
  await expect(menu).toHaveCount(0);
  await button("Turn on summaries").click();
  await expect(section).toContainText("AI summaries are on.");
  await expect(ana.heading("Summaries")).toBeFocused();
  await expect(offer).toBeVisible();
  await expect(menu).toBeVisible();
  await expect(
    bo.page.getByText(/^Ana turned on AI summaries/).last(),
  ).toBeVisible();

  await button("Turn off summaries").click();
  await expect(section).toContainText("AI summaries are off");
  await expect(offer).toHaveCount(0);
  await expect(
    bo.page.getByText(/^Ana turned off AI summaries/).last(),
  ).toBeVisible();
  await expect(menu).toHaveCount(0);
  expect(fake.asked).toHaveLength(0); // no thread was sent
});
