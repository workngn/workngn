import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openAccount } from "./menu";
import { startProject, title } from "./ticketing";

test("find shortcuts and turn plain keys off on this device", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const { keyboard } = page;
  const help = page.getByRole("dialog", { name: "Keyboard shortcuts" });
  await ana.writeBox.focus();
  await keyboard.type("gi gm c a s p l i /?");
  await expect(ana.writeBox).toHaveValue("gi gm c a s p l i /?");
  await ana.writeBox.fill("");
  await ana.button("Jump to…").focus();
  const before = page.url();
  await keyboard.press("Shift+Slash");
  for (const name of ["Everywhere", "Conversations", "Tickets", "Writing"])
    await expect(help.getByRole("heading", { name })).toBeVisible();
  await keyboard.press("g");
  await keyboard.press("i");
  await expect(help).toBeVisible();
  await expect(page).toHaveURL(before);
  await help.getByRole("checkbox").uncheck();
  await keyboard.press("Escape");
  await expect(help).toHaveCount(0);
  // A closed window takes its step out of the history a moment later. That would stop the reload.
  await expect
    .poll(() => page.evaluate(() => !!history.state?.overPage))
    .toBe(false);
  await page.reload();
  await ana.button("Jump to…").focus();
  await keyboard.press("Shift+Slash");
  await expect(help).toHaveCount(0);
  await keyboard.press("ControlOrMeta+k");
  await expect(page.getByRole("dialog", { name: "Jump to" })).toBeVisible();
  await keyboard.press("Escape");
  await page.setViewportSize({ width: 360, height: 640 });
  await openAccount(page);
  await ana.button("Keyboard shortcuts").press("Enter");
  await expect(help.getByRole("checkbox")).not.toBeChecked();
  await help.getByRole("checkbox").check();
  await keyboard.press("Escape");
  await expect(help).toHaveCount(0);
  await keyboard.press("Escape");
  await expect(ana.button("Keyboard shortcuts")).toHaveCount(0);
  await keyboard.press("Escape");
  await keyboard.press("/");
  await expect(page.getByLabel("Search", { exact: true })).toBeFocused();
});

test("G leads to Inbox and My work, and ticket keys act on the open ticket", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const { keyboard } = page;
  await ana.button("Jump to…").focus();
  await keyboard.press("g");
  await keyboard.press("i");
  await expect(ana.heading("Inbox")).toBeVisible();
  await keyboard.press("g");
  await keyboard.press("m");
  await expect(ana.heading("My work")).toBeVisible();
  await startProject(ana);
  await ana.button("Close").click();
  await ana.button("Create ticket").press("c");
  await expect(title(ana)).toBeFocused();
  await keyboard.type("gi c a s p l i /?");
  await expect(title(ana)).toHaveValue("gi c a s p l i /?");
  await title(ana).fill("Cards fail");
  await ana.button("Create ticket").click();
  const heading = ana.heading("Cards fail");
  await expect(heading).toBeFocused();
  const take = ana.button("Assign to me");
  await expect(take).toBeVisible();
  await heading.dispatchEvent("keydown", { key: "i", isComposing: true });
  await expect(take).toBeVisible();
  await keyboard.press("i");
  await expect(
    page.getByLabel("Assignee").locator("option:checked"),
  ).toHaveText("Ana");
  await expect(heading).toBeFocused();
  for (const [key, label] of [
    ["a", "Assignee"],
    ["s", "Status"],
    ["p", "Priority"],
  ] as const) {
    await heading.press(key);
    await expect(page.getByLabel(label)).toBeFocused();
    await expect(page.getByLabel(label)).toHaveAttribute(
      "aria-keyshortcuts",
      key.toUpperCase(),
    );
  }
  await expect(page.locator("summary[aria-keyshortcuts=L]")).toBeVisible();
  await heading.press("l");
  await expect(page.getByText("This project has no labels yet.")).toBeVisible();
  await keyboard.press("Escape");
  await expect(page.getByText("This project has no labels yet.")).toHaveCount(
    0,
  );
});

test("a page that was already on its way takes neither the window nor the G away", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  /** Clicks in the menu and presses the key in the same moment, so the page can only arrive after it. */
  const leaveAndPress = (to: string, key: string) =>
    page.evaluate(
      ([to, key]) => {
        document
          .querySelector<HTMLElement>(`.sidebar a[href$="${to}"]`)
          ?.click();
        document.body.dispatchEvent(
          new KeyboardEvent("keydown", { key, bubbles: true }),
        );
      },
      [to, key] as const,
    );
  const help = page.getByRole("dialog", { name: "Keyboard shortcuts" });
  await leaveAndPress("/inbox", "?");
  await expect(page).toHaveTitle(/^Inbox/);
  await expect(help).toBeVisible();
  await page.goBack(); // closes only the window
  await expect(help).toHaveCount(0);
  await expect(page).toHaveTitle(/^Inbox/);
  await page.goBack();
  await expect(page).toHaveTitle(/^#general/);

  await leaveAndPress("/inbox", "g");
  await expect(page).toHaveTitle(/^Inbox/);
  await page.keyboard.press("m");
  await expect(ana.heading("My work")).toBeVisible();
});

test("unread keys find a channel and Escape leaves drafts alone", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  const unread = page.getByRole("link", { name: "# general New" });
  for (const direction of ["Down", "Up"]) {
    await page.getByRole("link", { name: "All channels" }).click();
    await ana.saveAll(
      Array.from(
        { length: 12 },
        (_, i) => `${direction} ${i}\nsecond line\nthird line\nlast line`,
      ),
    );
    await expect(unread).toBeVisible();
    await unread.press(`Alt+Shift+Arrow${direction}`);
    await expect(bo.heading("# general")).toBeVisible();
    await expect(bo.writeBox).toBeFocused();
    await bo.writeBox.fill("still writing");
    await bo.writeBox.press("Escape");
    await expect(unread).toBeVisible();
    await bo.writeBox.fill("");
    // Escape only closes what is open. It doesn't mark as read too.
    await page.getByRole("link", { name: "Show people" }).click();
    const people = bo.heading("People in #general");
    await expect(people).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(people).toHaveCount(0);
    await bo.button("Jump to…").press("Shift+Slash");
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(unread).toBeVisible();
    await bo.writeBox.press("Escape");
    await expect(unread).toHaveCount(0);
    await expect(bo.writeBox).toBeFocused();
  }
});

test("C opens the board form only while its home channel allows changes", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  const board = ana.page.getByRole("link", { name: "Board", exact: true });
  await board.click();
  const create = ana.button("Create ticket");
  await expect(create).toHaveAttribute("aria-keyshortcuts", "C");
  await create.press("c");
  const titleField = ana.page.getByLabel("New ticket in Todo");
  await expect(titleField).toBeFocused();
  await titleField.press("Escape");
  await expect(titleField).toHaveCount(0);
  await bo.page.getByRole("link", { name: "All channels" }).click();
  await bo.page.getByRole("link", { name: "# shop" }).first().click();
  await bo.page.getByText("Channel settings").click();
  await bo.button("Archive channel").click();
  await bo.button("Archive channel").click();
  await expect(ana.page.getByRole("main")).toContainText(
    "nobody can change these tickets",
  );
  await board.press("c");
  await expect(create).toHaveCount(0);
  await expect(titleField).toHaveCount(0);
});
