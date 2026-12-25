import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { accountButton, openMenu } from "./menu";

test("on a laptop the whole menu is in view, and the person's name opens the rest", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.setViewportSize({ width: 1280, height: 800 });
  const signOut = ana.button("Sign out");
  const colors = page.getByLabel("Colors");
  await expect(accountButton(page)).toBeVisible();
  await expect(signOut).toHaveCount(0);

  // Nothing hides under the foot or above the top.
  await page.reload();
  await expect(
    page.getByRole("link", { name: "Workspace settings" }),
  ).toBeVisible();
  const hidden = await page
    .locator(".sidebar")
    .evaluate((menu) => menu.scrollHeight - menu.clientHeight);
  expect(hidden).toBe(0);

  // With the keyboard: open, choose, and Escape leads back.
  await accountButton(page).focus();
  await page.keyboard.press("Enter");
  await expect(signOut).toBeVisible();
  await page.keyboard.press("Tab");
  await expect(colors).toBeFocused();
  await colors.selectOption("Dark");
  await page.keyboard.press("Escape");
  await expect(signOut).toHaveCount(0);
  await expect(accountButton(page)).toBeFocused();

  // A click elsewhere closes it, and so does going to another place.
  await accountButton(page).click();
  await ana.heading("# general").click();
  await expect(signOut).toHaveCount(0);
  await accountButton(page).click();
  await page.getByRole("link", { name: "Members" }).click();
  await expect(signOut).toHaveCount(0);
});

test("on a phone, Escape closes the person's part before the menu", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  await page.setViewportSize({ width: 360, height: 640 });
  await openMenu(page);
  await accountButton(page).click();
  await expect(bo.button("Sign out")).toBeInViewport();
  await page.keyboard.press("Escape");
  await expect(bo.button("Sign out")).toHaveCount(0);
  await expect(accountButton(page)).toBeInViewport();
  await page.keyboard.press("Escape");
  await expect(accountButton(page)).not.toBeInViewport();
});
