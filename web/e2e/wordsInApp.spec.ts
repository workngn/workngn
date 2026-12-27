import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { createPerson } from "./person";

test("the desktop window keeps its draft and names the app in reports", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.evaluate(() => {
    Object.assign(window, {
      __TAURI_INTERNALS__: {
        invoke: async (request: string) =>
          request === "about" ? { version: "1.2.3" } : undefined,
      },
    });
  });
  await ana.writeBox.fill("Still writing");
  await page.getByRole("link", { name: /^Inbox/ }).click();
  await expect(ana.heading("Inbox")).toBeVisible();
  await page.getByRole("link", { name: /^# general/ }).click();
  await expect(ana.heading("# general")).toBeVisible();
  await expect(ana.writeBox).toHaveValue("Still writing");
  await expect(
    page.getByText("This draft is only in this window."),
  ).toBeVisible();

  // Break the phone menu as in breaking.spec.ts and read the fallback for a blocked copy.
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByRole("button", { name: /^Menu/ })).toBeVisible();
  await page.evaluate(() => {
    Object.defineProperty(navigator, "clipboard", { value: undefined });
    window.matchMedia = () => {
      throw new Error("No screen size");
    };
  });
  await page.getByRole("button", { name: /^Menu/ }).click();
  await expect(ana.heading("Something went wrong here")).toBeVisible();
  await ana.button("Copy details").click();
  await expect(
    page.getByRole("textbox", { name: "Error details" }),
  ).toHaveValue(/\nDesktop app: 1\.2\.3\n/);
});

test("the app doesn't send anyone to a tab for a message changed elsewhere", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await ana.say("Lunch at 12");
  await ana.hasSentAll();
  const page = await ana.page.context().newPage();
  await page.goto(ana.page.url());
  await page.evaluate(() => {
    Object.assign(window, { __TAURI_INTERNALS__: { invoke: async () => {} } });
  });
  const other = createPerson("Ana", page);
  for (const [person, text] of [
    [ana, "Lunch at 1"],
    [other, "Lunch at 2"],
  ] as const) {
    const row = person.message("Lunch at 12");
    await row.hover();
    await row.getByRole("button", { name: "Edit", exact: true }).click();
    await person.page.getByLabel("Edit message").fill(text);
  }
  await ana.button("Save changes").click();
  await expect(
    page.getByText(
      "You changed this message elsewhere while you were writing.",
    ),
  ).toBeVisible();
});
