import { expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openAccount } from "./menu";
import { signIn, signOut } from "./signing";

async function another(page: Page) {
  const other = await page.context().newPage();
  await other.goto(page.url());
  await expect(other.getByRole("heading", { name: "# general" })).toBeVisible();
  return other;
}

test("three tabs keep their own drafts and share colors and shortcuts", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await ana.writeBox.fill("Still thinking");
  const other = await another(page);
  const third = await another(page);
  const box = other.getByRole("textbox", { name: "Message #general" });
  await expect(box).toHaveValue("");
  await box.fill("Ready now");
  await box.press("Enter");
  await ana.sees("Ready now");
  await expect(box).toHaveValue("");
  await other.reload();
  await expect(box).toHaveValue("");
  page.once("dialog", (dialog) => dialog.accept());
  await page.reload();
  await expect(ana.writeBox).toHaveValue("Still thinking");

  await openAccount(page);
  await openAccount(other);
  await other.getByLabel("Colors").selectOption("Dark");
  await expect(page.getByLabel("Colors")).toHaveValue("dark");
  await expect(third.locator("html")).toHaveAttribute("data-theme", "dark");
  for (const tab of [page, other]) {
    await tab.getByRole("button", { name: "Keyboard shortcuts" }).click();
    await expect(tab.getByRole("dialog").getByRole("checkbox")).toBeChecked();
  }
  await other.getByRole("dialog").getByRole("checkbox").uncheck();
  await expect(
    page.getByRole("dialog").getByRole("checkbox"),
  ).not.toBeChecked();
});

test("a full store warns once and leaves the composer usable", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.evaluate(() => {
    Storage.prototype.setItem = () => {
      throw new DOMException("Full", "QuotaExceededError");
    };
  });
  await ana.writeBox.fill("First words");
  const warning = page.getByText(/Drafts and settings may be lost/);
  await expect(warning).toBeVisible();
  await warning.getByRole("button", { name: "Dismiss" }).click();
  await expect(warning).toHaveCount(0);
  await ana.writeBox.fill("More words");
  await expect(ana.writeBox).toHaveValue("More words");
  await expect(warning).toHaveCount(0);
});

test("sign-out clears drafts even when another tab hears no live news", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  await page.routeWebSocket(/\/live/, () => {});
  await page.reload();
  await bo.writeBox.fill("Only for Bo");
  const stored = () =>
    page.evaluate(() => JSON.stringify(sessionStorage).includes("Only for Bo"));
  await expect.poll(stored).toBe(true);
  const other = await another(page);
  await signOut(other);
  await expect.poll(stored).toBe(false);
  await expect(bo.heading("Sign in")).toBeVisible();
  await expect(page.getByText("Only for Bo")).toHaveCount(0);
  await signIn(other, "ana");
  await expect(
    other.getByRole("textbox", { name: "Message #general" }),
  ).toHaveValue("");
  await expect.poll(stored).toBe(false);
});
