import { expect, type Page, type Route } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openAccount } from "./menu";

async function hold(page: Page, address: string) {
  let capture!: (route: Route) => void;
  const request = new Promise<Route>((resolve) => {
    capture = resolve;
  });
  await page.route(address, (route) => capture(route), { times: 1 });
  return { request };
}

test("signing out starts once even if the menu opens again", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  let attempts = 0;
  page.on("request", (request) => {
    if (
      request.url().endsWith("/api/v1/session") &&
      request.method() === "DELETE"
    )
      attempts++;
  });
  const { request } = await hold(page, "**/api/v1/session");
  await openAccount(page);
  await ana.button("Sign out").press("Enter");
  const route = await request;
  await expect(ana.button("Signing out…")).toBeDisabled();
  await page.keyboard.press("Escape");
  await openAccount(page);
  await expect(ana.button("Signing out…")).toBeDisabled();
  await ana.button("Signing out…").press("Enter");
  await route.abort();
  await expect(ana.button("Sign out")).toBeEnabled();
  expect(attempts).toBe(1);
});

test("creating an account stays busy through the invitation", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const link = await ana.createInviteLink();
  const bo = await open("Bo");
  const { request } = await hold(bo.page, "**/invitations/accept");
  await Promise.all([
    bo.joinWith(link, "Acme"),
    request.then(async (route) => {
      await expect(bo.button("Creating account…")).toBeDisabled();
      await route.continue();
    }),
  ]);
});

test("only the chosen invite link is cancelling and a lost answer leaves it uncertain", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.getByRole("link", { name: "Members" }).click();
  await ana.button("Create invite link").click();
  const cancel = page.getByRole("button", { name: /^Cancel link/ });
  await expect(cancel).toHaveCount(2);
  const { request } = await hold(page, "**/workspaces/*/invitations/*");
  await cancel.last().click();
  const route = await request;
  await expect(cancel).toHaveCount(1);
  await expect(cancel).toBeEnabled();
  const last = page.locator(".invite li").last();
  await expect(last.getByRole("button")).toHaveText("Cancelling…");
  await expect(last.getByRole("button")).toBeDisabled();
  await route.abort();
  await expect(last).toContainText("may still work");
  await expect(last).not.toContainText("works until");
  await expect(last.getByRole("button")).toBeEnabled();
});
