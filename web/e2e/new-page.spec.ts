import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";
import { accountButton, openMenu } from "./menu";
import { signOut } from "./signing";

test("a new page starts at its title", { tag: "@webkit" }, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const places = page.getByRole("banner");

  await places.getByRole("link", { name: "My work" }).click();
  await expect(ana.heading("My work")).toBeFocused();
  await places.getByRole("link", { name: "# general" }).click();
  await expect(ana.heading("# general")).toBeFocused();

  await signOut(page);
  await expect(ana.heading("Sign in")).toBeFocused();
  await page.getByLabel("Email").fill("ana@example.com");
  await page.getByLabel("Password").fill("a few random words");
  await page.keyboard.press("Enter");
  await expect(accountButton(page)).toBeVisible();
  await expect(
    page.getByRole("main").getByRole("heading", { level: 1 }),
  ).toBeFocused();
});

test("the first Tab leads past the menu", { tag: "@webkit" }, async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.reload();
  await expect(ana.writeBox).toBeVisible();
  const address = page.url();
  const skip = page.getByRole("link", { name: "Skip to the page" });
  await page.keyboard.press(tabKey(page));
  await expect(skip).toBeFocused();
  await expect(skip).toBeInViewport();
  await page.keyboard.press("Enter");
  await expect(ana.heading("# general")).toBeFocused();
  expect(page.url()).toBe(address);
  await page.keyboard.press(tabKey(page));
  const inside = () => document.activeElement?.closest("main") !== null;
  expect(await page.evaluate(inside)).toBe(true);
});

test("on a phone, too", { tag: "@webkit" }, async ({ open }) => {
  const { bo } = await startTeam(open, { phone: true });
  await openMenu(bo.page);
  await bo.page.getByRole("link", { name: "My work" }).tap();
  await expect(bo.heading("My work")).toBeFocused();
});
