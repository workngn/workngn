import { expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";

// Parts of the page break on purpose here. Nothing in the product does that, so the browser itself
// stops working for them: it can't write a time any more, or can't say how wide the screen is.

/** From now on, every message fails while it is drawn. The error quotes a text, as some do. */
const breakTimes = (page: Page) =>
  page.evaluate(() => {
    const all = Intl.DateTimeFormat.prototype;
    const whole = Object.getOwnPropertyDescriptor(all, "format");
    if (!whole) throw new Error("This browser has no times");
    Object.defineProperty(all, "format", {
      configurable: true,
      get() {
        throw new Error("Can't read my secret plan");
      },
    });
    Object.assign(window, {
      repair: () => Object.defineProperty(all, "format", whole),
    });
  });
const repair = (page: Page) =>
  page.evaluate(() => (window as unknown as { repair(): void }).repair());
const consoleOf = (page: Page) => {
  const lines: string[] = [];
  page.on("console", (line) => lines.push(line.text()));
  return lines;
};

test("a broken page leaves the rest working, and keeps what isn't sent", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  const written = consoleOf(page);
  const broken = ana.heading("Something went wrong here");
  const tryAgain = ana.button("Try again");
  const reload = ana.button("Reload");
  const general = page
    .getByRole("navigation", { name: "Channels" })
    .getByRole("link", { name: /^# general/ });
  await ana.say("First words");
  await ana.message("First words").hover();
  await ana.button("Edit").click();
  await page.getByLabel("Edit message").fill("Better words");
  await ana.writeBox.fill("half a thought");
  const chooser = page.waitForEvent("filechooser");
  await ana.button("Add files").click();
  await (await chooser).setFiles({
    name: "notes.txt",
    mimeType: "text/plain",
    buffer: Buffer.from("notes"),
  });
  const files = page.getByRole("list", { name: "Files of this message" });
  await expect(files).toContainText("notes.txt");

  await breakTimes(page);
  await bo.say("Hello Ana");
  await expect(broken).toBeVisible();
  await expect(page.getByText("sent or saved is kept")).toBeVisible();
  await page.evaluate(() => {
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: {
        async writeText(text: string) {
          document.documentElement.dataset.copied = text;
        },
      },
    });
  });
  await tryAgain.focus();
  await page.keyboard.press(tabKey(page));
  await expect(ana.button("Copy details")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(ana.button("Copied.")).toBeVisible();
  const report = await page.evaluate(
    () => document.documentElement.dataset.copied,
  );
  expect(report).toContain("Page: Channel\nProblem: Something went wrong here");
  expect(report).not.toMatch(
    /secret|Acme|\bAna\b|general|words|half a thought|notes\.txt|https?:|\/w\//i,
  );
  // An edit has no other place, so it stands above, ready to copy.
  await expect(page.getByLabel("Edit message")).toHaveValue("Better words");
  await page.getByRole("link", { name: "All channels" }).click();
  await expect(ana.heading("All channels")).toBeVisible();
  await expect(broken).toHaveCount(0);

  // It still doesn't work, so trying again would go on forever.
  await general.click();
  await tryAgain.click();
  await expect(page.getByText("Reloading loses what you")).toBeVisible();
  await expect(reload).toBeVisible();
  await expect(tryAgain).toHaveCount(0);

  await page.getByRole("link", { name: "All channels" }).click();
  await general.click();
  await expect(broken).toBeVisible();
  await repair(page);
  await tryAgain.click();
  await ana.sees("Hello Ana");
  await expect(broken).toHaveCount(0);
  await expect(ana.writeBox).toHaveValue("half a thought");
  await expect(files).toContainText("notes.txt");
  await ana.writeBox.press("Enter");
  await bo.sees("half a thought");
  await expect(bo.page.getByText("notes.txt")).toBeVisible();

  const told = written.filter((line) => line.includes("Something broke in"));
  expect(told[0]).toContain("Something broke in a page: Error");
  expect(written.join("\n")).not.toContain("secret");
});

test("if the whole page breaks, it says so and can be loaded again", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.setViewportSize({ width: 390, height: 844 });
  await ana.writeBox.fill("half a thought");
  await page.evaluate(() => {
    window.matchMedia = () => {
      throw new Error("Can't read my secret plan");
    };
  });
  await page.getByRole("button", { name: /^Menu/ }).click();
  await expect(ana.heading("Something went wrong here")).toBeVisible();
  await expect(page.getByText("Reloading loses what you")).toBeVisible();
  await expect(ana.button("Try again")).toHaveCount(0);
  await page.evaluate(() => {
    Object.defineProperty(navigator, "clipboard", { value: undefined });
  });
  await ana.button("Copy details").press("Enter");
  const field = page.getByRole("textbox", { name: "Error details" });
  await expect(field).toBeFocused();
  const lines = await field.inputValue();
  expect(lines.split("\n")).toHaveLength(7);
  expect(lines).not.toMatch(/secret|half a thought|Acme|general|\bAna\b/i);
  expect(
    await field.evaluate((node: HTMLTextAreaElement) => [
      node.selectionStart,
      node.selectionEnd,
    ]),
  ).toEqual([0, lines.length]);
  let asked = 0;
  page.on("dialog", (dialog) => {
    asked++;
    dialog.accept();
  });
  await ana.button("Reload").click();
  await expect(ana.heading("# general")).toBeVisible();
  expect(asked, "the browser asks first, as always").toBe(1);
});
