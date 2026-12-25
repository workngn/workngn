import { expect, type Locator } from "@playwright/test";
import { numbered } from "./conversation";
import { startTeam, test } from "./journey";
import { moreOf, openMore } from "./more";

const react = (row: Locator) =>
  row.getByRole("button", { name: "React", exact: true });
const topOf = async (row: Locator) => (await row.boundingBox())?.y ?? 0;

/** Taps something, and checks that a message stays in its place meanwhile. */
async function tapStill(row: Locator, tap: () => Promise<void>, seen: Locator) {
  await row.page().waitForTimeout(100); // the scrolling before it has ended
  const before = await topOf(row);
  await tap();
  await expect(seen).toBeVisible();
  const moved = Math.abs((await topOf(row)) - before);
  expect(moved, "pixels it moved").toBeLessThan(2);
}

test("on a phone, one small button opens the buttons of a message", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const { page } = bo;
  await ana.saveAll(numbered(ana, 1, 25));
  await bo.sees("Ana 25");
  const [one, two, last] = ["Ana 14", "Ana 17", "Ana 25"].map((text) =>
    bo.message(text),
  ) as [Locator, Locator, Locator];
  await expect(last).toBeInViewport({ ratio: 1 });
  await expect(react(one)).toBeHidden();
  await expect(moreOf(one)).toHaveAccessibleName("More for Ana's message");
  const size = await moreOf(one).boundingBox();
  expect(Math.min(size?.width ?? 0, size?.height ?? 0)).toBeGreaterThan(43);

  // Only one is open, and the message that Bo taps stays where it is.
  await tapStill(one, () => openMore(one), react(one));
  await tapStill(two, () => openMore(two), react(two));
  await expect(react(one)).toBeHidden();
  await expect(moreOf(two)).toHaveAttribute("aria-expanded", "true");
  await bo.message("Ana 16").getByText("Ana 16").tap();
  await expect(react(two)).toBeHidden();

  // The lines are closer together than a finger is wide. A little too low is still this one.
  const dots = await moreOf(two).locator("svg").boundingBox();
  if (!dots) throw new Error("It isn't there");
  await page.touchscreen.tap(
    dots.x + dots.width / 2,
    dots.y + dots.height / 2 + 9,
  );
  await expect(react(two)).toBeVisible();

  // The last message has its buttons above the box to write in. Escape closes them.
  await openMore(last);
  await expect(react(last)).toBeInViewport({ ratio: 1 });
  const box = await page.locator(".channel .below").boundingBox();
  const button = await react(last).boundingBox();
  expect((button?.y ?? 0) + (button?.height ?? 0)).toBeLessThanOrEqual(
    box?.y ?? 0,
  );
  await page.keyboard.press("Escape");
  await expect(react(last)).toBeHidden();
  await expect(moreOf(last)).toBeFocused();

  // Whoever has chosen an emoji is done.
  await openMore(one);
  await react(one).tap();
  await one.getByRole("button", { name: "👍", exact: true }).tap();
  await expect(one.getByRole("button", { name: "👍 You" })).toBeVisible();
  await expect(react(one)).toBeHidden();
});

test("a computer with a mouse and a touch screen has both ways", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.saveAll(numbered(ana, 1, 3));
  const row = bo.message("Ana 2");
  await row.hover();
  await expect(react(row)).toHaveCSS("opacity", "1");
  await expect(moreOf(row)).toBeHidden();

  // Playwright's own touch screen can't hover any more, so this only says that a finger came.
  const touch = () =>
    row.dispatchEvent("pointerdown", { pointerType: "touch" });
  await tapStill(row, touch, moreOf(row));
  await expect(react(row)).toBeHidden();
  await moreOf(row).evaluate((button: HTMLButtonElement) => button.click());
  await expect(react(row)).toBeVisible();

  await bo.message("Ana 3").hover();
  await expect(moreOf(row)).toBeHidden();

  // A narrow window has no room for them, also with a mouse.
  const other = bo.message("Ana 1");
  await bo.page.setViewportSize({ width: 390, height: 700 });
  await other.hover();
  await expect(react(other)).toBeHidden();
  await moreOf(other).click();
  await expect(react(other)).toBeVisible();
  await expect(
    other.getByRole("toolbar").locator("a, button").first(),
  ).toHaveText("Reply");
  await bo.page.setViewportSize({ width: 1280, height: 700 });
  await expect(moreOf(other)).toBeHidden();
});
