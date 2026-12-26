import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { signOut } from "./signing";

async function browse({ page }: Person) {
  await openMenu(page);
  await page
    .getByRole("navigation", { name: "Direct messages" })
    .getByRole("link", { name: "All direct messages" })
    .click();
  const main = page.getByRole("main");
  const field = main.getByLabel("Find a person or conversation");
  await expect(field).toBeVisible();
  return {
    main,
    field,
    choice: main.getByLabel("Show", { exact: true }),
    rows: main.getByRole("listitem"),
  };
}

test("60 conversations and 200 members fit at 320 pixels", async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const people = Array.from({ length: 200 }, (_, i) => ({
    id: `p${i}`,
    name: `José ${"a".repeat(60)} ${i}`,
  }));
  await page.route("**/workspaces/*/members", async (route) => {
    const response = await route.fetch();
    const data = await response.json();
    data.members.push(
      ...people.map((person) => ({
        ...data.members[0],
        ...person,
        role: "member",
      })),
    );
    await route.fulfill({ response, json: data });
  });
  await page.route("**/direct-messages", (route) =>
    route.fulfill({
      json: {
        conversations: people.slice(0, 60).map((person, i) => ({
          id: `d${i}`,
          people: [person],
          closed: false,
          lastAt: new Date(Date.now() - i * 60000).toISOString(),
        })),
      },
    }),
  );
  await page.reload();
  const { main, field, choice, rows } = await browse(ana);
  await expect(rows).toHaveCount(60);
  await expect(main.getByText("Other people")).toHaveCount(0);
  await page.setViewportSize({ width: 320, height: 720 });
  await field.fill("JOSE");
  await expect(rows).toHaveCount(200);
  await expect(main.getByRole("link")).toHaveCount(60);
  await expect(choice.locator("option:checked")).toHaveText("All (200)");
  await expect(main.locator("time").first()).toHaveAttribute("title", /.+/);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    320,
  );
  expect(
    await main
      .locator("input,select,button,a")
      .evaluateAll((elements) =>
        elements.every((el) => el.getBoundingClientRect().height >= 44),
      ),
  ).toBe(true);
  expect(
    await main
      .locator("time")
      .evaluateAll((times) =>
        times.every(
          (time) =>
            (time.previousElementSibling?.getBoundingClientRect().right ??
              Infinity) <= time.getBoundingClientRect().left,
        ),
      ),
  ).toBe(true);
  await field.fill("199 jose");
  await expect(rows).toHaveCount(1);
  await expect(rows).toContainText("199");
});

test("a slow start only asks once, times out in the row and can be tried again", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  const { main, field } = await browse(ana);
  await field.fill("Not here");
  await expect(main.getByText("No results found.").first()).toBeVisible();
  await expect(
    main.getByText(/open Members and choose Invite people/),
  ).toBeVisible();
  await ana.button("Clear filters").click();
  await expect(field).toBeFocused();
  await field.fill("bO");
  const person = main.getByRole("button", { name: "Bo", exact: true });
  let attempts = 0;
  await page.route("**/direct-messages", (route) => {
    if (route.request().method() === "POST" && ++attempts === 1) return;
    return route.continue();
  });
  await field.press("ArrowDown");
  await expect(person).toBeFocused();
  await person.press("Enter");
  await expect(person).toBeDisabled();
  await person.press("Enter");
  await expect(main.getByText("Opening conversation…")).toBeVisible();
  await expect(main.getByRole("listitem").getByRole("alert")).toContainText(
    "server can't be reached",
    { timeout: 20000 },
  );
  expect(attempts).toBe(1);
  await person.press("Enter");
  await expect(page.getByRole("textbox", { name: "Message Bo" })).toBeFocused();
  expect(attempts).toBe(2);
  const link = bo.page
    .getByRole("navigation", { name: "Direct messages" })
    .getByRole("link", { name: /^Ana/ });
  await expect(link).toHaveCount(0);
  await page.goBack();
  await expect(person).toBeFocused();
  await person.press("Enter");
  const box = page.getByRole("textbox", { name: "Message Bo" });
  await box.fill("Hello Bo");
  await box.press("Enter");
  await expect(link).toBeVisible();
  await page.goBack();
  await expect(main.getByRole("link", { name: /^Bo/ })).toBeFocused();
  await expect(field).toHaveValue("bO");
});

test("a group found by the second name, a new reply and a closed conversation", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const cy = await open("Cy");
  await cy.joinWith(await ana.createInviteLink(), "Acme");
  const { page } = bo;
  const { field, choice, main } = await browse(bo);
  await ana.page.getByRole("link", { name: "New message" }).click();
  const write = ana.page.getByRole("combobox", { name: "Write to" });
  for (const name of ["Bo", "Cy"]) {
    await write.fill(name);
    await write.press("Enter");
  }
  await ana.button("Start conversation").click();
  const box = ana.page.getByRole("textbox", { name: "Message Bo, Cy" });
  await box.fill("Lunch?");
  await box.press("Enter");
  const group = main.getByRole("link", { name: /Ana, Cy/ });
  await expect(group).toContainText("New");
  await field.fill("cY");
  await field.press("ArrowDown");
  await expect(group).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(
    main.getByRole("button", { name: "Cy", exact: true }),
  ).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(group).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(field).toBeFocused();
  await expect(field).toHaveValue("cY");
  await field.press("Escape");
  await expect(field).toHaveValue("");
  await field.fill("cY");
  await choice.selectOption({ label: "Groups (1)" });
  await expect(main.getByText("Other people")).toHaveCount(0);
  await choice.selectOption({ label: "New (1)" });
  await field.press("ArrowDown");
  await page.keyboard.press("Enter");
  await bo.sees("Lunch?");
  await expect(
    page
      .getByRole("navigation", { name: "Direct messages" })
      .getByRole("link", { name: /Ana, Cy/ }),
  ).not.toHaveAccessibleName(/new/i);
  await page.goBack();
  await expect(group).toBeFocused();
  await expect(group).not.toContainText("New");
  await page.reload();
  await expect(group).toBeFocused();
  await expect(group).toBeInViewport();
  await expect(field).toHaveValue("cY");
  await expect(choice.locator("option:checked")).toHaveText("New (0)");
  expect(page.url()).not.toContain("cY");
  await field.fill("cy");
  await expect(group).toHaveCount(0);
  await box.fill("At noon?");
  await box.press("Enter");
  await expect(group).toContainText("New");
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.button("Remove Cy").click();
  await ana.button("Remove Cy").click();
  await expect(group).toContainText("Closed");
  const kept = () =>
    page.evaluate(() =>
      Object.values(sessionStorage).some((value) =>
        value.includes('"directSearch":"cY"'),
      ),
    );
  expect(await kept()).toBe(true);
  await signOut(page);
  expect(await kept()).toBe(false);
});

test("on a phone choosing a person goes straight to writing", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await bo.page.setViewportSize({ width: 320, height: 720 });
  const { main, field } = await browse(bo);
  await field.fill("ana");
  await main.getByRole("button", { name: "Ana", exact: true }).tap();
  const box = bo.page.getByRole("textbox", { name: "Message Ana" });
  await expect(box).toBeFocused();
  await box.fill("Hello Ana");
  await bo.button("Send").tap();
  await expect(
    ana.page
      .getByRole("navigation", { name: "Direct messages" })
      .getByRole("link", { name: /^Bo/ }),
  ).toBeVisible();
  await bo.page.goBack();
  await expect(main.getByRole("link", { name: /^Ana/ })).toBeFocused();
});

test("find the older group among thirty conversations by keyboard at 390 pixels", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const bo = { id: "b", name: "Bo" };
  const cem = { id: "c", name: "Cem" };
  const dan = { id: "d", name: "Dan" };
  const groups = [
    ...Array.from({ length: 28 }, (_, i) => [
      { id: `p${i}`, name: `Pat ${i}` },
    ]),
    [bo, cem, dan],
    [bo, cem],
  ];
  await page.route("**/direct-messages", (route) =>
    route.fulfill({
      json: {
        conversations: groups.map((people, i) => ({
          id: `d${i}`,
          people,
          closed: false,
          lastAt: new Date(Date.now() - i * 60000).toISOString(),
        })),
      },
    }),
  );
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  await page.getByRole("button", { name: /^Menu/ }).press("Enter");
  const menu = page.getByRole("navigation", { name: "Direct messages" });
  await expect(menu.getByText(/Bo, Cem/)).toHaveCount(0);
  await menu.getByRole("link", { name: "All direct messages" }).press("Enter");
  const main = page.getByRole("main");
  await expect(main.getByRole("listitem")).toHaveCount(30);
  const field = main.getByLabel("Find a person or conversation");
  await field.pressSequentially("Cem Bo");
  const rows = main.getByRole("listitem");
  await expect(rows).toHaveCount(2);
  await field.press("ArrowDown");
  await expect(rows.first().getByRole("link")).toBeFocused();
  await page.keyboard.press("ArrowDown");
  const older = rows.last().getByRole("link");
  await expect(older).toBeFocused();
  await expect(older.locator(".w-sign-group")).toHaveText("2");
  await expect(older).toHaveAttribute("href", /\/c\/d29$/);
});
