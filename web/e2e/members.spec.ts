import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";

test("nothing covers a new invite link", { tag: "@webkit" }, async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.button("Create invite link").click();

  const link = await ana.page.getByLabel("New invite link").boundingBox();
  const hint = await ana.page.getByText("Copy it now.").boundingBox();
  if (!link || !hint) throw new Error("The link or its hint is gone");
  expect(hint.y, "the hint starts below the link").toBeGreaterThanOrEqual(
    link.y + link.height,
  );
});

test("an owner downloads an export", async ({ open }) => {
  const { ana } = await startTeam(open);
  await ana.page.getByRole("link", { name: "Workspace settings" }).click();
  const download = ana.page.waitForEvent("download");
  await ana.page.getByRole("link", { name: "Download export" }).click();
  const file = await download;
  expect(file.suggestedFilename()).toMatch(/^Acme export [\d-]+\.zip$/);
  expect(await file.failure()).toBeNull();
});

test("Ana removes Bo with the keyboard", { tag: "@webkit" }, async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { keyboard } = ana.page;
  await ana.page.getByRole("link", { name: "Members" }).click();
  const remove = ana.button("Remove Bo");
  const keep = ana.button("Keep Bo");

  await ana.button("Create invite link").click();
  await expect(ana.page.getByLabel("New invite link")).toBeVisible();

  // The question starts on the safe answer. Escape closes it, and the focus goes back.
  await remove.focus();
  await keyboard.press("Enter");
  await expect(keep).toBeFocused();
  await keyboard.press("Escape");
  await expect(keep).toHaveCount(0);
  await expect(remove).toBeFocused();

  await keyboard.press("Enter");
  await expect(keep).toBeFocused();
  await keyboard.press(`Shift+${tabKey(ana.page)}`);
  await expect(remove).toBeFocused();
  await keyboard.press("Enter");
  await expect(ana.page.getByText("You removed Bo.")).toBeVisible();
  await expect(ana.heading("Members")).toBeFocused();
  await expect(ana.page.locator(".members > li")).toHaveCount(1); // the invite link has a list too
  // Bo may still have a link, so none of them works any more.
  await expect(ana.page.getByLabel("New invite link")).toHaveCount(0);
  await expect(ana.heading("Invite links")).toHaveCount(0);
  await expect(bo.heading("You can't open this workspace")).toBeVisible();
});

test("a lost reply leaves the invite link in doubt", {
  tag: "@webkit",
}, async ({ open }) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const { page } = ana;
  await page.getByRole("link", { name: "Members" }).click();
  await ana.button("Create invite link").click();
  const cancel = page.getByRole("button", { name: /^Cancel link:/ });
  await page.route("**/invitations/*", (route) => route.abort());
  await cancel.press("Enter");
  await expect(ana.heading("Invite links")).toBeVisible();
  await expect(page.getByRole("alert")).toHaveText(
    "No reply from the server. The invite link may still work. Reload the page. If the link is still listed, cancel it again.",
  );
});
