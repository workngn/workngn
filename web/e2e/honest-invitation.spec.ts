import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";

test("an invite link says who made it, and Members says that only this computer can open it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  await page.getByRole("link", { name: "Members" }).click();
  const warning = page.getByText(
    "Only this computer can open a link made here",
  );
  await expect(warning).toBeVisible(); // before there is a link
  await ana.button("Create invite link").click();
  const link = await page.getByLabel("New invite link").inputValue();

  const invited = "Ana invited you to Acme.";
  const cem = await open("Cem");
  await cem.page.goto(link);
  await expect(cem.heading("Join Acme")).toBeVisible();
  await expect(cem.page.getByText(invited)).toBeVisible();

  // Bo is signed in, and sees it too.
  await bo.page.goto(link);
  await expect(bo.heading("Join Acme")).toBeVisible();
  await expect(bo.page.getByText(invited)).toBeVisible();

  // A link that was cancelled says nothing about Ana or Acme.
  await page
    .getByRole("button", { name: /^Cancel link/ })
    .first()
    .click();
  await expect(page.getByLabel("New invite link")).toHaveCount(0);
  await cem.page.reload();
  await expect(cem.heading("This link has ended")).toBeVisible();
  await expect(cem.page.getByRole("main")).not.toContainText(/Ana|Acme/);
});
