import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openHome } from "./menu";
import { signOut } from "./signing";
import { threadsOf } from "./thread";
import { openForm, title } from "./ticketing";

test("signing in from an invitation returns to the right team before joining", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openHome(ana.page);
  await ana.createWorkspace("Shop");
  const link = await ana.createInviteLink();
  await signOut(bo.page);
  await bo.page.goto(link);
  await bo.page
    .getByRole("link", { name: "I already have an account" })
    .click();
  // The form for a new account has fields with the same names.
  await expect(bo.heading("Sign in")).toBeVisible();
  await bo.page.getByLabel("Email").fill("bo@example.com");
  await bo.page.getByLabel("Password").fill("some other random words");
  await bo.button("Sign in").click();
  await expect(bo.heading("Join Shop")).toBeVisible();
  await bo.button("Join Shop").click();
  await expect(bo.heading("# general")).toBeVisible();
  await expect(ana.page.getByRole("list").getByText("Bo joined")).toBeVisible();
});

test("cancelling a link stops a person who already has Join open", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openHome(ana.page);
  await ana.createWorkspace("Shop");
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.button("Create invite link").click();
  const field = ana.page.getByLabel("New invite link");
  await bo.page.goto(await field.inputValue());
  await expect(bo.button("Join Shop")).toBeVisible();
  await ana.page.getByRole("button", { name: /^Cancel link/ }).click();
  await expect(field).toHaveCount(0);
  await bo.button("Join Shop").click();
  await expect(bo.page.getByRole("alert")).toContainText("Ask for a new one");
  await openHome(bo.page);
  await expect(bo.heading("Welcome, Bo")).toBeVisible();
  await expect(bo.page.getByRole("link", { name: "Shop" })).toHaveCount(0);
});

test("a welcome written in Members goes to invitees but not to general", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const note = "Start with the shop project.";
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.page.getByLabel("What should they know first?").fill(note);
  await ana.button("Create invite link").click();
  const link = await ana.page.getByLabel("New invite link").inputValue();
  const cem = await open("Cem");
  await cem.page.goto(link);
  await expect(cem.page.getByText(`Ana writes: “${note}”`)).toBeVisible();
  await cem.joinWith(link, "Acme");
  await expect(bo.page.getByRole("list").getByText("Cem joined")).toBeVisible();
  await expect(bo.page.getByRole("main")).not.toContainText(note);
});

test("the only owner must promote someone before stepping down", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.page.getByRole("link", { name: "Members" }).click();
  const promote = ana.button("Make owner Bo");
  await expect(promote).toBeVisible();
  await expect(ana.button("Step down")).toHaveCount(0);
  await expect(ana.button("Leave workspace")).toHaveCount(0);
  await promote.click();
  await promote.click();
  await ana.button("Step down").click();
  await expect(ana.button("Stay an owner")).toBeVisible();
  await ana.button("Step down").click();
  await expect(
    ana.page.getByText("Bo can invite people and change roles."),
  ).toBeVisible();
  await expect(ana.button("Create invite link")).toHaveCount(0);
  await bo.page.getByRole("link", { name: "Members" }).click();
  await expect(bo.button("Make owner Ana")).toBeVisible();
  await expect(bo.button("Step down")).toHaveCount(0);
});

test("a thread with two home projects needs a choice and uses that project's numbers", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  for (const name of ["Shop", "App"]) {
    await page.getByRole("link", { name: "All projects" }).click();
    await ana.button("Create project").click();
    await page.getByLabel("Name", { exact: true }).fill(name);
    await page.getByLabel("Home channel").selectOption("# general");
    await ana.button("Create project").click();
    await expect(ana.heading(name)).toBeVisible();
  }
  await openForm(ana);
  await title(ana).fill("First job");
  await ana.button("Create ticket").click();
  await expect(ana.heading("First job")).toBeVisible();
  await page
    .getByRole("navigation", { name: "Channels" })
    .getByRole("link", { name: "# general" })
    .click();
  const thread = threadsOf(ana);
  await ana.say("Second job");
  await thread.open("Second job");
  const create = thread.panel.getByRole("button", { name: "Create ticket" });
  await create.click();
  const project = thread.panel.getByLabel("Project");
  await expect(project).toHaveValue("");
  await create.click();
  await expect(project).toBeFocused();
  await project.selectOption("App (APP)");
  await create.click();
  await expect(
    thread.panel.getByRole("link", { name: "APP-2 Second job" }),
  ).toBeVisible();
});
