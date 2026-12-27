import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";

test("a project needs a visible name before saving", async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await openMenu(page);
  await page.getByRole("link", { name: "All projects" }).click();
  await ana.button("Create project").click();
  await expect(ana.heading("Create a project")).toBeVisible();
  await page.getByLabel("Home channel").selectOption("# general");
  await page.getByLabel("Prefix").fill("INK");
  const name = page.getByLabel("Name", { exact: true });
  await name.fill("\u2800");
  await expect(name).toHaveAccessibleDescription(
    "The name must have 1 to 80 characters, and at least one that can be seen.",
  );
  await expect(ana.button("Create project")).toBeDisabled();
  await name.press("Enter");
  await expect(name).toHaveValue("\u2800");
  await name.fill(""); // they begin again, and that isn't a mistake
  await expect(page.getByText("at least one that can be seen")).toHaveCount(0);
  await name.fill("  Ink  ");
  await ana.button("Create project").click();
  await expect(ana.heading("Ink")).toBeVisible();
});
