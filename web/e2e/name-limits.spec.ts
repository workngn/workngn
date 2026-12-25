import { mkdirSync, writeFileSync } from "node:fs";
import { expect, type Locator } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";

async function checkName(field: Locator, save: Locator, name: string) {
  const limit = [...name].length;
  await field.fill("");
  await field.focus();
  await field.page().keyboard.insertText(`${name}x`);
  await expect(save).toBeDisabled();
  await field.press("Enter");
  await expect(field).toHaveValue(`${name}x`);
  await expect(
    field
      .page()
      .getByText(`That's ${limit + 1} characters. A name can have ${limit}.`),
  ).toBeVisible();
  await field.press("Backspace");
  await expect(field).toHaveValue(name);
  await expect(save).toBeEnabled();
}

test("a project keeps the whole name and prefix until both fit", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await openMenu(page);
  await page.getByRole("link", { name: "All projects" }).click();
  await ana.button("Create project").click();
  await page.getByLabel("Home channel").selectOption("# general");
  const prefix = page.getByLabel("Prefix");
  const name = page.getByLabel("Name", { exact: true });
  const full = `${"a".repeat(79)}🙂`;
  await prefix.fill("ABCDEF");
  await checkName(name, ana.button("Create project"), full);
  await prefix.fill("ABCDEFG");
  await prefix.press("Enter");
  await expect(prefix).toHaveValue("ABCDEFG");
  await expect(page.getByText("Use 2 to 6 letters from A to Z.")).toBeVisible();
  await prefix.fill("ABCDEF");
  await ana.button("Create project").click();
  await expect(ana.heading(full)).toBeVisible();
  await page.getByText("Project settings").click();
  await checkName(name, ana.button("Save changes"), "b".repeat(80));
  await prefix.fill("ABCDEFG");
  await expect(ana.button("Save changes")).toBeDisabled();
  await expect(prefix).toHaveValue("ABCDEFG");
  await prefix.fill("AB");
  await ana.button("Save changes").click();
  await expect(ana.heading("b".repeat(80))).toBeVisible();
});

test("a workspace and a channel can use all 80 characters", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  const field = page.locator(".name-form").getByRole("textbox");
  await openMenu(page);
  await page.getByRole("link", { name: "Workspace settings" }).click();
  const workspace = `${"w".repeat(79)}🙂`;
  await checkName(field, ana.button("Rename workspace"), workspace);
  await ana.button("Rename workspace").click();
  await openMenu(bo.page);
  await expect(
    bo.page.getByRole("combobox", { name: "Workspace", exact: true }),
  ).toContainText(workspace);
  await openMenu(page);
  await page.getByRole("link", { name: "All channels" }).click();
  await ana.button("Create channel").click();
  const channel = "c".repeat(80);
  await checkName(field, ana.button("Create channel"), channel);
  await ana.button("Create channel").click();
  await expect(ana.heading(`# ${channel}`)).toBeVisible();
  await page.getByText("Channel settings").click();
  const renamed = "d".repeat(80);
  await checkName(field, ana.button("Rename"), renamed);
  await ana.button("Rename").click();
  await expect(ana.heading(`# ${renamed}`)).toBeVisible();
});

test("a longer skill name never offers to replace the shorter one", async ({
  open,
}, info) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const skills = page.getByRole("link", { name: "Skills", exact: true });
  await openMenu(page);
  await skills.click();
  await page.getByRole("link", { name: "Write a skill" }).click();
  await page.getByLabel("When to use it").fill("Writing notes.");
  await page.getByLabel("Instructions").fill("Keep it short.");
  const name = "a".repeat(64);
  const field = page.getByLabel("Name", { exact: true });
  await checkName(field, ana.button("Save skill"), name);
  await ana.button("Save skill").click();
  await expect(ana.heading(name)).toBeVisible();

  const folder = info.outputPath("notes");
  mkdirSync(folder, { recursive: true });
  writeFileSync(
    `${folder}/SKILL.md`,
    `---\nname: ${name}\ndescription: Writing notes.\n---\nWrite a list.`,
  );
  await openMenu(page);
  await skills.click();
  await page.getByRole("link", { name: "Import a skill" }).click();
  const chooser = page.waitForEvent("filechooser");
  await ana.button("Choose a folder").click();
  await (await chooser).setFiles(folder);
  await expect(ana.button("Save new version")).toBeVisible();
  await field.fill(`${name}x`);
  await expect(field).toHaveValue(`${name}x`);
  await expect(ana.button("Save new version")).toHaveCount(0);
  await expect(ana.button("Save skill")).toBeDisabled();
  await field.fill(`${name} `);
  await expect(ana.button("Save new version")).toHaveCount(0);
  await expect(ana.button("Save skill")).toBeDisabled();
  await field.fill(name);
  await ana.button("Save new version").click();
  await expect(page.getByText("Version 2 is saved.")).toBeVisible();
});
