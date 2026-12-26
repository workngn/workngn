import { expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";

/** Holds back the answers to some requests, or lets them fail, until "go". */
async function hold(page: Page, what: string, fail = false) {
  let go = () => {};
  const free = new Promise<void>((done) => {
    go = done;
  });
  let open = false;
  await page.route(what, async (route) => {
    if (open) return route.continue();
    if (fail) return route.abort();
    await free;
    await route.continue();
  });
  return () => {
    open = true;
    go();
  };
}

test("the inbox heading keeps focus as items load", { tag: "@webkit" }, async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const go = await hold(bo.page, "**/api/v1/workspaces/*/inbox");
  await bo.page.getByRole("link", { name: /^Inbox/ }).click();
  const heading = bo.heading("Inbox");
  await expect(heading).toBeFocused();
  const first = await heading.elementHandle();
  go();
  await expect(bo.heading("Nothing waits for you")).toBeVisible();
  expect(await first.evaluate((node) => node === document.activeElement)).toBe(
    true,
  );
});

test("the phone menu keeps focus while workspaces load", {
  tag: "@webkit",
}, async ({ open }) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  await page.setViewportSize({ width: 375, height: 667 });
  const go = await hold(page, "**/api/v1/workspaces");
  await page.reload();
  const button = page.getByRole("button", { name: /^Menu/ });
  const menu = page.locator(".sidebar");
  await button.click();
  await expect(menu).toBeFocused();
  go();
  const members = menu.getByRole("link", { name: "Members" });
  await expect(members).toBeVisible();
  await expect(button).toHaveAttribute("aria-expanded", "true");
  await expect(menu).toBeFocused();
  await members.click();
  await expect(button).toHaveAttribute("aria-expanded", "false");
  await expect(bo.heading("Members")).toBeVisible();
});

test("Enter still opens the phone menu if the workspaces arrive just before", {
  tag: "@webkit",
}, async ({ open }) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  await page.setViewportSize({ width: 375, height: 667 });
  const go = await hold(page, "**/api/v1/workspaces");
  await page.reload();
  const button = page.getByRole("button", { name: /^Menu/ });
  await button.focus();
  go();
  await expect(bo.heading("# general")).toBeVisible();
  await expect(button).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page.locator(".sidebar")).toBeFocused();
  await expect(
    page.getByRole("link", { name: "All direct messages" }),
  ).toBeVisible();
});

test("a slow workspace says that it loads", async ({ open }) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  const loading = page.getByText("Loading Acme…");
  const go = await hold(page, "**/api/v1/workspaces/*/channels");
  await page.reload();
  await expect(loading).toBeVisible();
  go();
  await expect(bo.heading("# general")).toBeVisible();
  await expect(loading).toHaveCount(0);

  // The same before anybody is known, and while the workspaces are missing.
  for (const what of ["**/api/v1/me", "**/api/v1/workspaces"]) {
    const next = await hold(page, what);
    await page.reload();
    await expect(page.getByText("Loading…")).toBeVisible();
    next();
    await expect(bo.heading("# general")).toBeVisible();
  }
});

test("a workspace that can't be loaded says so, and can be tried again", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  for (const [what, title] of [
    ["**/api/v1/workspaces/*/channels", "Acme can't be shown"],
    ["**/api/v1/workspaces", "Your workspaces can't be shown"],
  ] as const) {
    const go = await hold(page, what, true);
    await page.reload();
    await expect(bo.heading(title)).toBeVisible();
    await expect(bo.button("Copy details")).toBeVisible();
    await expect(page.getByRole("alert")).toContainText(
      "This page keeps trying",
    );
    go();
    await bo.button("Try again").click();
    await expect(bo.heading("# general")).toBeVisible();
  }
});

test("without a server, the page has the frame of signing in", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  const go = await hold(page, "**/api/v1/me", true);
  await page.reload();
  await expect(bo.heading("The server can't be reached")).toBeVisible();
  await expect(bo.button("Copy details")).toBeVisible();
  await expect(page.getByText("the person who runs the server")).toBeVisible();
  await expect(
    page.getByText("The all-in-one workspace for people and agents."),
  ).toBeVisible();
  go();
  await bo.button("Try again").click();
  await expect(bo.heading("# general")).toBeVisible();
});

test("what somebody typed stays while the server is away", async ({ open }) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  await page.getByRole("link", { name: "All channels" }).click();
  await bo.button("Create channel").click();
  await page.getByLabel("Name").fill("half-a-name");
  await page.route("**/api/v1/**", (route) => route.abort());
  await page.evaluate(() => window.dispatchEvent(new Event("focus"))); // asks for everything again
  await expect(page.getByText("The server can't be reached.")).toBeVisible();
  await expect(page.getByLabel("Name")).toHaveValue("half-a-name");
});
