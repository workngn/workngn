import { expect, type Locator } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openMore } from "./more";

// The box to write in lies over the end of the page, so what stands behind it can't be seen.

/** How many pixels of it the box to write in covers. */
const covered = (part: Locator) =>
  part.evaluate((element) => {
    const box = document.querySelector(".channel .below");
    if (!box) throw new Error("There is no box to write in");
    const { bottom } = element.getBoundingClientRect();
    return Math.max(0, Math.round(bottom - box.getBoundingClientRect().top));
  });

const long = "The checkout page is slow again, and nobody knows why.";

test("the buttons of an edit and a question open above the box to write in", {
  tag: "@webkit",
}, async ({ open }) => {
  const { bo } = await startTeam(open, { phone: true });
  await bo.saveAll(Array.from({ length: 30 }, (_, n) => `Line ${n}. ${long}`));
  await bo.say("The last one");
  await bo.hasSentAll();
  const row = bo.message("The last one");
  await openMore(row);
  await row.getByRole("button", { name: "Edit", exact: true }).click();
  await expect.poll(() => covered(bo.button("Save changes"))).toBe(0);
  await bo.button("Cancel").click();
  await openMore(row);
  await row.getByRole("button", { name: "Delete", exact: true }).click();
  await expect.poll(() => covered(bo.button("Delete message"))).toBe(0);
});

test("whoever is at the newest message stays there when they turn the phone", {
  tag: "@webkit",
}, async ({ open }) => {
  const { bo } = await startTeam(open, { phone: true });
  await bo.saveAll(Array.from({ length: 30 }, (_, n) => `Line ${n}. ${long}`));
  await bo.say("The last one");
  await bo.hasSentAll();
  const last = bo.message("The last one");
  await expect.poll(() => covered(last)).toBe(0);
  const { page } = bo;
  await page.setViewportSize({ width: 839, height: 412 });
  await expect.poll(() => covered(last)).toBe(0);
  await page.setViewportSize({ width: 412, height: 839 });
  await expect.poll(() => covered(last)).toBe(0);

  // Whoever reads older ones isn't taken away from them.
  await page.evaluate(() => scrollTo(0, 0));
  await expect(bo.message(`Line 0. ${long}`)).toBeInViewport();
  await page.setViewportSize({ width: 839, height: 412 });
  await expect(last).not.toBeInViewport();
});

test("the names after @ stay whole on a phone", async ({ open }) => {
  const { bo } = await startTeam(open, { phone: true });
  await bo.page.setViewportSize({ width: 360, height: 740 });
  await bo.writeBox.pressSequentially("@c");
  const option = bo.page.getByRole("option", { name: /channel/ });
  await expect(option).toBeVisible();
  const lines = await option.evaluate((element) => {
    const name = [...element.childNodes].find(
      ({ nodeType, textContent }) =>
        nodeType === Node.TEXT_NODE && textContent === "channel",
    );
    if (!name) throw new Error("The name isn't there");
    const range = document.createRange();
    range.selectNodeContents(name);
    return range.getClientRects().length;
  });
  expect(lines, "lines of the name").toBe(1);
});
