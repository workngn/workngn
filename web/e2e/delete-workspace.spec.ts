import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";

test("Ana deletes the workspace, and brings it back", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await bo.say("The plan is ready");
  await expect(ana.message("The plan is ready")).toBeVisible();

  await ana.page.getByRole("link", { name: "Workspace settings" }).click();
  await ana.button("Delete workspace").click();
  const name = ana.page.getByLabel("Type the name of the workspace: Acme");
  const password = ana.page.getByLabel("Your password");
  await expect(name).toBeFocused();
  await ana.button("Keep Acme").click();
  await expect(ana.button("Delete workspace")).toBeFocused();

  await ana.button("Delete workspace").click();
  await password.fill("a few random words");
  await name.fill("Acne");
  await expect(ana.button("Delete Acme")).toHaveAttribute(
    "aria-disabled",
    "true",
  );
  await name.fill("Acme");
  await password.fill("something else");
  await ana.button("Delete Acme").click();
  await expect(ana.page.getByRole("alert")).toHaveText(
    "That isn't your password.",
  );
  await password.fill("a few random words");
  await ana.button("Delete Acme").click();

  await expect(ana.heading("Deleted workspaces")).toBeVisible();
  await expect(ana.page.getByText("Ana deleted it.")).toBeVisible();
  // Bo had it open.
  await expect(bo.heading("You can't open this workspace")).toBeVisible();
  await bo.page.getByRole("link", { name: "See your workspaces" }).click();
  await expect(
    bo.page.getByText("An owner can bring it back until"),
  ).toBeVisible();
  await expect(
    bo.page.getByRole("button", { name: /^Bring back/ }),
  ).toHaveCount(0);

  // Her own channel opens, not the example for a new workspace.
  await ana.button("Bring back Acme").click();
  await expect(ana.heading("# general")).toBeVisible();
  await expect(ana.message("The plan is ready")).toBeVisible();
  await bo.page.reload();
  await bo.page.locator("main").getByRole("link", { name: "Acme" }).click();
  await bo.page.getByRole("link", { name: "# general", exact: true }).click();
  await expect(bo.message("The plan is ready")).toBeVisible();
});

test("whoever has only a name isn't asked for a password", async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  // Only the app can start a server with such an account. The server's part is tried in internal/httpapi.
  const me = await (await page.request.get("/api/v1/me")).json();
  await page.route("**/api/v1/me", (route) =>
    route.fulfill({ json: { ...me, email: "" } }),
  );
  let sent: unknown;
  await page.route("**/deletion", (route) => {
    sent = route.request().postDataJSON();
    return route.fulfill({ status: 204 });
  });
  await page.reload();
  await page.getByRole("link", { name: "Workspace settings" }).click();
  await ana.button("Delete workspace").click();
  await page.getByLabel("Type the name of the workspace: Acme").fill("Acme");
  await expect(page.getByLabel("Your password")).toHaveCount(0);
  await ana.button("Delete Acme").click();
  await expect.poll(() => sent).toEqual({ name: "Acme" });
});
