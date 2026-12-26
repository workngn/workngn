import { mkdirSync } from "node:fs";
import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { accountButton, openMenu } from "./menu";
import { pageAddress } from "./worker";

// Only the app can start a server that opens an account with a name alone, so the answers about that are
// pretended here. The server's own part is tried in internal/httpapi/here_test.go.
const pictures = process.env.PICTURES;

test("an account with only a name opens by itself, and gets a password later", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const me = await (await page.request.get("/api/v1/me")).json();
  let account = { ...me, email: "" };
  let signedIn = false;
  const codes: unknown[] = [];
  const asked: string[] = [];
  page.on("request", (request) => {
    if (request.url().includes("/api/")) asked.push(request.url());
  });
  await page.route("**/api/v1/me", (route) =>
    signedIn
      ? route.fulfill({ json: account })
      : route.fulfill({
          status: 401,
          json: { code: "opens_in_app", message: "In the app." },
        }),
  );
  await page.route("**/api/v1/one-time-sign-in", (route) => {
    codes.push(route.request().postDataJSON());
    signedIn = codes.length === 1;
    return signedIn
      ? route.fulfill({ json: account })
      : route.fulfill({
          status: 404,
          json: { code: "code_ended", message: "Too late." },
        });
  });
  await page.route("**/api/v1/me/password", (route) => {
    account = { ...me, email: route.request().postDataJSON().email };
    return route.fulfill({ json: account });
  });

  // Without the app, nobody is asked for a password that doesn't exist.
  await page.goto("/sign-in");
  await expect(ana.heading("Open Workngn in the app")).toBeVisible();
  await expect(page.getByLabel("Password")).toHaveCount(0);
  if (pictures) {
    mkdirSync(pictures, { recursive: true });
    await page.screenshot({ path: `${pictures}/in-app.png` });
  }

  asked.length = 0;
  await page.goto("/open#ONE-TIME");
  await openMenu(page);
  const menu = accountButton(page);
  await expect(menu).toContainText("Only on this computer");
  await expect(page).not.toHaveURL(/ONE-TIME|open/);
  expect(codes).toEqual([{ code: "ONE-TIME" }]);
  expect(asked[0]).toBe(`${pageAddress}/api/v1/one-time-sign-in`);

  await menu.click();
  await expect(ana.button("Sign out")).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Change name" })).toBeVisible();
  if (pictures) await page.screenshot({ path: `${pictures}/menu.png` });
  await page.getByRole("link", { name: "Add an email and a password" }).click();
  await expect(ana.heading("Email address and password")).toBeVisible();
  if (pictures) {
    await page.screenshot({ path: `${pictures}/password.png` });
    await page.setViewportSize({ width: 390, height: 760 });
    await expect(accountButton(page)).not.toBeInViewport();
    await page.screenshot({ path: `${pictures}/password-narrow.png` });
    await page.setViewportSize({ width: 1280, height: 720 });
  }
  await page.getByLabel("Email").fill("ana@example.com");
  await page.getByLabel("Password").fill("a few random words");
  await ana.button("Add email and password").click();
  await expect(page.getByRole("alert")).toHaveText(
    "You sign in with ana@example.com.",
  );
  await menu.click();
  await expect(menu).toContainText("ana@example.com");
  await expect(ana.button("Sign out")).toBeVisible();

  // An old link doesn't open anything.
  signedIn = false;
  await page.goto("/open#ONE-TIME");
  await expect(ana.heading("Open Workngn in the app")).toBeVisible();
});
