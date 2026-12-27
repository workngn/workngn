import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";

test("a second Ana joins while the first conversation has focus", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  const invite = await ana.createInviteLink();
  await page.route("**/workspaces/*/members", async (route) => {
    const response = await route.fetch();
    const { members } = await response.json();
    for (const person of members) {
      if (person.name === "Ana") person.joinedAt = "2020-01-02T12:00:00Z";
      if (person.name === "Cy") {
        person.name = "Ana";
        person.joinedAt = "2021-01-02T12:00:00Z";
      }
    }
    await route.fulfill({ response, json: { members } });
  });

  const all = page.getByRole("link", { name: "All direct messages" });
  const main = page.getByRole("main");
  const field = main.getByLabel("Find a person or conversation");
  await all.click();
  await expect(field).toBeVisible();
  await field.fill("ana");
  await main.getByRole("button", { name: "Ana", exact: true }).click();
  await expect(bo.heading("Ana")).toBeVisible();
  const box = main.getByRole("textbox", { name: "Message Ana", exact: true });
  await box.fill("Lunch?");
  await box.press("Enter");
  await ana.page
    .getByRole("navigation", { name: "Direct messages" })
    .getByRole("link", { name: /^Bo/ })
    .waitFor();

  await all.click();
  await expect(field).toBeVisible();
  await field.fill("ana");
  const first = main.getByRole("link", { name: /^Ana/ });
  await expect(first).toBeVisible();
  await field.press("ArrowDown");
  await expect(first).toBeFocused();
  await expect(first).not.toContainText("joined");

  const cy = await open("Cy");
  await cy.joinWith(invite, "Acme");
  await expect(first).toHaveAccessibleName(/^Ana \(joined .*2020\)/);
  await expect(first).toContainText("joined");
  await expect(first).toBeFocused();
  const second = main.getByRole("button", { name: /^Ana \(joined .*2021\)/ });
  await expect(second).toContainText("joined");
  await page.keyboard.press("ArrowDown");
  await expect(second).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(
    main.getByRole("heading", { name: /^Ana \(joined .*2021\)/ }),
  ).toBeVisible();
  await expect(
    main.getByRole("textbox", { name: /^Message Ana \(joined .*2021\)/ }),
  ).toBeFocused();
});
