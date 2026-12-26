import { expect, type Locator } from "@playwright/test";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";
import { accountButton, openMenu } from "./menu";
import { signOut } from "./signing";
import { startProject } from "./ticketing";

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

test("links in the page take the keyboard to the next title", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  const { page } = bo;
  const tab = tabKey(page);
  const main = page.getByRole("main");
  const menu = page.getByRole("banner");

  async function follow(link: Locator, title: string, key = tab) {
    await expect(link).toBeVisible();
    for (let i = 0; i < 30; i++) {
      if (await link.evaluate((it) => it === document.activeElement)) break;
      await page.keyboard.press(key);
    }
    await expect(link).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(bo.heading(title)).toBeFocused();
  }

  await page.reload();
  await expect(bo.writeBox).toBeVisible();
  await follow(menu.getByRole("link", { name: /^Inbox/ }), "Inbox");
  await follow(main.getByRole("link", { name: "Done items" }), "Done");
  await follow(main.getByRole("link", { name: "Back to the inbox" }), "Inbox");
  await follow(
    main.getByRole("link", { name: "Notification settings" }),
    "Notifications",
  );
  await follow(
    menu.getByRole("link", { name: "All projects" }),
    "All projects",
    `Shift+${tab}`,
  );
  await follow(main.getByRole("link", { name: /PAY Checkout/ }), "Checkout");
  await page.keyboard.press(tab);
  expect(await main.evaluate((it) => it.contains(document.activeElement))).toBe(
    true,
  );
});
