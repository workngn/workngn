import { expect } from "@playwright/test";
import { fits, link, main } from "./agentPages";
import { agentTeam, work } from "./agentRuns";
import { test } from "./journey";
import { openMenu } from "./menu";
import { openProject, title } from "./ticketing";

test("Ana writes her first skill and checks what the pretend agent received", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  const { page } = ana;
  const rule = "Leave existing tables alone. Add new ones.";
  const skill = "database-changes";
  await openMenu(page);
  await link(ana, "Skills").click();
  await expect(ana.heading("No skills yet")).toBeVisible();
  await link(ana, "Write a skill").press("Enter");
  await expect(ana.heading("Write a skill")).toBeVisible();
  const name = page.getByLabel("Name", { exact: true });
  const when = page.getByLabel("When to use it");
  const instructions = page.getByLabel("Instructions", { exact: true });
  await expect(name).toHaveAccessibleDescription(/64.*single hyphens/);
  await name.fill("Database Changes");
  await when.fill("Our rules");
  await instructions.fill(rule);
  await expect(when).toHaveAccessibleDescription(/Try naming the task/);
  await ana.button("Save skill").click();
  await expect(main(ana)).toContainText("Use up to 64 small letters");
  await expect(instructions).toHaveValue(rule);
  await openMenu(page);
  await link(ana, "Skills").click();
  await expect(ana.heading("No skills yet")).toBeVisible();
  page.once("dialog", (dialog) => dialog.accept());
  await page.reload();
  await expect(ana.heading("No skills yet")).toBeVisible();
  await link(ana, "Write a skill").click();
  await expect(ana.heading("Write a skill")).toBeVisible();
  await expect(name).toHaveValue("Database Changes");
  await expect(when).toHaveValue("Our rules");
  await expect(instructions).toHaveValue(rule);
  await name.fill(skill);
  await page.setViewportSize({ width: 375, height: 800 });
  await fits(ana);
  await ana.button("Save skill").press("Enter");
  await expect(ana.heading(skill)).toBeVisible();
  await expect(main(ana)).toContainText("No active agent has this skill yet");
  await fits(ana);
  await link(ana, "Choose an agent you own").press("Enter");
  await expect(ana.heading("Agents")).toBeVisible();
  await page.setViewportSize({ width: 1280, height: 800 });
  await link(ana, "Claude").click();
  await expect(ana.heading("Claude Agent")).toBeVisible();
  await page.getByLabel("Give a skill").selectOption(skill);
  await ana.button("Read it").click();
  await expect(ana.heading(`${skill}, version 1`)).toBeFocused();
  await expect(main(ana)).toContainText(rule);
  await ana.button("Give it to Claude").click();
  await expect(main(ana)).toContainText(`Claude has version 1 of ${skill}.`);

  await openProject(ana);
  const ticket = "Add a table for refunds";
  await title(ana).fill(ticket);
  await ana.button("Create ticket").click();
  await expect(
    page.getByRole("heading", { name: ticket, level: 1 }),
  ).toBeVisible();
  await page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await laptop.run();
  await expect(work(ana).getByRole("log")).toContainText("go test ./...");
  laptop.letAgentFinish();
  await expect(page.getByLabel("Status")).toHaveValue("in_review");
  await work(ana).getByText("What Claude received").click();
  await expect(work(ana)).toContainText(`Skill ${skill}, version 1`);
  await expect(work(ana)).toContainText(
    "We don't know which skills the agent opened",
  );

  await openMenu(page);
  await link(ana, "Skills").click();
  await expect(ana.heading("Skills")).toBeVisible();
  await link(ana, /^database-changes/).click();
  await expect(ana.heading(skill)).toBeVisible();
  await expect(main(ana)).toContainText("The agent belongs to Ana.");
  await expect(main(ana)).not.toContainText(
    "No active agent has this skill yet",
  );
  await link(ana, "Edit skill").click();
  await expect(ana.heading(`Edit ${skill}`)).toBeVisible();
  await when.fill("When adding a database table.");
  await expect(when).not.toHaveAccessibleDescription(/Try naming the task/);
  await ana.button("Save new version").click();
  await expect(main(ana)).toContainText("Version 2 is saved.");
  await link(ana, "Claude").click();
  await expect(ana.heading("Claude Agent")).toBeVisible();
  await ana.button(`Read version 2 of ${skill}`).click();
  await expect(ana.heading(`Use version 2 of ${skill}?`)).toBeVisible();
  await ana.button("Use version 2").click();
  await expect(main(ana)).toContainText(`Claude has version 2 of ${skill}.`);
});
