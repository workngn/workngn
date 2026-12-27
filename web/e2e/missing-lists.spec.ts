import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { startProject, title, ways } from "./ticketing";

for (const [section, path] of [
  ["Projects", "projects"],
  ["Direct messages", "direct-messages"],
] as const) {
  test(`${section} in the menu can be tried again`, async ({ open }) => {
    const { ana } = await startTeam(open);
    const { page } = ana;
    const address = `**/workspaces/*/${path}`;
    await page.route(address, (route) => route.abort());
    await page.reload();
    const menu = ways(ana, section);
    await expect(menu).toContainText("can't be shown");
    const retry = menu.getByRole("button", { name: "Try again" });
    await expect(retry).toBeVisible();
    await page.unroute(address);
    await retry.press("Enter");
    await expect(menu).not.toContainText("can't be shown");
    await expect(menu).toBeVisible();
  });
}

test("retrying labels brings the choice back on the same ticket", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Check the receipt");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Check the receipt")).toBeVisible();
  const { page } = ana;
  const path = "**/projects/*/labels";
  const suggestions = "**/tickets/*/suggestions";
  await page.route(path, (route) => route.abort());
  await page.route(suggestions, (route) => route.abort());
  await page.reload();
  await expect(ana.heading("Check the receipt")).toBeVisible();
  await expect(page.getByText(/Labels can't be shown/)).toBeVisible();
  const retryChanges = ana.button("Try again: Suggested changes");
  await expect(retryChanges).toBeVisible();
  await page.unroute(path);
  await ana.button("Try again: Labels").press("Enter");
  await expect(ana.button("New label")).toBeVisible();
  await expect(retryChanges).toBeVisible();
  await page.unroute(suggestions);
  await retryChanges.press("Enter");
  await expect(page.getByText(/Suggested changes can't be shown/)).toHaveCount(
    0,
  );
});

test("the list after @ says when names are missing", async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page, writeBox } = ana;
  await page.route("**/members", (route) => route.abort());
  await page.reload();
  await expect(writeBox).toBeVisible();
  await writeBox.fill("@b");
  await expect(page.getByText(/People can't be shown/)).toBeVisible();
  await page.unroute("**/members");
  await ana.button("Try again").press("Enter");
  await expect(page.getByText(/People can't be shown/)).toHaveCount(0);
  await expect(writeBox).toHaveValue("@b");
  await writeBox.press("End");
  await writeBox.pressSequentially("o");
  await expect(page.getByRole("option", { name: /Bo/ })).toBeVisible();
});
