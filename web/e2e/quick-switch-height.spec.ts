import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";

test("Jump to keeps the field and the last result in view with large text", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  for (const name of ["team-a", "team-b", "team-c", "team-d"]) {
    await page.getByRole("link", { name: "All channels" }).click();
    await ana.button("Create channel").click();
    await page.getByLabel("Name").fill(name);
    await ana.button("Create channel").click();
    await expect(ana.heading(`# ${name}`)).toBeVisible();
  }

  await page.setViewportSize({ width: 640, height: 360 });
  await page.addStyleTag({ content: "html { font-size: 32px }" });
  await page.keyboard.press("ControlOrMeta+k");
  const dialog = page.getByRole("dialog", { name: "Jump to" });
  const field = dialog.getByRole("combobox");
  const results = dialog.getByRole("option");
  await field.fill("team-");
  await expect(results).toHaveCount(4);
  await expect(dialog).toBeInViewport({ ratio: 1 });

  for (let i = 0; i < 4; i++) {
    if (i > 0) await page.keyboard.press("ArrowDown");
    const result = results.nth(i);
    await expect(result).toHaveAttribute("aria-selected", "true");
    await expect(result).toBeInViewport({ ratio: 1 });
    await expect(field).toBeInViewport({ ratio: 1 });
    await expect(field).toBeFocused();
  }
});
