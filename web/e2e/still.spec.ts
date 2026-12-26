import { expect, type Locator } from "@playwright/test";
import { numbered } from "./conversation";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { threadsOf } from "./thread";

// What someone reads stays where it is, whatever others do.

/** A message that is taller than the screen, and the line in its middle. */
const lines = Array.from({ length: 80 }, (_, i) => `line ${i}`);
const tall = lines.join("\n");

/** Where a text is on the screen. The text can be a part of a message. */
const placeOf = (list: Locator, text: string) =>
  list.evaluate((element, wanted) => {
    const texts = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
    while (texts.nextNode()) {
      const node = texts.currentNode as Text;
      const at = node.data.search(new RegExp(`${wanted}$`, "m"));
      if (at < 0) continue;
      const range = document.createRange();
      range.setStart(node, at);
      range.setEnd(node, at + wanted.length);
      return range.getBoundingClientRect().top;
    }
    return Number.NaN;
  }, text);

/** Scrolls until a text is in the middle, and waits until the page has noticed. */
async function read(list: Locator, scroller: Locator, text: string) {
  const top = await placeOf(list, text);
  await scroller.evaluate(async (box, by) => {
    box.scrollBy(0, by - window.innerHeight / 2);
    for (let frame = 0; frame < 2; frame++)
      await new Promise((drawn) => requestAnimationFrame(drawn));
  }, top);
}

/** Uses the page's own buttons without scrolling to them, or needing the pointer. */
const press = (row: Locator, name: string) =>
  row
    .getByRole("button", { name, exact: true })
    .evaluate((button: HTMLButtonElement) => button.click());
async function react(row: Locator, emoji: string) {
  await press(row, "React");
  await press(row, emoji);
}

/** Checks that a text stays in its place while "act" changes something that "seen" shows. */
async function expectStill(
  list: Locator,
  text: string,
  what: string,
  act: () => Promise<void>,
  seen: Locator,
  count = 1,
) {
  const before = await placeOf(list, text);
  await act();
  await expect(seen, what).toHaveCount(count);
  const moved = Math.abs((await placeOf(list, text)) - before);
  expect(moved, `pixels it moved after ${what}`).toBeLessThan(2);
}

test("the text that Ana reads stays still in a channel", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await bo.saveAll([...numbered(bo, 1, 12), tall, ...numbered(bo, 13, 40)]);
  await ana.sees("Bo 40");
  await bo.sees("Bo 40");
  const channel = ana.page.locator(".channel");
  const scroller = ana.page.locator("html");
  const long = (person: Person) =>
    person.page.getByRole("listitem").filter({ hasText: "line 40" });
  const emoji = (row: Locator, one: string) =>
    row.getByRole("button", { name: `${one} Bo` });

  // Ana is in the middle of a message that fills her screen.
  await read(channel, scroller, "line 40");
  const still = (
    what: string,
    act: () => Promise<void>,
    seen: Locator,
    count?: number,
  ) => expectStill(channel, "line 40", what, act, seen, count);
  await still(
    "a reaction to it",
    () => react(long(bo), "👍"),
    emoji(long(ana), "👍"),
  );
  await still(
    "a reaction above it",
    () => react(bo.message("Bo 12"), "👍"),
    emoji(ana.message("Bo 12"), "👍"),
  );
  await still(
    "a reaction below it",
    () => react(bo.message("Bo 13"), "👍"),
    emoji(ana.message("Bo 13"), "👍"),
  );
  await still(
    "taking one back",
    async () => {
      await bo.message("Bo 12").getByRole("button", { name: "👍 You" }).click();
    },
    emoji(ana.message("Bo 12"), "👍"),
    0,
  );
  await still(
    "an edit further up",
    async () => {
      await press(bo.message("Bo 3"), "Edit");
      await bo.page.getByLabel("Edit message").fill("Now\nwith\nmore\nlines");
      await bo.button("Save changes").click();
    },
    ana.message("Now with more lines"),
  );
  await still(
    "a deletion further up",
    async () => {
      await press(bo.message("Bo 4"), "Delete");
      await bo.button("Delete message").click();
    },
    ana.message("Bo 4"),
    0,
  );

  // The same among short messages.
  await read(channel, scroller, "Bo 32");
  for (const text of ["Bo 14", "Bo 40"])
    await expectStill(
      channel,
      "Bo 32",
      `a reaction to ${text}`,
      () => react(bo.message(text), "🎉"),
      emoji(ana.message(text), "🎉"),
    );
});

test("only a new message takes Ana to the end", { tag: "@webkit" }, async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await bo.saveAll(numbered(bo, 1, 25));
  await ana.sees("Bo 25");
  await bo.sees("Bo 25");
  const channel = ana.page.locator(".channel");
  for (const fromEnd of [60, 0]) {
    await ana.page.evaluate(async (pixels) => {
      const page = document.documentElement;
      page.scrollTo(0, page.scrollHeight - window.innerHeight - pixels);
      for (let frame = 0; frame < 2; frame++)
        await new Promise((drawn) => requestAnimationFrame(drawn));
    }, fromEnd);
    const emoji = fromEnd ? "🎉" : "👀";
    await expectStill(
      channel,
      "Bo 22",
      `a reaction, ${fromEnd} pixels from the end`,
      () => react(bo.message("Bo 25"), emoji),
      ana.message("Bo 25").getByRole("button", { name: `${emoji} Bo` }),
    );
  }
  await bo.say("Bye");
  await expect(ana.message("Bye")).toBeInViewport({ ratio: 1 });
  const row = await ana.message("Bye").boundingBox();
  const box = await ana.writeBox.boundingBox();
  expect((row?.y ?? 0) + (row?.height ?? 0)).toBeLessThanOrEqual(box?.y ?? 0);
});

test("the text that Ana reads stays still in a thread", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const anas = threadsOf(ana);
  const bos = threadsOf(bo);
  await bo.say("Lunch?");
  await ana.sees("Lunch?");
  await bos.open("Lunch?");
  await bo.hasSentAll();
  await bo.saveAll([...numbered(bo, 1, 8), tall, ...numbered(bo, 9, 16)]);
  await expect(bos.inThread("Bo 16")).toHaveCount(1);
  await anas.open("Lunch?");
  await expect(anas.inThread("Bo 16")).toBeInViewport();

  await read(anas.body, anas.body, "line 40");
  const long = (threads: typeof anas) =>
    threads.panel.getByRole("listitem").filter({ hasText: "line 40" });
  await expectStill(
    anas.body,
    "line 40",
    "a reaction to it",
    () => react(long(bos), "👍"),
    long(anas).getByRole("button", { name: "👍 Bo" }),
  );
  await expectStill(
    anas.body,
    "line 40",
    "a reaction to the first message",
    () => react(bos.inThread("Lunch?"), "👍"),
    anas.inThread("Lunch?").getByRole("button", { name: "👍 Bo" }),
  );
});

test("ten messages arrive while Ana reads far above", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await bo.saveAll(numbered(bo, 1, 45));
  await ana.sees("Bo 45");
  const channel = ana.page.locator(".channel");
  await read(channel, ana.page.locator("html"), "Bo 10");
  await expectStill(
    channel,
    "Bo 10",
    "ten messages",
    () => bo.saveAll(numbered(bo, 46, 55)),
    ana.message("Bo 55"),
  );
  await expect(ana.message("Bo 55")).not.toBeInViewport();
});
