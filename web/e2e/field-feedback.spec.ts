import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { signOut } from "./signing";
import { openProject, startProject } from "./ticketing";

test("both sign-in fields share one neutral error", async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await signOut(page);
  const email = page.getByLabel("Email");
  const password = page.getByLabel("Password");
  await email.fill("ana@example.com");
  await password.fill(crypto.randomUUID());
  await ana.button("Sign in").click();
  const message = "The email or password is wrong.";
  await expect(page.getByRole("alert")).toHaveText(message);
  for (const field of [email, password]) {
    await expect(field).toHaveAccessibleDescription(message);
    await expect(field).toHaveAttribute("aria-invalid", "true");
  }
});

test("messages and edits describe the error until the text changes", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  for (const editing of [false, true]) {
    if (editing) await ana.button("Edit").click();
    const box = editing ? ana.page.getByLabel("Edit message") : ana.writeBox;
    await box.fill("a".repeat(10_001));
    await box.press("Enter");
    await expect(box).toHaveAccessibleDescription(
      "That's 10,001 characters. A message can have 10,000.",
    );
    await expect(box).toHaveAttribute("aria-invalid", "true");
    await box.fill("Lunch?");
    await expect(box).not.toHaveAttribute("aria-invalid", "true");
    await expect(box).toHaveAccessibleDescription("");
    if (!editing) {
      await box.press("Enter");
      await ana.hasSentAll();
    }
  }
});

test("workspace settings announce a saved name", async ({ open }) => {
  const { ana } = await startTeam(open);
  await ana.page.getByRole("link", { name: "Workspace settings" }).click();
  const form = ana.page.locator(".name-form");
  const status = form.getByRole("status");
  await expect(status).toBeEmpty();
  await form.getByRole("textbox").fill("Acme Shop");
  await ana.button("Rename workspace").click();
  await expect(status).toHaveText("Workspace renamed.");
  await form.getByRole("textbox").fill("Acme Ltd");
  await expect(status).toBeEmpty();
});

test("board columns follow the page heading", async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await openProject(ana);
  await ana.page.getByRole("link", { name: "Board", exact: true }).click();
  const board = ana.page.getByRole("group", { name: /^Board of/ });
  await expect(
    board.getByRole("heading", { name: "Todo", level: 2 }),
  ).toBeVisible();
});
