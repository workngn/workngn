import { mkdirSync } from "node:fs";
import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { accountButton, openMenu } from "./menu";

const pictures = process.env.PICTURES;

test("Bo deletes his account, and what he wrote stays", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  if (pictures) mkdirSync(pictures, { recursive: true });
  await bo.say("The plan is ready");
  await expect(ana.message("The plan is ready")).toBeVisible();
  await bo.ask("POST", "/workspaces", { name: "Own notes" });
  const second = await bo.page.context().newPage();
  await second.goto(bo.page.url());

  // Ana is the only owner, so she can't go yet.
  await ana.page.goto("/account/delete");
  await expect(
    ana.page.getByText("You're the only owner of a workspace"),
  ).toBeVisible();
  await expect(ana.page.getByLabel("Your password")).toHaveCount(0);
  if (pictures) await ana.page.screenshot({ path: `${pictures}/owner.png` });
  await ana.page.getByRole("link", { name: "Choose an owner of Acme" }).click();
  await expect(ana.heading("Members")).toBeVisible();
  await ana.page.getByRole("link", { name: "# general", exact: true }).click();

  await openMenu(bo.page);
  await accountButton(bo.page).click();
  if (pictures) await bo.page.screenshot({ path: `${pictures}/menu.png` });
  await bo.page.getByRole("link", { name: "Delete account" }).click();
  await expect(bo.page.getByText("the workspace Own notes")).toBeVisible();
  await expect(bo.page.getByText("This can't be undone.")).toBeVisible();
  if (pictures) {
    await bo.page.screenshot({ path: `${pictures}/wide.png`, fullPage: true });
    await bo.page.setViewportSize({ width: 390, height: 1000 });
    await expect(accountButton(bo.page)).not.toBeInViewport();
    await bo.page.screenshot({
      path: `${pictures}/narrow.png`,
      fullPage: true,
    });
    await bo.page.setViewportSize({ width: 1280, height: 720 });
  }
  const password = bo.page.getByLabel("Your password");
  await password.fill("something else");
  await bo.button("Delete my account").click();
  await expect(bo.page.getByRole("alert")).toHaveText(
    "That isn't your password.",
  );
  await password.fill("some other random words");
  await bo.button("Delete my account").click();

  await expect(bo.page.getByText("Your account is deleted.")).toBeVisible();
  if (pictures) await bo.page.screenshot({ path: `${pictures}/gone.png` });
  await expect(second.getByLabel("Password")).toBeVisible(); // his other tab
  await bo.page.getByLabel("Email").fill("bo@example.com");
  await bo.page.getByLabel("Password").fill("some other random words");
  await bo.button("Sign in").click();
  await expect(bo.page.getByRole("alert")).toBeVisible();

  await ana.page.reload();
  await expect(ana.message("The plan is ready")).toContainText(
    "Deleted person",
  );
  if (pictures) await ana.page.screenshot({ path: `${pictures}/stays.png` });
});

test("whoever has only a name types it, and the app opens next", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  // Only the app can start a server with such an account. The server's part is tried in internal/httpapi.
  const me = await (await page.request.get("/api/v1/me")).json();
  let gone = false;
  await page.route("**/api/v1/me", (route) =>
    gone
      ? route.fulfill({
          status: 401,
          json: { code: "opens_in_app", message: "In the app." },
        })
      : route.fulfill({ json: { ...me, email: "" } }),
  );
  let sent: unknown;
  await page.route("**/me/deletion", (route) => {
    if (route.request().method() === "GET") return route.continue();
    sent = route.request().postDataJSON();
    gone = true;
    return route.fulfill({ status: 204 });
  });
  await page.goto("/account/delete");
  await page.getByLabel("Type your name: Bo").fill("Ana");
  await expect(bo.button("Delete my account")).toHaveAttribute(
    "aria-disabled",
    "true",
  );
  await page.getByLabel("Type your name: Bo").fill("Bo");
  await expect(page.getByLabel("Your password")).toHaveCount(0);
  await bo.button("Delete my account").click();
  await expect(bo.heading("Open Workngn in the app")).toBeVisible();
  await expect(page.getByText("Your account is deleted.")).toBeVisible();
  expect(sent).toEqual({ name: "Bo", workspaces: [] });
});
