import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openAccount } from "./menu";

test("signing out asks before losing an unfinished message edit", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  await bo.say("Lunch today");
  await bo.hasSentAll();
  const row = bo.message("Lunch today");
  await row.hover();
  await row.getByRole("button", { name: "Edit", exact: true }).click();
  const edit = bo.page.getByLabel("Edit message");
  await edit.fill("Lunch tomorrow");
  await openAccount(bo.page);
  await bo.button("Sign out").click();
  await expect(bo.button("Sign out anyway")).toBeVisible();
  await bo.button("Stay signed in").click();
  await expect(edit).toHaveValue("Lunch tomorrow");
});
