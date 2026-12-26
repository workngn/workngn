import { expect } from "@playwright/test";
import { test } from "./journey";
import type { Person } from "./person";
import { pageAddress } from "./worker";

test.use({ settings: { PUBLIC_URL: pageAddress } });

async function fillIn({ name, page }: Person) {
  await page.getByLabel("Name").fill(name);
  await page.getByLabel("Email").fill(`${name.toLowerCase()}@example.com`);
  await page.getByLabel("Password").fill("a few random words");
}

test("the link from the log creates the first account, and only that one", async ({
  open,
  server,
}) => {
  const link = await server.setupLink();
  expect(link.startsWith(`${pageAddress}/sign-up#`)).toBe(true);
  const ana = await open("Ana");
  const cem = await open("Cem");
  const code = ana.page.getByLabel("Setup code");

  await ana.page.goto(link);
  await expect(ana.heading("Create an account")).toBeVisible();
  await expect(ana.page).toHaveURL(`${pageAddress}/sign-up`);
  await expect(code).toHaveCount(0);

  // The way to the sign-in page and back keeps the code. Loading the page again forgets it.
  await ana.page
    .getByRole("link", { name: "I already have an account" })
    .click();
  await ana.page.getByRole("link", { name: "Create an account" }).click();
  await expect(ana.heading("Create an account")).toBeVisible();
  await expect(code).toHaveCount(0);
  await ana.page.reload();
  await expect(code).toBeVisible();

  // Cem has the page open too, and is a moment later than Ana.
  await cem.page.goto(link);
  await fillIn(cem);
  await ana.page.goto(link);
  await fillIn(ana);
  await ana.button("Create account").click();
  await expect(ana.heading("Welcome, Ana")).toBeVisible();
  await cem.button("Create account").click();
  await expect(
    cem.page.getByText("You need an invitation to create an account."),
  ).toBeVisible();

  await cem.page.goto("about:blank");
  await cem.page.goto(link);
  await expect(cem.heading("This link was already used")).toBeVisible();
  await expect(cem.page).toHaveURL(`${pageAddress}/sign-up`);
  await expect(cem.page.getByLabel("Password")).toHaveCount(0);
  await cem.page.getByRole("link", { name: "Sign in" }).click();
  await expect(cem.heading("Sign in")).toBeVisible();
  await cem.page.getByRole("link", { name: "Create an account" }).click();
  await expect(cem.heading("Create an account")).toBeVisible();
});

test("a link from before a restart asks for the newest code and keeps the rest", async ({
  open,
  server,
}) => {
  const old = await server.setupLink();
  await server.kill();
  await server.start();
  expect((await server.setupLink()) === old).toBe(false);

  const ana = await open("Ana");
  await ana.page.goto(old);
  await fillIn(ana);
  await ana.button("Create account").click();
  await expect(ana.page.getByText("That isn't the setup code.")).toBeVisible();
  await expect(ana.page.getByLabel("Name")).toHaveValue("Ana");
  await expect(ana.page.getByLabel("Password")).toHaveValue(
    "a few random words",
  );

  await ana.page.getByLabel("Setup code").fill(server.setupCode() ?? "");
  await ana.button("Create account").click();
  await expect(ana.heading("Welcome, Ana")).toBeVisible();
});

test.describe("open sign-up", () => {
  test.use({ settings: { PUBLIC_URL: pageAddress, OPEN_SIGN_UP: "true" } });

  test("the first and next person can sign up without a link", async ({
    open,
    server,
  }) => {
    for (const name of ["Ana", "Bo"]) {
      const person = await open(name);
      await person.page.goto("/");
      if (name === "Bo") {
        await person.page
          .getByRole("link", { name: "Create an account" })
          .click();
      }
      await expect(person.heading("Create an account")).toBeVisible();
      await expect(person.page.getByLabel("Setup code")).toHaveCount(0);
      await fillIn(person);
      await person.button("Create account").click();
      await expect(person.heading(`Welcome, ${name}`)).toBeVisible();
    }
    expect(server.setupCode() === undefined).toBe(true);
  });
});
