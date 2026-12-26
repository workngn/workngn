import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { main, startProject, title } from "./ticketing";

test("a lost workspace reply tells the owner to check before trying again", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  const { page } = ana;
  await page.route("**/workspaces", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    await route.fetch();
    await route.abort();
  });
  await page.getByLabel("Name").fill("Shop");
  await ana.button("Create workspace").click();
  await expect(page.getByRole("alert")).toContainText("Reload Home");
  await expect(page.getByLabel("Name")).toHaveValue("Shop");
  await page.reload();
  await expect(
    page
      .getByLabel("Workspace", { exact: true })
      .locator("option", { hasText: /^Shop$/ }),
  ).toHaveCount(1);
});

test("switching invite links clears the previous join form during lookup", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  for (const person of [bo, await open("Cem")]) {
    const { page } = person;
    await page.route("**/invitations/look-up", (route) =>
      route.fulfill({ json: { workspaceName: "Shop", invitedBy: "Ana" } }),
    );
    await page.goto("/join#one");
    await expect(person.heading("Join Shop")).toBeVisible();
    let finish = () => {};
    const wait = new Promise<void>((resolve) => {
      finish = resolve;
    });
    await page.route("**/invitations/look-up", async (route) => {
      await wait;
      await route.abort();
    });
    try {
      await page.evaluate(() => {
        window.location.hash = "two";
      });
      await expect(page.getByText("Checking invite link…")).toBeVisible();
      await expect(person.heading("Join Shop")).toHaveCount(0);
    } finally {
      finish();
    }
    await expect(
      person.heading("This link can't be checked yet"),
    ).toBeVisible();
    await expect(page.getByText("Ana invited you to Shop.")).toHaveCount(0);
  }
});

test("the ticket explains missing people until assignment works again", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Pack orders");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Pack orders")).toBeVisible();
  await bo.page.goto(ana.page.url());
  await expect(bo.heading("Pack orders")).toBeVisible();
  let answer = () => {};
  const wait = new Promise<void>((resolve) => {
    answer = resolve;
  });
  await ana.page.route("**/members", async (route) => {
    await wait;
    await route.abort();
  });
  await ana.page.reload();
  await expect(main(ana).getByText("Loading people…")).toBeVisible();
  answer();
  const problem = main(ana).getByText("The list of people couldn't be loaded.");
  await expect(problem).toBeVisible();
  await ana.page.unroute("**/members");
  await ana.page.getByLabel("Assignee").selectOption("Bo");
  await expect(problem).toHaveCount(0);
  await expect(
    bo.page.getByLabel("Assignee").locator("option:checked"),
  ).toHaveText("Bo");
  await ana.page.getByLabel("Status", { exact: true }).selectOption("Done");
  await expect(bo.page.getByLabel("Status", { exact: true })).toHaveValue(
    "done",
  );
});
