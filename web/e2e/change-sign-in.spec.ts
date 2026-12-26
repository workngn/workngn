import { mkdirSync } from "node:fs";
import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { accountButton, openMenu } from "./menu";

const pictures = process.env.PICTURES;
const old = "some other random words"; // as in joinWith

test("Bo changes his email address and his password", {
  tag: "@webkit",
}, async ({ open }) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  if (pictures) mkdirSync(pictures, { recursive: true });
  const phone = await open("Bo");
  await phone.signIn(old);

  await openMenu(page);
  await accountButton(page).click();
  await page.getByRole("link", { name: "Change email or password" }).click();
  await expect(bo.heading("Email address and password")).toBeVisible();
  if (pictures) {
    await page.screenshot({
      path: `${pictures}/change-sign-in.png`,
      fullPage: true,
    });
    await page.setViewportSize({ width: 390, height: 900 });
    await expect(accountButton(page)).not.toBeInViewport();
    await page.screenshot({
      path: `${pictures}/change-sign-in-narrow.png`,
      fullPage: true,
    });
    await page.setViewportSize({ width: 1280, height: 720 });
  }
  const form = (button: string) =>
    page.locator("form").filter({ has: bo.button(button) });

  // The address of somebody else is refused, without a word about them.
  const email = form("Change email address");
  await email.getByLabel("New email address").fill("ana@example.com");
  await email.getByLabel("Current password").fill(old);
  await bo.button("Change email address").click();
  await expect(email.getByRole("alert")).toHaveText(
    "You can't use this email address here. Try another one.",
  );
  await email.getByLabel("New email address").fill("bo@example.org");
  await bo.button("Change email address").click();
  await expect(page.getByText("Email address changed.")).toBeVisible();
  await expect(accountButton(page)).toContainText("bo@example.org");
  await expect(email.getByLabel("Current password")).toHaveValue("");
  await expect(bo.button("Change email address")).toBeFocused();

  const password = form("Change password");
  await password.getByLabel("New password").fill("a brand new password");
  await password.getByLabel("Current password").fill("something else");
  await bo.button("Change password").click();
  await expect(password.getByRole("alert")).toHaveText(
    "That isn't your password.",
  );
  await password.getByLabel("Current password").fill(old);
  await bo.button("Change password").click();
  await expect(
    page.getByText("Password changed. You're signed out everywhere else."),
  ).toBeVisible();

  // His phone hears it at once. It gets in again only with both new ones.
  const signIn = phone.page;
  await expect(signIn.getByLabel("Password")).toBeVisible();
  await signIn.getByLabel("Email").fill("bo@example.org");
  await signIn.getByLabel("Password").fill(old);
  await phone.button("Sign in").click();
  await expect(
    signIn.getByText("The email or password is wrong."),
  ).toBeVisible();
  await signIn.getByLabel("Password").fill("a brand new password");
  await phone.button("Sign in").click();
  await expect(phone.heading("# general")).toBeVisible();

  await page.reload(); // he stayed signed in
  await expect(bo.heading("Email address and password")).toBeVisible();
});
