import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";

test("Bo hears everything from a channel, and then mutes it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  const row = page // in the menu, because "All channels" lists it too
    .locator(".sidebar")
    .getByRole("link", { name: /^# general/ });
  const inbox = page.getByRole("link", { name: /^Inbox/ });
  const choice = page.getByLabel("Notifications");
  const away = () => inbox.click();

  // The keyboard is enough.
  const settings = page.getByText("Channel settings");
  await settings.focus();
  await page.keyboard.press("Enter");
  await expect(choice).toHaveValue("mentions");
  await choice.selectOption("All messages");
  await expect(page.getByText("Saved.")).toBeVisible();

  await away();
  await ana.say("Lunch is here");
  await ana.hasSentAll();
  await expect(inbox).toHaveAccessibleName("Inbox 1 waiting for you");
  await expect(row).toHaveAccessibleName(/New/);
  // Reading the channel clears it.
  await page.getByRole("link", { name: "Open channel from Ana" }).click();
  await expect(bo.heading("# general")).toBeVisible(); // the inbox has the same words
  await bo.sees("Lunch is here");
  await expect(inbox).toHaveAccessibleName("Inbox");

  await settings.click();
  await choice.selectOption("Muted");
  await expect(row).toHaveAccessibleName(/Muted/);
  await away();
  await ana.say("<@channel> Cake too");
  await ana.say("The last piece");
  await ana.hasSentAll();
  // Something later reaches him, so the ones before would have too.
  await ana.page.getByRole("link", { name: "All channels" }).first().click();
  await ana.button("Create channel").click();
  await ana.page.getByLabel("Name").fill("plans");
  await ana.button("Create channel").click();
  await page.getByRole("link", { name: "All channels" }).first().click();
  await expect(page.getByRole("link", { name: "# plans" })).toBeVisible();
  await expect(inbox).toHaveAccessibleName("Inbox");
  await expect(row).not.toHaveAccessibleName(/New/);

  // The choice is his, on every page of his, and Ana sees nothing of it.
  await page.reload();
  await expect(row).toHaveAccessibleName(/Muted/);
  await expect(
    ana.page.getByRole("link", { name: /^# general/ }),
  ).not.toHaveAccessibleName(/Muted/);
});
