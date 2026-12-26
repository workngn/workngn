import { expect, type Page } from "@playwright/test";
import type { Message } from "../src/messages";
import { startTeam, test } from "./journey";
import { openMore } from "./more";

/** Changes what the server says about the messages, to have many people without inviting them. */
const changeMessages = (page: Page, change: (message: Message) => Message) =>
  page.route("**/messages", async (route) => {
    if (route.request().method() !== "GET") return route.continue();
    const response = await route.fetch();
    const answer = await response.json();
    await route.fulfill({
      response,
      json: { ...answer, messages: answer.messages.map(change) },
    });
  });
const longName = "Maximiliana Featherstonehaugh-Montgomery";
const sticksOut = (page: Page) =>
  page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);

test("people and agents keep their first emoji whole", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Ready?");
  await bo.say("Ready");
  await bo.hasSentAll();
  await ana.sees("Ready");
  await changeMessages(ana.page, (message) => {
    const byAgent = message.text === "Ready";
    const name = byAgent ? "👩🏽‍💻Bo" : "🇦🇪Ana";
    return { ...message, byAgent, author: { ...message.author, name } };
  });
  await ana.page.reload();
  await expect(ana.message("Ready?").locator(".w-sign")).toHaveText("🇦🇪");
  await expect(ana.message("Ready").locator(".w-sign-agent text")).toHaveText(
    "👩🏽‍💻",
  );
});

test("on a phone, looking at the names changes nothing", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await ana.say("Lunch?");
  await bo.sees("Lunch?");
  await ana.message("Lunch?").hover();
  await ana.message("Lunch?").getByRole("button", { name: "React" }).click();
  await ana.button("👍").click();
  const row = bo.message("Lunch?");
  await expect(ana.button("Show names")).toBeHidden(); // the pointer shows them
  const names = row.getByRole("list", { name: "Who reacted" });
  await expect(names).toHaveCount(0);
  await bo.button("Show names").tap();
  await expect(names).toHaveText("👍 Ana");
  await expect(row.getByRole("button", { name: "👍 Ana" })).toHaveAttribute(
    "aria-pressed",
    "false",
  );
  // A tap on the emoji is for reacting. The names don't cover the message then.
  await row.getByRole("button", { name: "👍 Ana" }).tap();
  await expect(names).toHaveText("👍 You and Ana");
  await expect(row.locator(".reaction-who:visible")).toHaveCount(0);
  await bo.button("Hide names").tap();
  await expect(names).toHaveCount(0);
});

test("many long names stay on the screen", { tag: "@webkit" }, async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  for (let i = 0; i < 14; i++) await ana.say(`Message ${i}`);
  await ana.hasSentAll();
  const people = Array.from({ length: 200 }, (_, i) => ({
    id: `p${i}`,
    name: `${longName} ${i}`,
  }));
  await changeMessages(ana.page, (message) => ({
    ...message,
    reactions: [{ emoji: "👍", people }],
  }));
  await ana.page.setViewportSize({ width: 1000, height: 700 });
  await ana.page.reload();
  const buttons = ana.page.getByRole("button", { name: /^👍/ });
  await expect(buttons).toHaveCount(14);
  const inView = await buttons.evaluateAll((all) =>
    all.flatMap((button, i) => {
      const { top, bottom } = button.getBoundingClientRect();
      return top > 120 && bottom < window.innerHeight - 100 ? [i] : [];
    }),
  );
  expect(inView.length).toBeGreaterThan(2);
  for (const i of inView) {
    await buttons.nth(i).hover();
    const who = ana.page.locator(".reaction-who:visible");
    await expect(who).toContainText("and 180 others");
    await expect(who, `the names of button ${i}`).toBeInViewport({ ratio: 1 });
    // The channel's name lies above the messages.
    const top = (await who.boundingBox())?.y ?? 0;
    const header = await ana.page.locator(".channel > header").boundingBox();
    expect(top).toBeGreaterThanOrEqual(
      (header?.y ?? 0) + (header?.height ?? 0),
    );
  }
  expect(await sticksOut(ana.page)).toBeLessThanOrEqual(0);
});

test("on a narrow phone, names and times stay whole", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await bo.say("Lunch?");
  await ana.sees("Lunch?");
  await bo.hasSentAll();
  await changeMessages(bo.page, (message) => ({
    ...message,
    author: { ...message.author, name: longName },
  }));
  await bo.page.setViewportSize({ width: 320, height: 640 });
  await bo.page.reload();
  const row = bo.message("Lunch?");
  await expect(row).toContainText("Delete");
  // How many lines each word needs. More than one means that it was broken.
  const linesOf = await row.locator(".byline").evaluate((byline) => {
    const texts = document.createTreeWalker(byline, NodeFilter.SHOW_TEXT);
    const found: [string, number][] = [];
    while (texts.nextNode()) {
      const node = texts.currentNode as Text;
      for (const word of node.data.matchAll(/[^\s-]+/g)) {
        const range = document.createRange();
        range.setStart(node, word.index);
        range.setEnd(node, word.index + word[0].length);
        const tops = [...range.getClientRects()].map(({ top }) => top);
        found.push([word[0], new Set(tops).size]);
      }
    }
    return found;
  });
  expect(linesOf.length).toBeGreaterThan(3);
  expect(linesOf.filter(([, count]) => count !== 1)).toEqual([]);

  // The buttons have a line of their own, below the text.
  await openMore(row);
  const text = await row.getByText("Lunch?").boundingBox();
  for (const name of ["React", "Edit", "Delete"]) {
    const button = await row.getByRole("button", { name }).boundingBox();
    expect(button?.y ?? 0).toBeGreaterThanOrEqual(
      (text?.y ?? 0) + (text?.height ?? 0),
    );
  }
  await row.getByRole("button", { name: "React" }).tap();
  await expect(row.getByRole("group")).toBeInViewport({ ratio: 1 });
  expect(await sticksOut(bo.page)).toBeLessThanOrEqual(0);
});

test("the names behind a reaction read in order", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  await ana.say("Lunch?");
  await ana.hasSentAll();
  const people = ["نور", "טל", "Bo"].map((name, i) => ({ name, id: `p${i}` }));
  await changeMessages(ana.page, (message) => ({
    ...message,
    reactions: [{ emoji: "👍", people }],
  }));
  await ana.page.reload();
  const row = ana.message("Lunch?");
  await row.getByRole("button", { name: /^👍/ }).hover();
  const who = row.locator(".reaction-who");
  await expect(who).toBeVisible();
  const positions = await who.evaluate(
    (element, names) => {
      const text = element.firstChild as Text;
      return names.map((name) => {
        const range = document.createRange();
        const start = text.data.indexOf(name);
        range.setStart(text, start);
        range.setEnd(text, start + name.length);
        return range.getBoundingClientRect().left;
      });
    },
    ["نور", "טל"],
  );
  expect(positions[0]).toBeLessThan(positions[1] ?? 0);
});

test("all 300 names are available with the keyboard", async ({ open }) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.say("Good news");
  await ana.hasSentAll();
  const people = Array.from({ length: 300 }, (_, i) => ({
    id: `p${i}`,
    name: `Member ${i}`,
  }));
  await changeMessages(ana.page, (message) => ({
    ...message,
    reactions: [{ emoji: "👍", people }],
  }));
  await ana.page.reload();
  const row = ana.message("Good news");
  const list = row.getByRole("list", { name: "Who reacted" });
  for (const width of [1000, 360]) {
    await ana.page.setViewportSize({ width, height: 700 });
    await expect(
      row.getByRole("button", { name: /280 others$/ }),
    ).toBeVisible();
    await row.getByRole("button", { name: "Show all names" }).press("Enter");
    await expect(list).toContainText("and Member 299");
    // The message is the newest, so without scrolling the box to write in would cover the names.
    const top = (await list.boundingBox())?.y ?? 700;
    expect(top).toBeLessThan(350);
    expect(await sticksOut(ana.page)).toBeLessThanOrEqual(0);
    await row.getByRole("button", { name: "Hide names" }).press("Enter");
    await expect(list).toHaveCount(0);
  }
});
