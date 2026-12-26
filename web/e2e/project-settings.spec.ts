import { expect } from "@playwright/test";
import { request } from "./aiHelp";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { threadsOf } from "./thread";
import { main, openProject, startProject, title, ways } from "./ticketing";

const longName = "W".repeat(30);
const settings = (person: Person) =>
  main(person).getByRole("link", { name: "Project settings" });
const find = (person: Person) => main(person).getByLabel("Find a label");
const see = (person: Person, name: string) =>
  main(person).getByRole("link", {
    name: `See tickets with ${name}`,
    exact: true,
  });

test("project settings say who sees a change, and what somebody else did to the same label", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await settings(ana).click();
  await expect(main(ana)).toContainText(
    "Everyone who can see the home channel sees a new name or prefix.",
  );
  await ana.button("New label").click();
  await ana.page.getByLabel("Name of the new label").fill("Bug");
  await ana.button("Add label").click();
  await ana.button("Change the label Bug").click();
  await expect(main(ana)).toContainText(
    "The change shows on every ticket with this label, for everyone.",
  );
  const name = ana.page.getByLabel("Name of the label");
  await name.fill("Fix");
  await ana.button("Pink").click();
  await expect(main(ana)).not.toContainText("Someone else"); // only her own words differ
  await openProject(bo);
  await settings(bo).click();
  await bo.button("Change the label Bug").click();
  await bo.page.getByLabel("Name of the label").fill("Defect");
  await bo.button("Purple").click();
  await bo.button("Save label").click();
  await expect(main(ana)).toContainText("It's now Defect (purple).");
  await expect(name).toHaveValue("Fix");
  await expect(ana.button("Pink")).toHaveAttribute("aria-pressed", "true");
});

async function many(ana: Person) {
  await startProject(ana);
  const project = new URL(ana.page.url()).pathname.split("/").pop();
  const names = [
    "Sécurity",
    longName,
    ...Array.from(
      { length: 28 },
      (_, i) => `Group ${String(i).padStart(2, "0")}`,
    ),
  ];
  for (const name of names)
    await request(ana.page, "POST", `projects/${project}/labels`, {
      id: crypto.randomUUID(),
      name,
      color: "blue",
    });
}

async function firstTicket(ana: Person) {
  const project = new URL(ana.page.url()).pathname.split("/").pop();
  await request(ana.page, "POST", `projects/${project}/tickets`, {
    id: crypto.randomUUID(),
    title: "Payment failed",
  });
  await expect(main(ana)).toContainText("Payment failed");
}

test("settings have an address, remember both drafts and return to a filtered board", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await many(ana);
  await firstTicket(ana);
  const { page } = ana;
  await ways(ana, "View").getByRole("link", { name: "Board" }).click();
  await expect(page).toHaveTitle(/, board/); // the list goes away after the address has changed
  await main(ana)
    .getByRole("region", { name: "Filters" })
    .getByLabel("Priority")
    .selectOption("High");
  await expect(page).toHaveURL(/priority=high/);
  const board = page.url();
  await settings(ana).click();
  await expect(page).toHaveURL(/\/p\/[^/]+\/settings\?priority=high$/);
  await page.reload();
  await expect(ana.heading("Name and prefix")).toBeVisible();
  await expect(main(ana).getByRole("listitem")).toHaveCount(30);
  await expect(ana.button("Create ticket")).toHaveCount(0);
  const name = page.getByLabel("Name", { exact: true });
  await name.fill("Payments");
  await find(ana).fill("New topic");
  await expect(main(ana)).toContainText("No labels found");
  await ana.button("Create “New topic”").click();
  const label = page.getByLabel("Name of the new label");
  await expect(label).toHaveValue("New topic");
  await label.fill("Future topic");
  await main(ana).getByRole("link", { name: "Back to board" }).click();
  await expect(page).toHaveURL(board);
  await expect(main(ana)).toContainText("unsaved changes");
  await main(ana).getByRole("link", { name: "Return to settings" }).click();
  await expect(name).toHaveValue("Payments");
  await expect(label).toHaveValue("Future topic");
});

test("review a label's tickets and return to the row before keeping or deleting it", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await many(ana);
  const { page } = ana;
  await title(ana).fill("Checkout fails");
  await page.locator("form summary").filter({ hasText: /^More/ }).click();
  await page.locator("form summary").filter({ hasText: "Labels" }).click();
  await find(ana).fill("group 01");
  await page.getByRole("checkbox", { name: "Group 01" }).check();
  await page.keyboard.press("Escape");
  await page.keyboard.press("Escape");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Checkout fails")).toBeVisible();
  await openProject(ana);
  await main(ana)
    .getByRole("region", { name: "Filters" })
    .getByLabel("Priority")
    .selectOption("High");
  await settings(ana).click();
  await find(ana).fill("oup 0");
  await ana.button("Delete the label Group 01").click();
  const link = see(ana, "Group 01");
  await link.click();
  await expect(page).toHaveURL(/\/p\/[^/]+\?label=[^&]+$/);
  await expect(ana.button("Create ticket")).toBeVisible();
  await expect(main(ana).getByRole("listitem")).toContainText("Checkout fails");
  await page.goBack();
  await expect(find(ana)).toHaveValue("oup 0");
  await expect(link).toBeFocused();
  await ana.button("Change the label Group 01").click();
  await ana.button("Cancel").click();
  await expect(link).toBeFocused();
  await ana.button("Change the label Group 01").click();
  await ana.button("Purple").click();
  await ana.button("Save label").click();
  await expect(link).toBeFocused();
  await ana.button("Delete the label Group 01").click();
  await ana.button("Keep label").click();
  await expect(link).toBeFocused();
  await ana.button("Delete the label Group 01").click();
  await ana.button("Delete label").click();
  await expect(link).toHaveCount(0);
  await expect(see(ana, "Group 02")).toBeFocused();
  await find(ana).fill("Group 02");
  await ana.button("Delete the label Group 02").click();
  await ana.button("Delete label").click();
  await expect(ana.heading("Labels")).toBeFocused();
  await expect(main(ana)).toContainText("No labels found");
});

test("the open choice follows other people and keeps the keyboard and the order", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await many(ana);
  await title(ana).fill("Login fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Login fails")).toBeVisible();
  await openProject(bo);
  await settings(bo).click();
  const { page } = ana;
  const toggle = main(ana)
    .locator("summary")
    .filter({ hasText: /^Labels/ });
  await toggle.click();
  const field = find(ana);
  await expect(field).toBeFocused();
  const boxes = main(ana).getByRole("checkbox");
  await expect(boxes).toHaveCount(30);
  await field.press("Enter"); // nothing was searched yet
  await expect(main(ana).getByRole("checkbox", { checked: true })).toHaveCount(
    0,
  );
  await field.fill("ECUR");
  const match = page.getByRole("checkbox", { name: "Sécurity" });
  await field.press("ArrowDown");
  await expect(match).toBeFocused();
  await match.press("Enter");
  await expect(match).toBeChecked();
  await match.press("Space");
  await expect(match).not.toBeChecked();
  await match.press("Space");
  await match.press("Escape");
  await expect(field).toHaveValue("");
  await expect(boxes.first()).toHaveAccessibleName("Group 00");
  await bo.button("New label").click();
  await bo.page.getByLabel("Name of the new label").fill("AAA");
  await bo.button("Add label").click();
  await expect(boxes.last()).toHaveAccessibleName("AAA");
  await field.press("Escape");
  await expect(toggle).toBeFocused();
  await toggle.press("Enter");
  await expect(boxes.first()).toHaveAccessibleName("Sécurity");
  await field.fill("Group 01");
  await bo.button("Change the label Group 01").click();
  await bo.page.getByLabel("Name of the label").fill("Group 01 renamed");
  await bo.button("Save label").click();
  await expect(boxes).toHaveAccessibleName("Group 01 renamed");
  await bo.button("Delete the label Group 01 renamed").click();
  await bo.button("Delete label").click();
  await expect(boxes).toHaveCount(0);
  await expect(field).toHaveValue("Group 01");
  await ana.button("Create “Group 01”").click();
  await expect(page.getByLabel("Name of the new label")).toHaveValue(
    "Group 01",
  );
  await ana.button("Add label").click();
  await expect(ana.button("Remove the label Group 01")).toBeVisible();
});

test("a phone fits long labels and archived settings are read only", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await many(ana);
  await firstTicket(ana);
  const { page } = bo;
  await page.setViewportSize({ width: 320, height: 640 });
  await openProject(bo);
  await main(bo).getByText("Filters", { exact: true }).tap();
  await main(bo).getByText("Filter by label").tap();
  await expect(find(bo)).toBeVisible();
  await expect(find(bo)).not.toBeFocused();
  const fits = async () =>
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(320);
  await find(bo).fill("WWW");
  await expect(page.getByRole("checkbox", { name: longName })).toBeVisible();
  await fits();
  await settings(bo).tap();
  await find(bo).fill("WWW");
  await expect(see(bo, longName)).toBeVisible();
  await fits();
  for (const control of [
    find(bo),
    see(bo, longName),
    bo.button(`Change the label ${longName}`),
    bo.button(`Delete the label ${longName}`),
  ])
    expect(
      await control.evaluate((node) => node.getBoundingClientRect().height),
    ).toBeGreaterThanOrEqual(44);
  await main(ana).getByRole("link", { name: "# shop" }).click();
  await ana.page.getByText("Channel settings").click();
  await ana.button("Archive channel").click();
  await ana.button("Archive channel").click();
  await expect(main(bo)).toContainText("The home channel is archived");
  await page.reload();
  await expect(see(bo, longName)).toBeVisible();
  await expect(main(bo).getByRole("listitem")).toHaveCount(30);
  await expect(main(bo).getByRole("button")).toHaveCount(0);
  await fits();
});

test("search labels while creating a ticket from a thread", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await many(ana);
  await ways(ana, "Channels").getByRole("link", { name: "# general" }).click();
  await ana.say("Cards fail");
  const thread = threadsOf(ana);
  await thread.open("Cards fail");
  const { panel } = thread;
  await panel.getByRole("button", { name: "Create ticket" }).click();
  await panel.locator("form summary").filter({ hasText: /^More/ }).click();
  const labels = panel.locator("summary", { hasText: "Labels" });
  await labels.press("Enter");
  const field = panel.getByLabel("Find a label");
  await field.fill("secur");
  await field.press("Tab");
  const box = panel.getByRole("checkbox", { name: "Sécurity" });
  await expect(box).toBeFocused();
  await box.press("Space");
  await expect(box).toBeChecked();
  await box.press("Escape");
  await expect(field).toHaveValue("");
  await field.press("Escape");
  await expect(labels).toBeFocused();
});
