import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";

test("Ana invites Bo, and they talk without reloading", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);

  await ana.say("Morning Bo");
  await bo.sees("Morning Bo");
  await bo.say("Hi Ana, I'm in");
  await ana.sees("Hi Ana, I'm in");

  // Bo sees who wrote it, and can't change it.
  const anas = bo.message("Morning Bo");
  await expect(anas).toContainText("Ana");
  await expect(anas.getByRole("button")).toHaveText(["React", "Copy link"]);

  const bos = bo.message("Hi Ana, I'm in");
  await bos.getByRole("button", { name: "Edit" }).click();
  await bo.page.getByLabel("Edit message").fill("Hello Ana");
  await bo.button("Save changes").click();
  await ana.sees("Hello Ana");
  await expect(ana.message("Hello Ana")).toContainText("(edited)");
  await ana.doesNotSee("Hi Ana, I'm in");

  await ana
    .message("Morning Bo")
    .getByRole("button", { name: "Delete" })
    .click();
  await ana.button("Delete message").click();
  await bo.doesNotSee("Morning Bo");
  await bo.sees("Hello Ana");
});
