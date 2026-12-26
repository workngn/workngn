import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openAccount, openHome } from "./menu";
import type { Person } from "./person";

const name = "Example: small shop";
const line = (person: Person) =>
  person.page.getByRole("link", { name, exact: true });

test("Ana's new workspace starts with an example, and one click removes it", async ({
  open,
}) => {
  const ana = await open("Ana");
  const { page } = ana;
  await ana.signUp();
  await page.getByLabel("Name").fill("Acme");
  await ana.button("Create workspace").click();
  await expect(ana.heading(name)).toBeVisible();
  await expect(page.locator(".example .w-label")).toHaveText(
    Array(4).fill("Example"),
  );
  await expect(page.locator(".example")).not.toContainText(
    /claude|codex|US\$|computer/i,
  );

  await ana.button("Send back").click();
  await expect(ana.heading("You sent the example back")).toBeFocused();
  await expect(page.getByText("no agent starts here.")).toBeVisible();
  await page.reload();
  await expect(ana.heading("You sent the example back")).toBeVisible();
  await ana.button("Decide again").click();
  await ana.button("Accept result").click();
  await expect(ana.heading("You accepted the example")).toBeFocused();

  // It isn't among real work.
  for (const [list, empty] of [
    ["My work", "SHOP-4"],
    ["Inbox", "SHOP-4"],
    ["All projects", "small shop"],
  ] as const) {
    await page.getByRole("link", { name: list }).click();
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(list);
    await expect(page.getByRole("main")).not.toContainText(empty);
  }

  await openAccount(page);
  await line(ana).click();
  await ana.button("Remove example").click();
  await expect(ana.heading("# general")).toBeVisible();
  await openAccount(page);
  await expect(ana.button("Sign out")).toBeVisible();
  await expect(line(ana)).toHaveCount(0);
  await page.goto(page.url().replace(/\/c\/.*$/, "/example"));
  await expect(ana.heading("# general")).toBeVisible();
});

test("Bo joins and never sees Ana's example", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await openAccount(ana.page);
  await expect(line(ana)).toBeVisible();
  await openAccount(bo.page);
  await expect(bo.button("Sign out")).toBeVisible();
  await expect(line(bo)).toHaveCount(0);
  await bo.page.goto(bo.page.url().replace(/\/c\/.*$/, "/example"));
  await expect(bo.heading("# general")).toBeVisible();

  // His own new workspace has one of its own, and removing it leaves hers.
  await openHome(bo.page);
  await bo.page.getByLabel("Name").fill("Beta");
  await bo.button("Create workspace").click();
  await bo.button("Remove example").click();
  await expect(bo.heading("# general")).toBeVisible();
  await ana.page.reload();
  await openAccount(ana.page);
  await expect(line(ana)).toBeVisible();
});

test("Ana goes from the example to her first ticket", async ({ open }) => {
  const ana = await open("Ana");
  const { page } = ana;
  await ana.signUp();
  await page.getByLabel("Name").fill("Acme");
  await ana.button("Create workspace").click();
  await ana.button("Accept result").click();
  await expect(ana.heading("You accepted the example")).toBeFocused();

  const start = page.getByRole("link", { name: "Create project" });
  await start.click();
  await expect(ana.heading("Create a project")).toBeVisible();
  await page.getByLabel("Name").fill("App");
  await expect(page.getByLabel("Prefix")).toHaveValue("APP");
  await page.getByLabel("Home channel").selectOption("# general");
  await ana.button("Create project").click();
  await expect(ana.heading("App")).toBeVisible();
  await ana.button("Create ticket").click();
  await page.getByLabel("Title").fill("Fix the total");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Fix the total")).toBeVisible();
  await expect(page.getByRole("main")).toContainText("APP-1");

  await openAccount(page);
  await line(ana).click();
  await expect(ana.heading("You accepted the example")).toBeVisible();
  await expect(start).toHaveCount(0);
  await expect(
    page.getByRole("link", { name: "Go to # general" }),
  ).toBeVisible();
});
