import { expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";
import { threadsOf } from "./thread";
import {
  description,
  main,
  openProject,
  startProject,
  title,
} from "./ticketing";

async function reload(page: Page) {
  page.once("dialog", (dialog) => dialog.accept());
  await page.reload();
}

test("a new ticket stays open through a reload", async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Card declined");
  await description(ana).fill("Only on Tuesday");
  await reload(ana.page);
  await expect(title(ana)).toHaveValue("Card declined");
  await expect(description(ana)).toHaveValue("Only on Tuesday");
});

test("after a reload Ana can still choose between her edit and Bo's", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Card declined");
  await ana.button("Create ticket").click();
  await ana.button("Edit title and description").click();
  await description(ana).fill("Only on Tuesday");
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Card declined" }).click();
  await bo.button("Edit title and description").click();
  await description(bo).fill("Every weekday");
  await bo.button("Save changes").click();
  await expect(bo.button("Edit title and description")).toBeVisible();
  await reload(ana.page);
  await expect(ana.page.getByLabel("Your description")).toHaveValue(
    "Only on Tuesday",
  );
  await expect(main(ana)).toContainText("Every weekday");
  await expect(ana.button("Keep mine")).toBeVisible();
  await ana.button("Use the new one").click();
  await expect(description(ana)).toHaveValue("Every weekday");
});

test("Bo reopens a ticket started from a thread after a reload", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await bo.say("Card declined");
  const thread = threadsOf(bo);
  await thread.open("Card declined");
  await bo.button("Create ticket").click();
  const field = thread.panel.getByLabel("Title");
  await field.fill("Check the card reader");
  await reload(bo.page);
  await bo.button("Create ticket").click();
  await expect(field).toHaveValue("Check the card reader");
});
