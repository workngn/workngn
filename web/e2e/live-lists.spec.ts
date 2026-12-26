import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { main, openProject, startProject, title } from "./ticketing";

test("owners see each other's invite links appear and disappear", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.button("Make owner Bo").click();
  await ana.button("Make owner Bo").click(); // confirm
  await expect(ana.page.getByText("You made Bo an owner.")).toBeVisible();
  await bo.page.getByRole("link", { name: "Members" }).click();
  const links = bo.page.getByRole("button", { name: /^Cancel link:/ });
  await expect(links).toHaveCount(1);

  await ana.button("Create invite link").click();
  await expect(links).toHaveCount(2);
  await ana.page
    .getByRole("button", { name: /^Cancel link:/ })
    .first()
    .click();
  await expect(links).toHaveCount(1);
});

test("a new invite link stands in the list once, also if the news comes before the reply", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await ana.page.getByRole("link", { name: "Members" }).click();
  const links = ana.page.getByRole("button", { name: /^Cancel link:/ });
  await expect(links).toHaveCount(1);
  await ana.page.route("**/invitations", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    const response = await route.fetch();
    await expect(links).toHaveCount(2);
    await route.fulfill({ response });
  });
  await ana.button("Create invite link").click();
  await expect(ana.page.getByLabel("New invite link")).toBeVisible();
  await expect(links).toHaveCount(2);
});

test("an open ticket shows who deleted its label", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Login fails");
  await ana.button("Create ticket").click();
  await ana.button("New label").click();
  await ana.page.getByLabel("Name of the new label").fill("Bug");
  await ana.button("Add label").click();
  await ana.page.getByText("History").click();
  await expect(main(ana)).toContainText("Ana added the label “Bug”");

  await openProject(bo);
  await main(bo).getByText("Project settings").click();
  await bo.button("Delete the label Bug").click();
  await bo.button("Delete label").click();
  await expect(main(ana)).toContainText("Bo removed the label “Bug”");
});
