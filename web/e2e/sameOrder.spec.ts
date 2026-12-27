import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { main, ways } from "./ticketing";

test("channels keep their order in the menu, list and project form", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const workspace = new URL(ana.page.url()).pathname.split("/")[2];
  const menu = ways(ana, "Channels");
  const releases = { name: /release-(2|10)$/ };
  const order = [/release-2$/, /release-10$/];
  for (const name of ["release-10", "release-2"]) {
    await ana.ask("POST", `/workspaces/${workspace}/channels`, { name });
    await expect(menu.getByRole("link", { name: `# ${name}` })).toBeVisible();
  }
  await expect(menu.getByRole("link", releases)).toHaveText(order);
  await menu.getByRole("link", { name: "All channels" }).click();
  await expect(ana.heading("All channels")).toBeVisible();
  await expect(main(ana).getByRole("link", releases)).toHaveText(order);
  await ana.page.reload();
  await expect(ana.heading("All channels")).toBeVisible();
  await expect(menu.getByRole("link", releases)).toHaveText(order);
  await expect(main(ana).getByRole("link", releases)).toHaveText(order);
  const projects = ways(ana, "Projects");
  await projects.getByRole("link", { name: "All projects" }).click();
  await expect(ana.heading("All projects")).toBeVisible();
  await ana.button("Create project").click();
  const home = ana.page.getByLabel("Home channel");
  await expect(home).toBeVisible();
  await expect(home.getByRole("option", releases)).toHaveText(order);
});
