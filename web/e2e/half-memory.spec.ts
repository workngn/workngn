import { expect } from "@playwright/test";
import { text } from "./choosing";
import { startTeam, test } from "./journey";
import { threadsOf } from "./thread";

test("the third result leads to the decision and back", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  const thread = threadsOf(bo);
  await bo.say("How many days?");
  await thread.open("How many days?");
  const chooser = bo.page.waitForEvent("filechooser");
  await thread.panel.getByRole("button", { name: "Add files" }).click();
  await (await chooser).setFiles([text("refund-window.txt")]);
  await expect(thread.panel.getByRole("progressbar")).toHaveCount(0);
  await thread.reply("Here is the policy");
  await expect(thread.inThread("Here is the policy")).toBeVisible();
  await thread.reply("ok, then 14");
  await expect(thread.inThread("ok, then 14")).toBeVisible();
  await thread.panel.getByRole("button", { name: "Close" }).click();
  await expect(thread.panel).toBeHidden();
  await bo.sayAll(["Refund yesterday", "Refund today"]);
  await bo.hasSentAll();

  const field = page.getByRole("banner").getByRole("searchbox");
  await field.fill("refund");
  await field.press("Enter");
  await expect(ana.heading("Search")).toBeVisible();
  const rows = page
    .getByRole("list", { name: "Messages", exact: true })
    .getByRole("listitem");
  const where = page.getByRole("combobox", { name: "Where" });
  const writer = page.getByRole("combobox", { name: "Written by" });
  await where.selectOption("#general");
  const last = page.getByLabel("Last day");
  await last.fill("2020-01-01");
  await last.press("Enter");
  await expect(
    page.getByText(/Only messages and tickets in #general/),
  ).toBeVisible();
  await last.fill("2099-05-31");
  await last.press("Enter");
  await expect(rows).toHaveCount(3);
  await writer.selectOption("Bo");
  await expect(rows).toHaveCount(3);
  const third = rows.nth(2);
  await expect(third).toContainText("Bo replied in a thread");
  await expect(third.locator("strong")).toHaveText("refund");
  await expect(third).toContainText("Files: refund-window.txt");

  const panel = threadsOf(ana);
  for (const row of [rows.first(), rows.nth(1), third]) {
    const link = row.getByRole("link");
    await link.click();
    await expect(panel.panel).toBeVisible();
    if (row === third) {
      await expect(panel.inThread("Here is the policy")).toBeFocused();
      await expect(panel.panel).toContainText("How many days?");
      const decision = panel.inThread("ok, then 14");
      await expect(decision).toBeVisible();
      await page.evaluate(() => {
        Object.defineProperty(navigator, "clipboard", {
          value: {
            writeText: async (value: string) => {
              document.documentElement.dataset.copied = value;
            },
          },
        });
      });
      await decision.hover();
      await decision.getByRole("button", { name: "Copy link" }).click();
      await expect(
        decision.getByRole("button", { name: "Copied." }),
      ).toBeVisible();
      const url = await page.evaluate(
        () => document.documentElement.dataset.copied,
      );
      if (!url) throw Error("No link copied");
      await bo.page.goto(url);
      await expect(thread.inThread("ok, then 14")).toBeFocused();
    }
    await page.goBack();
    await expect(link).toBeFocused();
  }
  await page.reload();
  await expect(third.getByRole("link")).toBeFocused();
  await expect(page.getByRole("searchbox", { name: "Words" })).toHaveValue(
    "refund",
  );
  await expect(writer.locator("option:checked")).toHaveText("Bo");
  await expect(where.locator("option:checked")).toHaveText("#general");
  await expect(last).toHaveValue("2099-05-31");
});
