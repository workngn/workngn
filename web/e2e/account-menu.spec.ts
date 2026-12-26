import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";
import { accountButton, openMenu } from "./menu";

test("on a laptop the whole menu is in view, and the person's name opens the rest", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.setViewportSize({ width: 1280, height: 800 });
  const signOut = ana.button("Sign out");
  const colors = page.getByLabel("Colors");
  await expect(accountButton(page)).toBeVisible();
  await expect(signOut).toHaveCount(0);

  // Nothing hides under the foot or above the top.
  await page.reload();
  await expect(
    page.getByRole("link", { name: "Workspace settings" }),
  ).toBeVisible();
  const hidden = await page
    .locator(".sidebar")
    .evaluate((menu) => menu.scrollHeight - menu.clientHeight);
  expect(hidden).toBe(0);
  const list = page.locator(".menu-scroll");
  const more = await list.evaluate(
    (box) => box.scrollHeight - box.clientHeight,
  );
  expect(more).toBe(0);

  // With the keyboard: open, choose, and Escape leads back.
  await accountButton(page).focus();
  await page.keyboard.press("Enter");
  await expect(signOut).toBeVisible();
  await page.keyboard.press(tabKey(page));
  await expect(colors).toBeFocused();
  await colors.selectOption("Dark");
  await page.keyboard.press(tabKey(page));
  await expect(page.getByRole("link", { name: "Change name" })).toBeFocused();
  const about = page.locator(".about");
  await expect(about).toContainText("Workngn dev");
  await expect(
    about.getByRole("link", { name: "Source code" }),
  ).toHaveAttribute("href", /^https:\/\/github\.com\/workngn\/workngn/);
  await expect(about.getByRole("link", { name: "Licenses" })).toHaveAttribute(
    "href",
    "/licenses.txt",
  );
  await page.keyboard.press("Escape");
  await expect(signOut).toHaveCount(0);
  await expect(accountButton(page)).toBeFocused();

  // A click elsewhere closes it, and so does going to another place.
  await accountButton(page).click();
  await ana.heading("# general").click();
  await expect(signOut).toHaveCount(0);
  await accountButton(page).click();
  await page.getByRole("link", { name: "Members" }).click();
  await expect(signOut).toHaveCount(0);
});

test("on a phone, Escape closes the person's part before the menu", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  await page.setViewportSize({ width: 360, height: 640 });
  await openMenu(page);
  await accountButton(page).click();
  await expect(bo.button("Sign out")).toBeInViewport();
  await page.keyboard.press("Escape");
  await expect(bo.button("Sign out")).toHaveCount(0);
  await expect(accountButton(page)).toBeInViewport();
  await page.keyboard.press("Escape");
  await expect(accountButton(page)).not.toBeInViewport();
});

test("a lost reply leaves sign-out in doubt", { tag: "@webkit" }, async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.route("**/api/v1/session", (route) =>
    route.request().method() === "DELETE" ? route.abort() : route.continue(),
  );
  await accountButton(page).click();
  await ana.button("Sign out").press("Enter");
  await expect(page.getByRole("alert")).toHaveText(
    "No reply from the server. You may still be signed in. Reload the page. If you're still signed in, sign out again.",
  );
});

test("the account menu shows the whole email address", {
  tag: "@webkit",
}, async ({ open }) => {
  const name = "averylongaddresswithoutbreaksfortesting";
  const person = await open(name);
  await person.signUp();
  await person.createWorkspace("Acme");
  const { page } = person;
  for (const width of [1280, 320]) {
    await page.setViewportSize({ width, height: 720 });
    await openMenu(page);
    const account = accountButton(page);
    await account.press("Enter");
    const email = account.getByText(`${name}@example.com`, { exact: true });
    await expect(email).toBeInViewport({ ratio: 1 });
    expect(
      await email.evaluate(
        (el) =>
          el.scrollWidth <= el.clientWidth &&
          el.scrollHeight <= el.clientHeight,
      ),
    ).toBe(true);
    await page.keyboard.press("Escape");
  }
});

test("Bo changes his name on a phone and Ana sees it on his old message", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await bo.say("Before the change");
  const old = ana.message("Before the change");
  await expect(old).toContainText("Bo");
  await ana.page.getByRole("link", { name: "Members" }).click();
  const members = ana.page.locator(".members");
  await expect(members).toContainText("Bo");

  await openMenu(bo.page);
  await accountButton(bo.page).click();
  await bo.page.getByRole("link", { name: "Change name" }).click();
  await expect(bo.heading("Your name")).toBeVisible();
  const field = bo.page.getByRole("textbox", { name: "Name" });
  await expect(field).toHaveValue("Bo");
  await field.fill("   ");
  await bo.button("Save name").click();
  await expect(bo.page.getByRole("alert")).toHaveText(
    "The name needs a visible character, and at most 80 in all.",
  );
  await expect(field).toHaveValue("   ");
  await field.fill("  Beau  ");
  await bo.button("Save name").click();
  await expect(field).toHaveValue("Beau");
  await expect(members).toContainText("Beau");
  await openMenu(bo.page);
  await expect(accountButton(bo.page)).toContainText("Beau");
  await bo.page.goBack(); // closes the menu
  await expect(bo.heading("Your name")).toBeVisible();
  await expect(accountButton(bo.page)).toBeHidden();
  await bo.page.goBack();
  await bo.say("After the change");
  await expect(bo.message("After the change")).toContainText("Beau");

  await ana.page.goBack();
  await ana.page.reload();
  await expect(old).toContainText("Beau");
});

test("inside the desktop app, the menu leads to its list of servers", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  type InApp = Window & { asked: string[] };
  const start = async (canSwitch?: boolean) => {
    await page.addInitScript((canSwitch) => {
      const own = window as unknown as InApp;
      own.asked = [];
      Object.assign(window, {
        __TAURI_INTERNALS__: {
          invoke: async (request: string) => {
            own.asked.push(request);
            return request === "about" ? { connected: true, canSwitch } : null;
          },
        },
      });
    }, canSwitch);
    await page.reload();
    await accountButton(page).click();
    await expect(ana.button("Sign out")).toBeVisible();
  };
  await expect(ana.button("Switch server")).toHaveCount(0);

  await start(true);
  await ana.button("Switch server").click();
  await expect
    .poll(() => page.evaluate(() => (window as unknown as InApp).asked))
    .toContain("switch_server");

  await start(); // an older app doesn't know the request
  await expect
    .poll(() => page.evaluate(() => (window as unknown as InApp).asked))
    .toContain("about");
  await expect(ana.button("Switch server")).toHaveCount(0);
});
