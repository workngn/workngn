import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openProject, startProject } from "./ticketing";

test("a prefix conflict shows both prefixes", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await openProject(bo);
  for (const { page } of [ana, bo]) {
    await page.getByText("Project settings").click();
    await expect(page.getByLabel("Prefix")).toHaveValue("PAY");
  }
  await bo.page.getByLabel("Prefix").fill("CASH");
  await ana.page.getByLabel("Prefix").fill("TILL");
  await ana.button("Save changes").click();
  const warning = bo.page.locator(".meanwhile");
  await expect(warning).toContainText("Someone else changed the prefix");
  await expect(warning).toContainText("TILL");
  await expect(bo.page.getByLabel("Your prefix")).toHaveValue("CASH");
});

test("Add creates a card in each of the six columns", async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.setViewportSize({ width: 1900, height: 900 });
  await startProject(ana);
  await page.getByRole("link", { name: "Board", exact: true }).click();
  await expect(page.getByRole("group", { name: /^Board of/ })).toBeVisible();
  const names = [
    "Backlog",
    "Todo",
    "In progress",
    "In review",
    "Done",
    "Cancelled",
  ];
  for (const name of names) {
    const column = page.getByRole("region", { name, exact: true });
    await ana.button(`Add a ticket to ${name}`).click();
    const field = page.getByLabel(`New ticket in ${name}`);
    await field.fill(`Check ${name}`);
    await field.press("Enter");
    await expect(column.locator("[data-ticket]")).toContainText(
      `Check ${name}`,
    );
    await expect(field).toHaveValue("");
    await field.press("Escape");
    await expect(field).toHaveCount(0);
  }
});
