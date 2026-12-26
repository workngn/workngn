import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { threadsOf } from "./thread";
import { startProject, ways } from "./ticketing";

test("reading another folder fails while a skill is open for review", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page, button } = ana;
  await page.getByRole("link", { name: "Skills", exact: true }).click();
  await page.getByRole("link", { name: "Import a skill" }).click();
  const source = "https://github.com/example/tools/tree/main/notes";
  let first = true;
  await page.route("**/skill-imports", (route) => {
    if (!first) return route.abort();
    first = false;
    return route.fulfill({
      json: {
        source,
        folder: "notes",
        files: [
          { path: "SKILL.md", text: "---\ndescription: Notes.\n---\nWrite." },
        ],
        leftOut: [],
      },
    });
  });
  const address = page.getByLabel("Or an address on GitHub");
  await address.fill(source);
  await button("Read from GitHub").click();
  const name = page.getByLabel("Name", { exact: true });
  const description = page.getByLabel("When to use it");
  await name.fill("release-notes");
  await description.fill("Before release.");
  await address.fill(`${source}2`);
  await address.press("Enter");
  await expect(
    page.getByText("The server can't be reached. Try again in a moment.", {
      exact: true,
    }),
  ).toBeVisible();
  await expect(name).toHaveValue("release-notes");
  await expect(description).toHaveValue("Before release.");
  await expect(button("Save skill")).toBeEnabled();
});

test("another ticket takes the thread after a refusal", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await bo.say("Paying fails");
  const his = threadsOf(bo);
  await his.open("Paying fails");
  await bo.button("Create ticket").click();
  const title = his.panel.getByLabel("Title");
  await title.fill("Check the card reader");
  await bo.page.route("**/tickets", (route) =>
    route.request().method() === "POST"
      ? route.fulfill({
          status: 409,
          json: { code: "conflict", message: "Check the thread." },
        })
      : route.fallback(),
  );
  await title.press("Enter");
  await expect(his.panel).toContainText("Check the thread.");
  await expect(title).toHaveValue("Check the card reader");
  await ways(ana, "Channels").getByRole("link", { name: "# general" }).click();
  await threadsOf(ana).open("Paying fails");
  await ana.button("Create ticket").click();
  await ana.button("Create ticket").click();
  await expect(
    his.panel.getByRole("link", { name: "PAY-1 Paying fails" }),
  ).toBeVisible();
  await expect(title).toHaveValue("Check the card reader");
  await expect(title).not.toBeEditable();
  await bo.button("Discard draft").click();
  await bo.button("Discard draft").click();
  await expect(title).toHaveCount(0);
});
