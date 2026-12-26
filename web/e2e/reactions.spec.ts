import { expect, type Locator } from "@playwright/test";
import { numbered } from "./conversation";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";
import { openMore } from "./more";
import { threadsOf } from "./thread";
import { afterAnswer, afterPaint } from "./wait";

const thumb = (place: Locator, who: string) =>
  place.getByRole("button", { name: `👍 ${who}`, exact: true });

test("Ana and Bo react, with Bo on a phone that loses the connection", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true, cable: true });
  await ana.say("Lunch?");
  await bo.sees("Lunch?");
  const anas = ana.message("Lunch?");
  const bos = bo.message("Lunch?");

  await openMore(bos);
  await bos.getByRole("button", { name: "React" }).tap();
  await bos.getByRole("button", { name: "👍", exact: true }).tap();
  await expect(thumb(bos, "You")).toHaveAttribute("aria-pressed", "true");
  await expect(thumb(anas, "Bo")).toHaveText("👍 1Bo");

  // The names show when the pointer is on it. Ana joins, and takes it back.
  await expect(anas.getByText("Bo", { exact: true })).toBeHidden();
  await thumb(anas, "Bo").hover();
  await expect(anas.getByText("Bo", { exact: true })).toBeVisible();
  await thumb(anas, "Bo").click();
  await expect(thumb(anas, "You and Bo")).toBeVisible();
  await expect(thumb(bos, "You and Ana")).toBeVisible();
  await thumb(anas, "You and Bo").click();
  await expect(thumb(bos, "You")).toBeVisible();

  // While Bo is away, Ana chooses one that isn't offered, from her emoji keyboard.
  await bo.loseConnection("now", true);
  await anas.hover();
  await anas.getByRole("button", { name: "React" }).click();
  const box = ana.page.getByLabel("Another emoji");
  await box.fill("ok");
  await box.press("Enter");
  await expect(anas.getByRole("alert")).toContainText("one standard emoji");
  await box.fill("👩🏽‍💻");
  await box.press("Enter");
  await expect(anas.getByRole("button", { name: "👩🏽‍💻 You" })).toBeVisible();
  await expect(box).toHaveCount(0);
  await expect(anas.getByRole("alert")).toHaveCount(0);
  await expect(bos.getByRole("button", { name: "👩🏽‍💻 Ana" })).toHaveCount(0);
  await bo.getConnectionBack();
  await expect(bos.getByRole("button", { name: "👩🏽‍💻 Ana" })).toBeVisible();

  const tooWide = await bo.page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth,
  );
  expect(tooWide, "pixels that stick out at the side").toBeLessThanOrEqual(0);

  await bo.page.reload();
  await expect(thumb(bos, "You")).toBeVisible();
  await thumb(bos, "You").tap();
  await expect(anas.getByRole("button", { name: /^👍/ })).toHaveCount(0);
});

test("reactions in a thread show in the channel too, with the keyboard", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const { keyboard } = ana.page;
  const anas = threadsOf(ana);
  const bos = threadsOf(bo);
  await ana.say("Lunch?");
  await anas.open("Lunch?");
  await anas.reply("At 12");
  await bo.sees("Lunch?");
  await bos.open("Lunch?");

  const react = anas.inThread("Lunch?").getByRole("button", { name: "React" });
  await react.press("Enter");
  await expect(
    anas.panel.getByRole("button", { name: "👍", exact: true }),
  ).toBeFocused();
  // Escape closes only this, and not the thread.
  await keyboard.press("Escape");
  await expect(anas.panel.getByRole("group")).toHaveCount(0);
  await expect(react).toBeFocused();
  await keyboard.press("Enter");
  await keyboard.press("Enter");
  await expect(react).toBeFocused();
  const mine = thumb(anas.inThread("Lunch?"), "You");
  await expect(mine).toBeVisible();
  await expect(thumb(anas.inChannel("Lunch?"), "You")).toBeVisible();
  await expect(thumb(bos.inThread("Lunch?"), "Ana")).toBeVisible();
  await expect(thumb(bos.inChannel("Lunch?"), "Ana")).toBeVisible();

  // The keyboard shows the names too, and doesn't get lost when the button goes away.
  await expect(mine.getByText("You")).toBeHidden();
  await keyboard.press(`Shift+${tabKey(ana.page)}`);
  await expect(mine).toBeFocused();
  await expect(mine.getByText("You")).toBeVisible();
  await keyboard.press("Enter");
  await expect(mine).toHaveCount(0);
  await expect(react).toBeFocused();

  await bos.inThread("At 12").hover();
  await bos.inThread("At 12").getByRole("button", { name: "React" }).click();
  await bo.page.getByRole("button", { name: "🎉", exact: true }).click();
  await expect(
    anas.inThread("At 12").getByRole("button", { name: "🎉 Bo" }),
  ).toBeVisible();

  // Someone who leaves the channel can't react, but still sees who did.
  await ana.page.getByRole("link", { name: "All channels" }).first().click();
  await ana.button("Create channel").click();
  await ana.page.getByLabel("Name").fill("app");
  await ana.button("Create channel").click();
  await expect(ana.heading("# app")).toBeVisible();
  const appBox = ana.page.getByRole("textbox", { name: "Message #app" });
  await appBox.fill("Release?");
  await appBox.press("Enter");
  const release = ana.message("Release?");
  await release.hover();
  await release.getByRole("button", { name: "React" }).click();
  await ana.button("👍").click();
  await bo.page.goto(ana.page.url());
  const seen = thumb(bo.message("Release?"), "Ana");
  await expect(seen).toHaveAttribute("aria-disabled", "true");
  await expect(bo.button("React")).toHaveCount(0);
  const asked: string[] = [];
  bo.page.on("request", (request) => asked.push(request.url()));
  await seen.click({ force: true }); // Playwright would wait until it is switched on
  await afterPaint(bo.page);
  expect(asked.filter((url) => url.includes("/reactions/"))).toEqual([]);
  await expect(seen).toHaveAttribute("aria-pressed", "false");
  await bo.button("Join channel").click();
  await expect(seen).toBeEnabled();
  expect(asked.filter((url) => url.includes("/reactions/"))).toEqual([]);
  await seen.click();
  await expect(thumb(release, "You and Bo")).toBeVisible();
});

test("the place to choose an emoji is above the box to write in", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { bo } = await startTeam(open, { phone: true });
  await bo.saveAll(numbered(bo, 1, 29));
  await bo.say("Bo 30");
  await bo.hasSentAll();
  await openMore(bo.message("Bo 30"));
  await bo.message("Bo 30").getByRole("button", { name: "React" }).tap();
  const place = bo.page.getByRole("group", { name: "React to this message" });
  await expect(place).toBeInViewport({ ratio: 1 });
  const bottom = async (part: Locator) => {
    const box = await part.boundingBox();
    return (box?.y ?? 0) + (box?.height ?? 0);
  };
  const writeBox = (await bo.writeBox.boundingBox())?.y ?? 0;
  expect(await bottom(place)).toBeLessThanOrEqual(writeBox);
  await bo.button("👍").tap();
  const mine = thumb(bo.message("Bo 30"), "You");
  await expect(place).toHaveCount(0);
  expect(await bottom(mine), "Bo sees his own").toBeLessThanOrEqual(writeBox);
});

test("a slow answer doesn't disturb what Ana does next", async ({ open }) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.say("Lunch?");
  const row = ana.message("Lunch?");
  const answers: (() => void)[] = [];
  await ana.page.route("**/reactions/*", async (route) => {
    await new Promise<void>((go) => answers.push(go));
    await route.continue();
  });
  async function choose(emoji: string) {
    await row.hover();
    await row.getByRole("button", { name: "React" }).click();
    await ana.button(emoji).click();
  }
  async function answer(emoji: string) {
    await expect.poll(() => answers.length).toBe(1);
    answers.pop()?.();
    await expect(
      ana.page.getByRole("button", { name: `${emoji} You` }),
    ).toBeVisible();
  }

  await choose("👍");
  await ana.button("Edit").click();
  const edit = ana.page.getByLabel("Edit message");
  await edit.fill("Lunch at 12?");
  await answer("👍");
  await expect(edit).toHaveValue("Lunch at 12?");
  await expect(edit).toBeFocused();
  await ana.button("Cancel").click();
  await expect(ana.button("Keep editing")).toBeFocused();
  await ana.button("Discard changes").click();
  await expect(edit).toHaveCount(0);

  await choose("🎉");
  await ana.writeBox.click();
  await answer("🎉");
  await expect(row.getByRole("group")).toHaveCount(0);
  await expect(ana.writeBox).toBeFocused();

  // An answer about one emoji leaves the place to choose another one open.
  await ana.page.getByRole("button", { name: "👍 You" }).click();
  await row.getByRole("button", { name: "React" }).click();
  await expect.poll(() => answers.length).toBe(1);
  answers.pop()?.();
  await expect(ana.page.getByRole("button", { name: "👍 You" })).toHaveCount(0);
  await expect(row.getByRole("group")).toBeVisible();
});

test("a late answer leaves a choice open that Ana opened since", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.say("Lunch?");
  const row = ana.message("Lunch?");
  const react = row.getByRole("button", { name: "React" });
  let answer = () => {};
  const slow = new Promise<void>((done) => {
    answer = done;
  });
  await ana.page.route("**/reactions/*", async (route) => {
    await slow;
    await route.continue();
  });
  const answered = ana.page.waitForResponse("**/reactions/*");
  await react.click();
  await ana.button("👍").click();
  await ana.page.keyboard.press("Escape");
  await expect(row.getByRole("group")).toHaveCount(0);
  await react.click();
  await expect(ana.button("👍")).toBeFocused();
  await afterAnswer(ana.page, answered, answer);
  await expect(ana.button("👍")).toBeFocused();
});

test("Ana's own reaction shows at once, also without live updates", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const { open: openThread, reply, ...threads } = threadsOf(ana);
  await ana.say("Lunch?");
  await openThread("Lunch?");
  await reply("At 12");
  await expect(threads.inThread("At 12")).toBeVisible();
  await ana.hasSentAll(); // it shows before it's saved, and loading the page again would lose it
  // The live connection opens, but nothing ever arrives.
  let opened = 0;
  await ana.page.routeWebSocket(/\/live/, () => {
    opened++;
  });
  await ana.page.reload();
  await expect.poll(() => opened).toBeGreaterThan(0);

  for (const row of [
    threads.inThread("Lunch?"),
    threads.inThread("At 12"),
    threads.inChannel("Lunch?"),
  ]) {
    await row.hover();
    await row.getByRole("button", { name: "React" }).click();
    await row.getByRole("button", { name: "🎉", exact: true }).click();
    const mine = row.getByRole("button", { name: "🎉 You" });
    await expect(mine).toBeVisible();
    await mine.click();
    await expect(mine).toHaveCount(0);
  }
});

test("what isn't an emoji gets a clear answer, until Ana cancels", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.say("Lunch?");
  await ana.hasSentAll();
  const row = ana.message("Lunch?");
  const react = row.getByRole("button", { name: "React" });
  const box = ana.page.getByLabel("Another emoji");
  await row.hover();
  await react.click();
  for (const text of [" ", ".", "..", "/", "ok", "👍👍"]) {
    await box.fill("");
    await box.press("Enter"); // the browser asks for something, and nothing is sent
    await box.fill(text);
    await box.press("Enter");
    await expect(row.getByRole("alert"), `for "${text}"`).toContainText(
      "Use one standard emoji",
    );
    await react.click(); // closes the place to choose
    await expect(row.getByRole("alert")).toHaveCount(0);
    await react.click();
    await expect(row.getByRole("alert")).toHaveCount(0);
  }
  await box.fill("ok");
  await box.press("Enter");
  await expect(row.getByRole("alert")).toBeVisible();
  await ana.button("Cancel").click();
  await expect(row.getByRole("alert")).toHaveCount(0);
});

test("the keyboard keeps its place when a reaction goes", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Lunch?");
  await bo.sees("Lunch?");
  await ana.hasSentAll();
  const row = ana.message("Lunch?");
  const bos = bo.message("Lunch?");
  const choose = async (emoji: string) => {
    await bos.hover();
    await bos.getByRole("button", { name: "React" }).click();
    await bos.getByRole("group").getByRole("button", { name: emoji }).click();
    await expect(bos.getByRole("group")).toHaveCount(0);
  };
  await choose("👍");
  await choose("🎉");

  // Another one changes, so the focus stays where it is.
  await row.getByRole("button", { name: "👍 Bo" }).focus();
  await bos.getByRole("button", { name: "🎉 You" }).click();
  await expect(row.getByRole("button", { name: "🎉 Bo" })).toHaveCount(0);
  await expect(row.getByRole("button", { name: "👍 Bo" })).toBeFocused();
  // This one goes.
  await bos.getByRole("button", { name: "👍 You" }).click();
  await expect(row.getByRole("button", { name: "👍 Bo" })).toHaveCount(0);
  await expect(row.getByRole("button", { name: "React" })).toBeFocused();

  // While Ana writes, a reaction that goes must not take the keyboard away.
  await choose("👍");
  await expect(row.getByRole("button", { name: "👍 Bo" })).toBeVisible();
  await ana.writeBox.focus();
  await bos.getByRole("button", { name: "👍 You" }).click();
  await expect(row.getByRole("button", { name: "👍 Bo" })).toHaveCount(0);
  await expect(ana.writeBox).toBeFocused();
});
