import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";

const sentence = "We plan the shop here. Start with # general.";

test("after naming a workspace, a sentence goes with the invite link and into # general", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  // The tests run at an address that the page isn't offered at, so this opens it directly.
  await page.goto(
    `${new URL(page.url()).pathname.replace(/\/c\/.*/, "")}/invite`,
  );
  await expect(ana.heading("Invite people")).toBeVisible();
  await page.getByLabel("What should they know first?").fill(sentence);
  await ana.button("Copy link").click();
  const link = await page.getByLabel("New invite link").inputValue();
  await expect(
    page.getByText(/^(Copied\.|Your browser blocked copying\.)/),
  ).toBeVisible();
  await ana.button("Go on").click();
  await expect(ana.heading("Example: small shop")).toBeVisible();

  // Cem reads it before anything else.
  const cem = await open("Cem");
  await cem.page.goto(link);
  await expect(cem.heading("Join Acme")).toBeVisible();
  await expect(cem.page.getByText("Ana invited you to Acme.")).toBeVisible();
  // With her name in front, so that nobody takes it for words of Workngn.
  await expect(cem.page.getByText(sentence).locator("..")).toHaveText(
    `Ana writes: “${sentence}”`,
  );

  await cem.joinWith(link, "Acme");
  const said = cem.page.locator("main").getByText(sentence);
  await expect(said).toHaveCount(1);
});

test("the page can be skipped, a sentence is never needed, and members don't see it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const base = new URL(ana.page.url()).pathname.replace(/\/c\/.*/, "");
  await ana.page.goto(`${base}/invite`);
  await ana.button("Not now").click();
  await expect(ana.heading("Example: small shop")).toBeVisible();
  // Members read who can do it instead.
  await bo.page.goto(`${base}/invite`);
  await expect(bo.heading("Members")).toBeVisible();
  await expect(bo.page.getByText("Ana can invite people")).toBeVisible();
  await bo.page.goto(`${base}/settings`);
  await expect(bo.heading("Workspace settings")).toBeVisible();
  await expect(bo.page.getByRole("main")).toContainText(
    /Only owners of Acme can rename, export or delete it.*Ask Ana\./,
  );
  await expect(bo.button("Rename workspace")).toHaveCount(0);

  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.button("Create invite link").click();
  const link = await ana.page.getByLabel("New invite link").inputValue();
  const cem = await open("Cem");
  await cem.joinWith(link, "Acme");
  await expect(cem.heading("# general")).toBeVisible();
  await expect(cem.page.locator(".invited-welcome")).toHaveCount(0);
});

test("the 200th character of an invitation can be an emoji", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.goto(
    `${new URL(page.url()).pathname.replace(/\/c\/.*/, "")}/invite`,
  );
  const field = page.getByLabel("What should they know first?");
  const full = `${"a".repeat(199)}🙂`;
  await field.fill(`${full}x`);
  await expect(field).toHaveValue(full);
  await field.press("Home");
  await field.press("b");
  await expect(field).toHaveValue(full);
});
