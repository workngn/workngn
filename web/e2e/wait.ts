import {
  expect,
  type Locator,
  type Page,
  type Response,
} from "@playwright/test";
import type { Person } from "./person";
import { threadsOf } from "./thread";

/** Scroll and resize listeners run before painting. Measure on the following frame. */
export function afterPaint(page: Page) {
  return page.evaluate(
    () =>
      new Promise<void>((done) =>
        requestAnimationFrame(() => requestAnimationFrame(() => done())),
      ),
  );
}

/**
 * Turns the wheel, and waits until the page stands still again. It starts to move only after a
 * while, and at the end not at all.
 */
export async function wheel(page: Page, distance: number) {
  const before = await page.evaluate(() => scrollY);
  await page.mouse.wheel(0, distance);
  await page.waitForFunction(
    ({ from, by }) =>
      by < 0
        ? scrollY < from
        : scrollY > from ||
          scrollY + innerHeight >= document.documentElement.scrollHeight - 1,
    { from: before, by: distance },
  );
  await page.evaluate(async () => {
    for (let last = Number.NaN, still = 0; still < 3; ) {
      await new Promise((done) => requestAnimationFrame(done));
      still = scrollY === last ? still + 1 : 0;
      last = scrollY;
    }
  });
}

/**
 * Lets a held answer go, and waits until the page has done with it whatever it does. After the
 * answer, the page asks the server for something else, three times in a row. When all that is back,
 * what the page did with the held answer has happened, also a request that it shouldn't have sent,
 * and what followed from that.
 */
export async function afterAnswer(
  page: Page,
  answer: Promise<Response>,
  release: () => void,
) {
  release();
  await (await answer).finished();
  for (let i = 0; i < 3; i++)
    await page.evaluate(() =>
      fetch("/api/v1/health", { cache: "no-store" }).then((reply) =>
        reply.text(),
      ),
    );
  await afterPaint(page);
}

/** Live changes arrive in order. Wait for the next message, or its unread mark. */
export async function afterMessage(
  writer: Person,
  reader: Person,
  text: string,
  where: "channel" | "thread" | Locator = "channel",
) {
  if (where === "thread") {
    await threadsOf(writer).reply(text);
    await expect(threadsOf(reader).inThread(text)).toHaveCount(1);
  } else {
    await writer.say(text);
    if (where === "channel") await reader.sees(text);
    else await expect(where).toBeVisible();
  }
}

/** Read marks can wait a second. No message confirms an absent mark or ends the
 * first second in which a late mark may still move the list. */
export async function pastReadWindow(page: Page) {
  await page.waitForTimeout(1500);
}
