import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { startProject, title } from "./ticketing";

/** What someone does and sees when they jump to a place. */
function switcherOf({ page }: Person) {
  const window = page.getByRole("dialog", { name: "Jump to" });
  return {
    window,
    opener: page.getByRole("button", { name: "Jump to…" }),
    field: window.getByRole("combobox"),
    places: window.getByRole("option"),
    active: window.locator('[role="option"][aria-selected="true"]'),
    open: () => page.keyboard.press("ControlOrMeta+k"),
  };
}

test("Jump to leaves character selection and AltGr alone", async ({ open }) => {
  const { ana } = await startTeam(open);
  const jump = switcherOf(ana);
  const mac = await ana.page.evaluate(() =>
    /Mac|iPhone|iPad/.test(navigator.userAgent),
  );
  const key = { key: "k", code: "KeyK", metaKey: mac, ctrlKey: !mac };
  await ana.writeBox.focus();
  for (const extra of [
    { isComposing: true },
    { keyCode: 229 },
    { modifierAltGraph: true },
  ]) {
    await ana.writeBox.dispatchEvent("keydown", { ...key, ...extra });
    await expect(jump.window).toHaveCount(0);
    await expect(ana.writeBox).toBeFocused();
  }
  await jump.open();
  await expect(jump.field).toBeFocused();
});

test("Ana jumps with the keyboard, and her text stays", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Search is slow");
  await ana.button("Create ticket").last().click();
  await expect(ana.heading("Search is slow")).toBeVisible();
  const ticketAddress = ana.page.url();
  const jump = switcherOf(ana);

  await jump.open();
  await expect(jump.field).toBeFocused();
  await jump.field.fill("gen");
  await expect(jump.active).toContainText("general");
  await ana.page.keyboard.press("Enter");
  await expect(ana.heading("# general")).toBeVisible();
  await expect(jump.window).toHaveCount(0);
  await expect(ana.writeBox).toBeFocused();

  // Escape goes back to the same spot in the text.
  await ana.writeBox.fill("Half a thought");
  await ana.page.keyboard.press("ArrowLeft");
  await jump.open();
  await ana.page.keyboard.type("xyz");
  await expect(jump.window).toContainText("Nothing found");
  // The computer's correction would lie over the first result and take the click.
  const typed = jump.window.getByRole("combobox");
  await expect(typed).toHaveAttribute("autocorrect", "off");
  await expect(typed).toHaveAttribute("autocapitalize", "off");
  await expect(typed).toHaveAttribute("spellcheck", "false");
  await ana.page.keyboard.press("Escape");
  await expect(jump.window).toHaveCount(0);
  await expect(ana.writeBox).toBeFocused();
  await ana.page.keyboard.type("!");
  await expect(ana.writeBox).toHaveValue("Half a though!t");

  // A number leads to its ticket, also when Enter comes before the answer.
  await jump.open();
  await ana.page.keyboard.type("pay-1");
  await ana.page.keyboard.press("Enter");
  await expect(ana.heading("Search is slow")).toBeVisible();
  await expect(ana.page).toHaveURL(ticketAddress);

  // Without typing, the last places, without the one that is open.
  await jump.open();
  await expect(jump.places).toHaveText([/general/, /PAY Checkout/, /shop/]);
  await ana.page.keyboard.press("ArrowDown");
  await expect(jump.active).toContainText("PAY Checkout");
  await ana.page.keyboard.press("ArrowUp");
  await ana.page.keyboard.press("Enter");
  await expect(ana.writeBox).toHaveValue("Half a though!t");
  await jump.open();
  await expect(jump.places.first()).toHaveText(/PAY-1\s*Search is slow/);
  // The same keys close it again.
  await jump.open();
  await expect(jump.window).toHaveCount(0);
});

test("an exact name and a ticket number come before a recent channel", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Refund fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Refund fails")).toBeVisible();
  await ana.page.getByRole("link", { name: "All channels" }).click();
  await ana.button("Create channel").click();
  await ana.page.getByLabel("Name").fill("bo-pay1");
  await ana.button("Create channel").click();
  await expect(ana.heading("# bo-pay1")).toBeVisible();

  const jump = switcherOf(ana);
  await jump.open();
  await jump.field.fill("BÓ");
  await expect(jump.places).toHaveText([/Bo/, /bo-pay1/]);
  await jump.field.fill("pay1");
  await expect(jump.places).toHaveText([/PAY-1\s*Refund fails/, /bo-pay1/]);
  await jump.field.press("Escape");

  const field = ana.page
    .getByRole("banner")
    .getByRole("searchbox", { name: "Search" });
  await field.fill("BÓ");
  await field.press("Enter");
  const places = ana.page.getByRole("list", { name: "Places", exact: true });
  await expect(places.getByRole("listitem")).toHaveText([/Bo/, /bo-pay1/]);
});

test("a person without a conversation, and nothing that is hidden", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.page.getByRole("link", { name: "All channels" }).click();
  await ana.button("Create channel").click();
  await ana.page.getByLabel("Name").fill("secret-plans");
  await ana.page.getByLabel("Who can see it").selectOption("private");
  await ana.button("Create channel").click();
  await expect(ana.heading("# secret-plans Private")).toBeVisible();

  const bos = switcherOf(bo);
  await bos.opener.click();
  await bos.field.fill("secret");
  await expect(bos.window).toContainText("Nothing found");

  // The page for searching finds places too, and says nothing about the hidden ones.
  await bo.page.keyboard.press("Escape");
  const field = bo.page
    .getByRole("banner")
    .getByRole("searchbox", { name: "Search" });
  const found = bo.page.getByRole("list", { name: "Places", exact: true });
  const search = async (words: string) => {
    await field.fill(words);
    await field.press("Enter");
  };
  await search("secret");
  await expect(bo.heading("Nothing found")).toBeVisible();
  await expect(found).toHaveCount(0);
  await search("gén");
  await expect(found.getByRole("listitem")).toHaveCount(1);
  await expect(found.getByRole("link", { name: /general/ })).toBeVisible();
  await search("ana");
  await expect(found.getByRole("listitem")).toHaveCount(1);
  await bos.opener.click();
  await bos.field.fill("ana");
  await bos.places.filter({ hasText: "Ana" }).click();
  await expect(bo.heading("Ana")).toBeVisible();

  // Someone who loses a place finds it no longer, also not among the last ones.
  await ana.page.getByRole("link", { name: "Show people" }).click();
  await ana.page
    .getByLabel("Add someone from the workspace")
    .selectOption("Bo");
  await ana.button("Add person").click();
  await expect(ana.page.getByText("You added Bo.")).toBeVisible();
  await bos.open();
  await bos.field.fill("secret");
  await bo.page.keyboard.press("Enter");
  await expect(bo.heading("# secret-plans Private")).toBeVisible();
  await search("secret");
  await expect(found).toContainText("secret-plans");
  await bo.page.getByRole("link", { name: "# general" }).click();
  await expect(bo.heading("# general")).toBeVisible();
  await bos.open();
  await expect(bos.places.first()).toContainText("secret-plans");
  await ana.button("Remove Bo").click();
  await ana.button("Remove Bo").click(); // the question
  await expect(bos.places.filter({ hasText: "secret-plans" })).toHaveCount(0);
});

test("it stays open when a page arrives that was already on its way", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const jump = switcherOf(ana);
  const { page } = ana;
  /** Goes away and opens the window in the same moment, so the page can only arrive after it. */
  const leaveAndOpen = (way: "click" | "back") =>
    page.evaluate((way) => {
      const mac = /Mac|iPhone|iPad/.test(navigator.userAgent);
      const press = () =>
        document.body.dispatchEvent(
          new KeyboardEvent("keydown", {
            key: "k",
            code: "KeyK",
            metaKey: mac,
            ctrlKey: !mac,
            bubbles: true,
          }),
        );
      if (way === "click") {
        document
          .querySelector<HTMLElement>('.sidebar a[href$="/inbox"]')
          ?.click();
        return press();
      }
      window.addEventListener("popstate", press, { once: true });
      history.back();
    }, way);

  await leaveAndOpen("click");
  await expect(page).toHaveTitle(/^Inbox/);
  await expect(jump.field).toBeFocused();
  await jump.field.fill("general");
  await expect(jump.active).toContainText("general");
  await page.keyboard.press("Escape");
  await expect(jump.window).toHaveCount(0);

  // Its step in the history goes a moment after it.
  await expect
    .poll(() => page.evaluate(() => history.state?.overPage))
    .toBeUndefined();
  await leaveAndOpen("back");
  await expect(page).toHaveTitle(/^#general/);
  await expect(jump.field).toBeFocused();

  // Back closes it, and the page stays.
  await page.goBack();
  await expect(jump.window).toHaveCount(0);
  await expect(page).toHaveTitle(/^#general/);
});

test("on a phone, from the menu", { tag: "@webkit-first" }, async ({
  open,
}) => {
  const { bo } = await startTeam(open, { phone: true });
  const jump = switcherOf(bo);
  await openMenu(bo.page);
  await jump.opener.tap();
  await expect(jump.field).toBeFocused();
  // Escape closes only the window, not the menu behind it.
  await bo.page.keyboard.press("Escape");
  await expect(jump.window).toHaveCount(0);
  await expect(jump.opener).toBeFocused();
  await jump.opener.tap();
  await jump.window.getByRole("button", { name: "Close" }).tap();
  await expect(jump.window).toHaveCount(0);
  await jump.opener.tap();
  await jump.field.fill("an");
  await jump.places.filter({ hasText: "Ana" }).tap();
  await expect(bo.heading("Ana")).toBeVisible();
  await expect(jump.opener).toBeHidden(); // the menu closed too
});

test("outside a workspace, it leads into one", async ({ open }) => {
  const { ana } = await startTeam(open);
  await ana.page
    .getByRole("combobox", { name: "Workspace", exact: true })
    .selectOption("All workspaces");
  await expect(ana.heading("Welcome, Ana")).toBeVisible();
  const jump = switcherOf(ana);
  await jump.open();
  await expect(jump.active).toContainText("Acme");
  await ana.page.keyboard.press("Enter");
  await expect(ana.heading("# general")).toBeVisible();
});

test("the search opens a conversation with a person it found", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const field = bo.page
    .getByRole("banner")
    .getByRole("searchbox", { name: "Search" });
  await field.fill("ana");
  await field.press("Enter");
  await bo.page
    .getByRole("list", { name: "Places", exact: true })
    .getByRole("button", { name: /Ana/ })
    .click();
  await expect(bo.heading("Ana")).toBeVisible();
  await expect(bo.page.getByLabel("Message Ana")).toBeVisible();
});

test("Enter with no match leaves Jump to open for a shorter name", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await ana.page.getByRole("link", { name: /^Inbox/ }).click();
  await expect(ana.heading("Inbox")).toBeVisible();
  const jump = switcherOf(ana);
  await jump.open();
  await jump.field.fill("generalxyz");
  await expect(jump.window).toContainText("Nothing found");
  await jump.field.press("ArrowDown");
  await jump.field.press("Enter");
  await expect(jump.field).toBeFocused();
  await jump.field.fill("gen");
  await expect(jump.active).toContainText("general");
  await jump.field.press("Enter");
  await expect(jump.window).toHaveCount(0);
  await expect(ana.heading("# general")).toBeVisible();
});
