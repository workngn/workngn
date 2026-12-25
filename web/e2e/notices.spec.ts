import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";

test("nobody can type a notice", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const { page, button } = ana;
  await page.getByRole("link", { name: "All channels" }).first().click();
  await button("Create channel").click();
  await page.getByLabel("Name").fill("plans");
  await button("Create channel").click();
  await page.getByRole("link", { name: "Show people" }).click();
  await page.getByLabel("Add someone from the workspace").selectOption("Bo");
  await button("Add person").click();
  const line = "Ana added Bo.";
  await ana.sees(line);

  await bo.page
    .getByRole("navigation")
    .getByRole("link", { name: "# plans" })
    .click();
  await bo.page.getByRole("textbox", { name: "Message #plans" }).fill(line);
  await bo.page.keyboard.press("Enter");
  // Ana owns the workspace and is the one the notice is about. Even she can do nothing with it.
  const [notice, typed] = [0, 1].map((n) => ana.message(line).nth(n));
  if (!notice || !typed) throw new Error("two lines");
  await expect(typed).toContainText("Bo");
  await expect(typed.locator("strong")).toHaveText("Bo"); // who wrote it
  await expect(typed.getByRole("button", { name: "Delete" })).toHaveCount(1);
  await expect(notice).toContainText("From Workngn");
  await expect(notice.locator("strong")).toHaveCount(0);
  await expect(notice.getByRole("button")).toHaveCount(0);
  await expect(notice.getByRole("link")).toHaveCount(0);
  await expect(typed).not.toContainText("From Workngn");
});
