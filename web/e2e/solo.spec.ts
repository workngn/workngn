import { expect } from "@playwright/test";
import { test } from "./journey";
import { main, startProject, title } from "./ticketing";

test("with only a name on this computer, the way to a team is in the guide", async ({
  open,
}) => {
  const ana = await open("Ana");
  const { page } = ana;
  await ana.signUp();
  const account = await (await page.request.get("/api/v1/me")).json();
  await page.route("**/api/v1/me", (route) =>
    route.fulfill({ json: { ...account, email: "" } }),
  );
  await page.reload();
  await expect(ana.heading("Welcome, Ana")).toBeVisible();
  await expect(main(ana)).not.toContainText("Ask one of its owners");
  await ana.createWorkspace("Acme");
  const base = new URL(page.url()).pathname.replace(/\/c\/.*/, "");
  const guide = main(ana).getByRole("link", {
    name: "move your work to a server",
  });
  for (const path of ["members", "settings"]) {
    await page.goto(`${base}/${path}`);
    await expect(guide).toHaveAttribute(
      "href",
      "https://workngn.ai/docs/own-computer/#when-others-want-to-join",
    );
    await expect(ana.button("Create invite link")).toHaveCount(0);
    await expect(ana.button("Copy link")).toHaveCount(0);
  }
  await page.goto("/confirm-email");
  await expect(main(ana)).toContainText("This account has no email address.");
  await expect(main(ana)).not.toContainText("from your email");
});

test("a ticket open when a colleague joins explains who can read it", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const link = await ana.createInviteLink();
  await startProject(ana);
  await title(ana).fill("Keep a note");
  await ana.button("Create ticket").click();
  const notes = main(ana).getByText("Keep notes about this ticket here.");
  await expect(notes).toBeVisible();
  await (await open("Bo")).joinWith(link, "Acme");
  await expect(main(ana)).toContainText("Everyone who can see #shop");
  await expect(notes).toHaveCount(0);
});
