import type { Page } from "@playwright/test";

/**
 * On a narrow screen the menu is closed, and its button opens it over the page. This opens it,
 * if it is closed. On a wide screen the menu stands at the side, and nothing happens.
 */
export async function openMenu(page: Page) {
  const button = page.getByRole("button", { name: /^Menu/ });
  if (!(await button.isVisible())) return;
  if ((await button.getAttribute("aria-expanded")) === "false")
    await button.click();
}

/** Leaves the open workspace for the page with all of them. */
export async function openHome(page: Page) {
  await openMenu(page);
  await page
    .getByRole("combobox", { name: "Workspace", exact: true })
    .selectOption("All workspaces");
}

/** The person's name at the foot of the menu. It shows that somebody is signed in. */
export const accountButton = (page: Page) =>
  page.getByRole("button", { name: /, your account$/ });

/** Opens what stands behind the person's name: the colors and "Sign out". */
export async function openAccount(page: Page) {
  await openMenu(page);
  const button = accountButton(page);
  if ((await button.getAttribute("aria-expanded")) === "false")
    await button.click();
}
