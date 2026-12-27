import { expect, type Page } from "@playwright/test";
import { accountButton, openAccount } from "./menu";

// Signing out and in on a page that is open, as the people of startTeam.

const passwords = {
  ana: "a few random words",
  bo: "some other random words",
};

/** "losing" is for someone who wrote something that isn't sent. They are asked first. */
export async function signOut(page: Page, losing = false) {
  // A page that has just opened may still lead into the only workspace, and that closes the menu.
  await expect(async () => {
    await openAccount(page);
    await page
      .getByRole("button", { name: "Sign out" })
      .click({ timeout: 1_000 });
  }).toPass({ timeout: 10_000 });
  if (losing)
    await page.getByRole("button", { name: "Sign out anyway" }).click();
  await expect(page.getByLabel("Password")).toBeVisible();
}
export async function signIn(page: Page, name: keyof typeof passwords) {
  await page.getByLabel("Email").fill(`${name}@example.com`);
  await page.getByLabel("Password").fill(passwords[name]);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(accountButton(page)).toBeVisible();
}

/** After the next load, the page isn't told when somebody signs out in another tab. */
export const missSignOut = (page: Page) =>
  page.addInitScript(() =>
    window.addEventListener("storage", (e) => e.stopImmediatePropagation()),
  );
