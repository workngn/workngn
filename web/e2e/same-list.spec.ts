import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { main, openProject, startProject, title } from "./ticketing";

test("a shared bookmark explains what changed since yesterday", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Late delivery");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Late delivery")).toBeVisible();
  await ana.button("New label").click();
  await ana.page.getByLabel("Name of the new label").fill("Customer");
  await ana.button("Add label").click();
  await expect(ana.button("Remove the label Customer")).toBeVisible();
  await openProject(ana);
  await title(ana).fill("Team lunch");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Team lunch")).toBeVisible();

  await openProject(bo);
  const { page } = bo;
  const filters = main(bo).getByRole("region", { name: "Filters" });
  await filters.getByLabel("Sort by").selectOption("priority");
  await expect(page).toHaveURL(/sort=priority/);
  await filters.getByText("Filter by label").click();
  await filters.getByRole("checkbox", { name: "Customer" }).check();
  await expect(filters).toContainText("1 of 2 tickets");
  await expect(page).toHaveURL(/label=/);
  // The address is there at once, and the page follows a moment later.
  await expect(
    main(bo).getByRole("link", { name: "Board", exact: true }),
  ).toHaveAttribute("href", /label=/);
  const saved = page.url();
  const row = main(bo).getByRole("link", { name: /PAY-1 Late delivery/ });
  await page.keyboard.press("Escape");
  await row.press("Enter");
  await expect(bo.heading("Late delivery")).toBeVisible();
  await page.reload();
  await expect(bo.heading("Late delivery")).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(saved);
  await expect(row).toBeFocused();
  await expect(row).toBeInViewport();

  await ana.page.goto(saved);
  await expect(main(ana)).toContainText("1 of 2 tickets");
  await main(ana).getByText("Project settings").click();
  await ana.button("Change the label Customer").click();
  await ana.page.getByLabel("Name of the label").fill("Client");
  await ana.button("Save label").click();
  await expect(ana.button("Delete the label Client")).toBeVisible();
  await page.reload();
  await expect(main(bo).getByRole("listitem")).toContainText("Client");
  await expect(filters).toContainText("1 of 2 tickets");
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${saved}&status=done&priority=huge`);
  await expect(filters).toContainText("a priority that this project");
  await expect(filters).toContainText("No tickets found.");
  await bo.button("Clear filters").press("Enter");
  await expect(filters.getByLabel("Status")).toBeFocused();
  await expect(page).toHaveURL(/\?sort=priority$/);
  await expect(main(bo).getByRole("listitem")).toHaveCount(2);

  await ana.button("Delete the label Client").click();
  await ana.button("Delete label").click();
  await expect(ana.button("Delete the label Client")).toHaveCount(0);
  await page.goto(saved);
  await expect(filters).toContainText("a label that this project");
  await expect(main(bo).getByRole("listitem")).toHaveCount(2);
});

test("the editor stays open without counting a ticket that left Todo", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Late delivery");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Late delivery")).toBeVisible();
  await openProject(bo);
  const filters = main(bo).getByRole("region", { name: "Filters" });
  await filters.getByLabel("Status").selectOption("todo");
  await expect(filters).toContainText("1 of 1 ticket");
  await bo.button("Change PAY-1").click();
  const row = main(bo).getByRole("listitem");
  await expect(row.getByLabel("Status")).toBeVisible();
  await ana.page.getByLabel("Status", { exact: true }).selectOption("done");
  await expect(row.getByRole("link")).toContainText("Done");
  await expect(filters).toContainText("No tickets found.");
  await bo.page.keyboard.press("Escape");
  await expect(row).toHaveCount(0);
  await openProject(ana);
  await title(ana).fill("Check delivery");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Check delivery")).toBeVisible();
  await expect(row).toContainText("Check delivery");
  await expect(filters).toContainText("1 of 2 tickets");
});
