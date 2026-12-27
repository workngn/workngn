import { expect, type Locator, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";

async function startApp(page: Page) {
  await page.setViewportSize({ width: 1200, height: 800 });
  await page.addInitScript(() => {
    // The Mac web view has no Safari version in its name.
    Object.defineProperty(navigator, "userAgent", {
      value: "Mozilla/5.0 (Macintosh; Intel Mac OS X) AppleWebKit/605.1.15",
    });
    Object.assign(window, {
      __TAURI_INTERNALS__: {
        invoke: async (request: string) =>
          request === "about" ? { connected: true } : null,
      },
    });
  });
  await page.reload();
}

test("from a channel to a ticket and back with only the Mac app keys", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page, button, heading } = ana;
  const [, , workspace, , homeChannelId] = new URL(page.url()).pathname.split(
    "/",
  );
  const projects = `/workspaces/${workspace}/projects`;
  const project = await ana.ask("POST", projects, {
    id: crypto.randomUUID(),
    name: "Checkout",
    prefix: "PAY",
    homeChannelId,
  });
  await ana.ask("POST", `${projects}/${project.id}/tickets`, {
    id: crypto.randomUUID(),
    title: "Check the receipt",
    status: "todo",
  });

  const { keyboard } = page;
  const press = (key: string) => keyboard.press(key);
  async function follow(link: Locator, key = tabKey(page)) {
    await expect(link).toBeVisible();
    for (let i = 0; i < 50; i++) {
      if (await link.evaluate((el) => document.activeElement === el)) break;
      await press(key);
    }
    await expect(link).toBeFocused();
    await press("Enter");
  }

  async function jump(text: string) {
    await press("Meta+k");
    const dialog = page.getByRole("dialog", { name: "Jump to" });
    await expect(dialog.getByRole("combobox")).toBeFocused();
    await keyboard.type(text);
    await expect(dialog.locator('[aria-selected="true"]')).toContainText(text);
    await press("Enter");
    await expect(dialog).toHaveCount(0);
  }

  await startApp(page);
  await expect(ana.writeBox).toBeVisible();
  await press("g");
  await press("i");
  await expect(heading("Inbox")).toBeVisible();
  await jump("general");
  await expect(ana.writeBox).toBeFocused();
  await keyboard.type("Ready to check");
  await press("Enter");
  await ana.sees("Ready to check");
  await ana.hasSentAll();
  const row = ana.message("Ready to check");
  const reply = row.getByRole("link", { name: "Reply", exact: true });
  const back = `Shift+${tabKey(page)}`;
  await follow(reply, back);
  const thread = page.getByRole("complementary", {
    name: "Thread in #general",
  });
  await expect(thread.getByRole("textbox", { name: "Reply" })).toBeFocused();
  await keyboard.type("Looks good");
  await press("Enter");
  await expect(thread.getByText("Looks good")).toBeVisible();
  await ana.hasSentAll();
  await press("Escape");
  await expect(thread).toHaveCount(0);
  await expect(reply).toBeFocused();
  await press("ArrowRight");
  const react = row.getByRole("button", { name: "React" });
  await expect(react).toBeFocused();
  await press("Enter");
  await expect(button("👍")).toBeFocused();
  await press("Enter");
  await expect(button("👍 You")).toHaveAttribute("aria-pressed", "true");
  await expect(react).toBeFocused();

  await press("Shift+Slash");
  const help = page.getByRole("dialog", { name: "Keyboard shortcuts" });
  await expect(help).toContainText(
    "Press Option+Tab to reach links and buttons.",
  );
  await press(tabKey(page));
  await expect(help.getByRole("button", { name: "Close" })).toBeFocused();
  await press("Enter");
  await expect(help).toHaveCount(0);
  await expect(react).toBeFocused();

  await jump("Checkout");
  await expect(heading("Checkout")).toBeVisible();
  const main = page.getByRole("main");
  const ticket = main.getByRole("link", { name: /PAY-1 Check the receipt/ });
  await follow(ticket);
  await expect(heading("Check the receipt")).toBeFocused();
  await press("s");
  const status = page.getByRole("combobox", { name: "Status", exact: true });
  await expect(status).toBeFocused();
  await press("b");
  await expect(status.locator("option:checked")).toHaveText("Backlog");
  await expect(status).toHaveAttribute("aria-busy", "false");
  await follow(main.getByRole("link", { name: "Checkout", exact: true }), back);
  await expect(ticket).toBeFocused();
  await jump("general");
  await expect(ana.writeBox).toBeFocused();
  await expect(button("👍 You")).toHaveAttribute("aria-pressed", "true");
});
