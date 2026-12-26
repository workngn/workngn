import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { threadsOf } from "./thread";

/** The names that people see in the channel, from top to bottom. */
const names = ({ page }: Person) => page.locator(".channel .byline strong");

test("messages of one person stand together, and each can still do everything", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  await ana.sayAll(["One", "Two", "Three"]);
  await expect(names(ana)).toHaveText(["Ana"]); // also while they are being sent
  await ana.hasSentAll();
  await bo.sees("Three");
  await bo.say("Four");
  await ana.sees("Four");
  await ana.say("Five");
  for (const person of [ana, bo])
    await expect(names(person)).toHaveText(["Ana", "Bo", "Ana"]);

  // The time of a later message shows with the pointer or the keyboard.
  const two = ana.message("Two");
  const time = two.locator("time");
  await expect(time).toHaveCSS("opacity", "0");
  await two.hover();
  await expect(time).toHaveCSS("opacity", "1");
  await page.mouse.move(0, 0);
  await two.getByRole("button", { name: "Edit" }).focus();
  await expect(time).toHaveCSS("opacity", "1");
  await page.keyboard.press("Enter");
  await expect(names(ana)).toHaveText(["Ana", "Ana", "Bo", "Ana"]);
  await page.getByRole("textbox", { name: "Edit message" }).fill("Two!");
  await page.keyboard.press("Enter");
  await expect(ana.message("Two!")).toContainText("(edited)");
  await expect(names(ana)).toHaveText(["Ana", "Bo", "Ana"]);

  // In a thread too.
  await ana.message("Two!").getByRole("link", { name: "Reply" }).click();
  const { panel, box, inThread } = threadsOf(ana);
  for (const text of ["First", "Second"]) {
    await box.fill(text);
    await box.press("Enter");
    await expect(inThread(text)).toBeVisible();
  }
  // Once for the message above, and once for both replies.
  await expect(panel.locator(".byline strong")).toHaveText(["Ana", "Ana"]);

  // What stands below a deleted message starts again with the name.
  await page.keyboard.press("Escape");
  await ana.message("One").hover();
  await ana.message("One").getByRole("button", { name: "Delete" }).click();
  await ana.button("Delete message").click();
  await expect(names(ana).first()).toHaveText("Ana");
  await expect(bo.page.getByText("One", { exact: true })).toHaveCount(0);
});

test("the buttons never cover the text of their own message", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.setViewportSize({ width: 1280, height: 800 });
  const words = "The printer needs the final files by Wednesday evening, or ";
  await ana.sayAll(["First", `One: ${words}`, `Two: ${words}`]);
  await ana.message("First").hover();
  await ana.message("First").getByRole("link", { name: "Reply" }).click();
  await expect(page.getByRole("heading", { name: /^Thread/ })).toBeVisible();
  const channel = page.locator(".history").first();
  for (const start of ["First", "One: ", "Two: "]) {
    const row = channel.locator(".message", { hasText: start });
    await row.hover();
    const bar = row.getByRole("toolbar");
    await expect(bar).toHaveCSS("opacity", "1");
    const room = await row.evaluate((one) => {
      const text = one.querySelector(".text")?.getBoundingClientRect().top ?? 0;
      const buttons = one.querySelector("[role=toolbar]");
      return text - (buttons?.getBoundingClientRect().bottom ?? 0);
    });
    // The letters begin a little below the top of their line.
    expect(room, start).toBeGreaterThan(-4);
    // A mouse gets from the text to them, on the straight way.
    await bar.getByRole("button", { name: "Copy link" }).hover();
    await expect(bar).toHaveCSS("opacity", "1");
  }
});
