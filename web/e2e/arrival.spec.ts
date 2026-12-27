import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openHome } from "./menu";
import { signIn, signOut } from "./signing";

test("someone with one workspace starts in it, and still gets to Home", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  const home = page.getByRole("link", { name: "Home" });
  const chooser = page.getByRole("combobox", {
    name: "Workspace",
    exact: true,
  });
  const channel = bo.heading("# general");
  const welcome = bo.heading("Welcome, Bo");
  const members = page.url().replace(/\/c\/.*$/, "/members");

  await signOut(page);
  await signIn(page, "bo");
  await expect(channel).toBeVisible();

  // The bare address leads there too, and the back button leaves it again.
  await page.goto("about:blank");
  await page.goto(new URL("/", members).href);
  await expect(channel).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL("about:blank");
  await page.goForward();
  await expect(channel).toBeVisible();

  await expect(home).toHaveCount(0); // inside, only the chooser leads out
  await openHome(page);
  await expect(welcome).toBeVisible();
  await expect(chooser.locator("option:checked")).toHaveText("All workspaces");
  await expect(home).toBeVisible();
  await page.reload();
  await expect(welcome).toBeVisible();
  await page.goBack();
  await expect(channel).toBeVisible();
  await page.goForward();
  await expect(welcome).toBeVisible();

  // Another address always wins.
  await page.goto(members);
  await expect(bo.heading("Members")).toBeVisible();

  // With a second workspace, the bare address asks which one.
  await openHome(page);
  await bo.createWorkspace("Beta");
  await page.goto(new URL("/", members).href);
  await expect(welcome).toBeVisible();
});

test("a long password shows the byte limit", async ({ open }) => {
  const ana = await open("Ana");
  const { page } = ana;
  await page.goto("/");
  await page.getByLabel("Setup code").fill(ana.setupCode() ?? "");
  await page.getByLabel("Name").fill("Ana");
  await page.getByLabel("Email").fill("ana@example.com");
  await page.getByLabel("Password").fill("é".repeat(513));
  await ana.button("Create account").press("Enter");
  await expect(
    page.getByText(
      "Use a shorter password. The limit is 1,024 bytes. Some characters take more than one byte.",
    ),
  ).toBeVisible();
});

test("an empty server starts with an account, and Bo's arrival shows", async ({
  open,
}) => {
  const stranger = await open("Stranger");
  const early = stranger.page;
  await early.goto("/"); // finds the new server first, but not its code
  await early.getByLabel("Setup code").fill("GUESSED");
  const hint = "If your team invited you, open its invite link.";
  await expect(early.getByText(hint)).toHaveCount(0);
  await early.getByLabel("Name").fill("Stranger");
  await early.getByLabel("Email").fill("stranger@example.com");
  await early.getByLabel("Password").fill("a few random words");
  await stranger.button("Create account").click();
  await expect(early.getByText("That isn't the setup code.")).toBeVisible();

  const ana = await open("Ana");
  await ana.signUp(); // from the bare address, without choosing anything
  await expect(ana.page.getByRole("main")).toContainText(
    "Write messages in channels and track work in tickets. Agents can write code for those tickets on a Mac, but not yet on one where Workngn was set up with “Use it on this computer”.",
  );
  await ana.createWorkspace("Acme");
  await stranger.page.goto("/");
  await expect(stranger.heading("Sign in")).toBeVisible();
  await early.getByRole("link", { name: "Create an account" }).click();
  await expect(early.getByText(hint)).toBeVisible();
  await expect(early.getByRole("main")).toContainText(
    "You can create an account here if this server lets anyone sign up.",
  );

  // Alone, Ana finds the way to the invitation from her empty direct messages. Bo can't invite.
  await ana.page.getByRole("link", { name: "All direct messages" }).click();
  await ana.page.getByRole("link", { name: "Invite people" }).click();
  await expect(ana.heading("Members")).toBeVisible();
  const advice = ana.page.getByText(/make someone else an owner first/);
  await expect(ana.page.locator(".members > li")).toHaveCount(1);
  await expect(advice).toHaveCount(0);
  await ana.button("Create invite link").click();
  const link = await ana.page.getByLabel("New invite link").inputValue();
  const bo = await open("Bo");
  await bo.joinWith(link, "Acme");
  await expect(advice).toBeVisible();
  await expect(
    ana.page.getByRole("listitem").filter({ hasText: "Member, joined" }),
  ).toContainText("Bo");
  await bo.page.getByRole("link", { name: "Members" }).click();
  await expect(bo.heading("Members")).toBeVisible();
  await expect(bo.page.getByText("Ana", { exact: true })).toBeVisible();
  await expect(bo.heading("Invite people")).toHaveCount(0);

  // The channel says that he joined, but it isn't unread. A real message is.
  const general = ana.page.getByRole("link", { name: "general" });
  await expect(general).toHaveAccessibleName("# general");
  await general.click();
  await expect(ana.page.getByText("Bo joined")).toBeVisible();
});

test("new passwords count emoji once and check bytes before sending", async ({
  open,
}) => {
  const { page } = await open("Ana");
  await page.goto("/");
  const field = page.getByLabel("Password");
  await field.fill("🙂".repeat(11));
  // Whoever is still typing isn't told off, but it can't be sent yet.
  const isValid = () =>
    field.evaluate((input: HTMLInputElement) => input.validity.valid);
  await expect(field).not.toHaveAttribute("aria-invalid", "true");
  expect(await isValid()).toBe(false);
  for (const length of [12, 256]) {
    await field.fill("🙂".repeat(length));
    await expect(field).not.toHaveAttribute("aria-invalid", "true");
    expect(await isValid()).toBe(true);
  }
  await field.fill("🙂".repeat(257));
  await expect(field).toHaveAccessibleDescription(/1,028 bytes/);
});
