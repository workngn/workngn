import { expect, type Locator } from "@playwright/test";
import { test } from "./journey";
import { leaveOut, tabKey } from "./keys";

test("Ana does everything with the keyboard", { tag: "@webkit-first" }, async ({
  open,
  server,
}) => {
  leaveOut("firefox", "Tab leaves the page at its end");
  const ana = await open("Ana");
  const { page } = ana;
  const { keyboard } = page;

  /** Moves with Tab, or with another key, until something has the focus. */
  async function moveTo(target: Locator, key = tabKey(page)) {
    await expect(target).toBeVisible();
    for (let i = 0; i < 30; i++) {
      if (await target.evaluate((it) => it === document.activeElement)) return;
      await keyboard.press(key);
    }
    throw new Error(`${key} never reaches ${target}`);
  }
  async function fill(label: string, text: string) {
    await moveTo(page.getByLabel(label));
    await keyboard.type(text);
  }

  await page.goto("/");
  await expect(ana.heading("Create an account")).toBeVisible();
  await fill("Setup code", server.setupCode() ?? "");
  await fill("Name", "Ana");
  await fill("Email", "ana@example.com");
  await fill("Password", "a few random words");
  await keyboard.press("Enter");
  await expect(ana.heading("Welcome, Ana")).toBeVisible();

  await fill("Name", "Acme");
  await keyboard.press("Enter");
  // A new workspace opens with the example.
  await moveTo(page.getByRole("link", { name: "Go to # general" }));
  await keyboard.press("Enter");

  await moveTo(ana.writeBox);
  await keyboard.type("First line");
  await keyboard.press("Shift+Enter");
  await keyboard.type("second line");
  await keyboard.press("Enter");
  await ana.sees("First line second line");
  await expect(ana.writeBox).toBeFocused();
  await expect(ana.writeBox).toHaveValue("");

  // The buttons of a message are one stop for Tab. The arrow keys move between them.
  const reply = page.getByRole("link", { name: "Reply", exact: true });
  await moveTo(reply, `Shift+${tabKey(page)}`);
  await moveTo(ana.button("React"), "ArrowRight");
  await moveTo(ana.button("Edit"), "ArrowRight");
  await keyboard.press("Enter");
  await expect(page.getByLabel("Edit message")).toBeFocused();
  await keyboard.type(", corrected");
  await keyboard.press("Enter");
  await ana.sees("First line second line, corrected");

  await moveTo(ana.button("Delete"), "ArrowRight");
  await keyboard.press("Enter");
  await moveTo(ana.button("Delete message"));
  await keyboard.press("Enter");
  await expect(page.getByText("No messages yet")).toBeVisible();
});
