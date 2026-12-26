import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { signIn, signOut } from "./signing";
import { main, ways } from "./ticketing";

async function fillMenu(ana: Person) {
  const workspace = new URL(ana.page.url()).pathname.split("/")[2];
  for (let i = 1; i < 30; i++) {
    await ana.ask("POST", `/workspaces/${workspace}/channels`, {
      name: `team-${String(i).padStart(2, "0")}`,
    });
  }
  await expect(ways(ana, "Channels").getByRole("link")).toHaveCount(31);
}
const browse = (person: Person) =>
  ways(person, "Channels").getByRole("link", { name: "All channels" }).click();
const groups = ["Channels", "Direct messages", "Projects", "Workspace"];

test("fold with the keyboard, reload and sign out", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await fillMenu(ana);
  const { page, button } = ana;
  const menu = ways(ana, "Channels");
  await menu.getByRole("link", { name: "All channels" }).press("Enter");
  await expect(ana.heading("All channels")).toBeFocused();
  for (const name of groups) {
    await button(name).press("Space");
    await expect(button(name)).toBeFocused();
    await expect(button(name)).toHaveAttribute("aria-expanded", "false");
  }
  await page.reload();
  for (const name of groups)
    await expect(button(name)).toHaveAttribute("aria-expanded", "false");
  await expect(menu.getByRole("link")).toHaveText(["All channels"]);
  for (const name of ["All direct messages", "All projects"])
    await expect(page.getByRole("link", { name })).toBeVisible();
  await bo.say("Hello");
  const general = menu.getByRole("link", { name: "# general New" });
  await expect(general).toBeVisible();
  await general.press("Enter");
  await ana.sees("Hello");
  await expect(
    menu.getByRole("link", { name: "# general", exact: true }),
  ).toBeVisible();
  await page.getByText("Channel settings").click();
  await page.getByLabel("Notifications").selectOption("Muted");
  await expect(menu.getByRole("link", { name: /Muted/ })).toBeVisible();
  await browse(ana);
  await bo.say("Quiet");
  await bo.hasSentAll();
  await page.reload();
  await expect(menu.getByRole("link")).toHaveText(["All channels"]);
  await signOut(page);
  await signIn(page, "ana");
  for (const name of groups)
    await expect(button(name)).toHaveAttribute("aria-expanded", "true");
  await expect(menu.getByRole("link", { name: /Muted/ })).toBeVisible();
});

test("only the menu scrolls when it is longer than the window", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const extra = () =>
    page.evaluate(() => {
      const { scrollHeight, clientHeight } = document.documentElement;
      return scrollHeight - clientHeight;
    });
  await page.setViewportSize({ width: 1100, height: 600 });
  await page.reload();
  await expect(ana.heading("# general")).toBeVisible();
  expect.soft(await extra(), "a low window").toBe(0);
  await fillMenu(ana);
  await page.setViewportSize({ width: 1100, height: 900 });
  expect.soft(await extra(), "many channels").toBe(0);
  await page.setViewportSize({ width: 1100, height: 600 });
  const account = page.getByRole("button", { name: /Ana.*, your account/ });
  await account.scrollIntoViewIfNeeded();
  await expect(account).toBeInViewport({ ratio: 1 });
  expect(await page.evaluate(() => scrollY)).toBe(0);
});

test("reach a hidden message and jump to the last channel", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await fillMenu(ana);
  const { page } = ana;
  await page.setViewportSize({ width: 1200, height: 700 });
  await page.getByRole("link", { name: "My work" }).click();
  await browse(bo);
  await main(bo).getByRole("link", { name: "# team-29" }).click();
  await bo.button("Join channel").click();
  await expect(bo.page.getByLabel("Message #team-29")).toBeVisible();
  await bo.saveAll(["At the end"]);
  const last = ways(ana, "Channels").getByRole("link", { name: /# team-29/ });
  await expect(last).not.toBeInViewport();
  await ana.button("1 new below").press("Enter");
  await expect(last).toBeFocused();
  await expect(last).toBeInViewport({ ratio: 1 });
  await expect(ana.button("1 new below")).toHaveCount(0);
  await ways(bo, "Channels")
    .getByRole("link", { name: /# general/ })
    .click();
  await bo.say("At the start");
  await ana.button("1 new above").click();
  await expect(
    ways(ana, "Channels").getByRole("link", { name: "# general New" }),
  ).toBeFocused();
  await page.keyboard.press("ControlOrMeta+k");
  const field = page
    .getByRole("dialog", { name: "Jump to" })
    .getByRole("combobox");
  await field.fill("team-29");
  await field.press("Enter");
  await expect(ana.heading("# team-29")).toBeVisible();
  await expect(last).toBeInViewport({ ratio: 1 });
});

test("join, return and lose a search result while typing", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await fillMenu(ana);
  await browse(bo);
  const { page } = bo;
  await expect(bo.heading("All channels")).toBeVisible();
  const address = page.url();
  const field = page.getByLabel("Find a channel");
  const choice = main(bo).getByLabel("Show", { exact: true });
  await field.fill("#TÉAM_2");
  await choice.selectOption({ label: "Not joined (10)" });
  const row = main(bo).getByRole("link", { name: "# team-27" });
  await main(bo)
    .getByRole("button", { name: /Join #\s*team-27/ })
    .press("Enter");
  await expect(row).toBeFocused();
  await expect(main(bo).getByRole("listitem")).toHaveCount(10);
  await row.press("Enter");
  await expect(bo.heading("# team-27")).toBeVisible();
  await page.goBack();
  await expect(row).toBeFocused();
  await expect(row).toBeInViewport();
  await expect(field).toHaveValue("#TÉAM_2");
  await expect(choice.locator("option:checked")).toHaveText("Not joined (9)");
  expect(page.url()).toBe(address);
  const workspace = new URL(address).pathname.split("/")[2];
  await ana.ask("POST", `/workspaces/${workspace}/channels`, {
    name: "team-20-extra",
  });
  await expect(main(bo).getByRole("listitem")).toHaveCount(11);
  await expect(row).toBeFocused();
  await expect(row).toBeInViewport();
  await field.fill("team-29");
  await expect(row).toHaveCount(0);
  await expect(main(bo).getByRole("link", { name: "# team-29" })).toBeVisible();
  await ways(ana, "Channels").getByRole("link", { name: "# team-29" }).click();
  await ana.page.getByRole("link", { name: "Show people" }).click();
  await ana.button("Make channel private").click();
  await ana.button("Make channel private").click();
  await expect(main(bo).getByText("No channels found.")).toBeVisible();
  await expect(field).toBeFocused();
  await expect(choice.locator("option")).toHaveText([
    "All (0)",
    "Not joined (0)",
    "Joined (0)",
  ]);
  await field.fill("team-28");
  await choice.selectOption({ label: "Joined (0)" });
  await expect(bo.button("Clear filters")).toBeVisible();
  await expect(bo.button("Create #team-28")).toHaveCount(0);
  await choice.selectOption({ label: "Not joined (1)" });
  await field.fill("#another");
  await bo.button("Create #another").click();
  await expect(page.getByLabel("Name", { exact: true })).toHaveValue("another");
  await bo.button("Cancel").click();
  await bo.button("Clear filters").click();
  await expect(field).toBeFocused();
  await expect(main(bo).getByRole("listitem")).toHaveCount(30);
});

test("folded headings fit on a phone", { tag: "@webkit-first" }, async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await fillMenu(ana);
  const { page, button } = bo;
  await page.setViewportSize({ width: 320, height: 640 });
  await openMenu(page);
  // The first heading stays under the finger, so a second tap opens it again.
  const before = await button("Channels").boundingBox();
  await button("Channels").tap();
  expect((await button("Channels").boundingBox())?.y).toBe(before?.y);
  for (const name of groups.slice(1)) await button(name).tap();
  await page.reload();
  await openMenu(page);
  for (const name of groups) {
    await expect(button(name)).toBeInViewport({ ratio: 1 });
    expect((await button(name).boundingBox())?.height).toBeGreaterThanOrEqual(
      44,
    );
  }
  const list = page.locator(".menu-scroll");
  expect(await list.evaluate((box) => box.scrollWidth - box.clientWidth)).toBe(
    0,
  );
  await browse(bo);
  await page.getByLabel("Find a channel").fill("a".repeat(80));
  await expect(bo.button(`Create #${"a".repeat(80)}`)).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    320,
  );
});

test("a named mention brings a muted channel back into a folded group", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await bo.page.getByText("Channel settings").click();
  await bo.page.getByLabel("Notifications").selectOption("Muted");
  await expect(bo.page.getByText("Saved.")).toBeVisible();
  await browse(bo);
  await bo.button("Channels").press("Enter");
  const general = ways(bo, "Channels").getByRole("link", { name: /general/ });
  await expect(general).toHaveCount(0);
  await ana.writeBox.pressSequentially("Thanks @b");
  await expect(ana.page.getByRole("option", { name: /Bo$/ })).toBeVisible();
  await ana.writeBox.press("Enter");
  await expect(ana.writeBox).toHaveValue("Thanks @Bo ");
  await ana.writeBox.press("Enter");
  await expect(general).toHaveAccessibleName(/Mentions you/);
  await expect(general).toContainText("Muted");
  await bo.page.getByRole("link", { name: /^Inbox 1/ }).click();
  await bo.page.getByRole("button", { name: /^Mark as done/ }).click();
  await expect(general).toHaveCount(0);
  await bo.button("Channels").press("Enter");
  await expect(general).toHaveAccessibleName(/Muted/);
  await expect(general).not.toHaveAccessibleName(/New|Mentions you/);
});
