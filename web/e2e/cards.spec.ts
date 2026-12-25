import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { startProject, title } from "./ticketing";

const toGeneral = async (person: Person) => {
  await person.page.getByRole("link", { name: "# general" }).click();
  await expect(person.heading("# general")).toBeVisible();
};
const cards = ({ page }: Person) =>
  page.getByRole("main").getByRole("link", { name: /PAY-1/ });

test("a message that names a ticket shows it, live, and only to people who can see it", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  const name = "Login fails for everyone whose address has a capital letter";
  await title(ana).fill(name);
  await ana.button("Create ticket").click();
  await expect(ana.heading(name)).toBeVisible();
  const address = ana.page.url();

  // Names that belong to no ticket stay words, and so does code.
  await bo.say("PAY-1 is urgent, unlike PAY-7, UTF-8 and `PAY-1`");
  await expect(cards(bo)).toHaveText(/^PAY-1\s*Login fails for everyone.*Todo/);
  // Eight in a row need more than one line.
  await bo.saveAll([
    ...Array.from({ length: 10 }, (_, i) => `${"PAY-1 ".repeat(8)}again ${i}`),
    ...Array.from({ length: 20 }, (_, i) => `line ${i}`),
    "Last, PAY-1",
  ]);

  // What stands at the end is in view, although the tickets come after the messages.
  await bo.page.reload();
  await expect(cards(bo)).toHaveCount(82);
  await expect(cards(bo).last()).toBeInViewport({ ratio: 1 });

  // On a phone the title gets shorter, and the page no wider.
  const desk = bo.page.viewportSize() ?? { width: 1280, height: 720 };
  await bo.page.setViewportSize({ width: 390, height: 844 });
  const right = await cards(bo)
    .last()
    .evaluate((card) => card.getBoundingClientRect().right);
  expect(right).toBeLessThanOrEqual(390);
  await bo.page.setViewportSize(desk);

  await ana.page.getByLabel("Status").selectOption("In progress");
  await expect(cards(bo).last()).toContainText("In progress");
  await cards(bo).last().click();
  await expect(bo.heading(name)).toBeVisible();
  expect(new URL(bo.page.url()).pathname).toBe(new URL(address).pathname);
  await toGeneral(bo);
  await expect(cards(bo)).toHaveCount(82);

  // The project's channel becomes private, without Bo. What he reads stays in its place.
  const line = bo.message("line 10");
  await line.evaluate((row) => row.scrollIntoView({ block: "center" }));
  const place = async () => (await line.boundingBox())?.y ?? Number.NaN;
  const before = await place();
  await ana.page
    .getByRole("navigation")
    .getByRole("link", { name: "# shop" })
    .click();
  await ana.page.getByRole("link", { name: "Show people" }).click();
  await ana.button("Make channel private").click();
  await ana.button("Make channel private").click(); // the question
  await expect(cards(bo)).toHaveCount(0);
  expect(Math.abs((await place()) - before)).toBeLessThan(2);
  await bo.sees("Last, PAY-1");
  await toGeneral(ana);
  await expect(cards(ana)).toHaveCount(82);
});

test("a card goes away when only the channel of the ticket's thread becomes private", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana); // at home in #shop, which stays public
  const { page } = ana;
  await page.getByRole("link", { name: "All channels" }).click();
  await expect(ana.heading("All channels")).toBeVisible();
  await ana.button("Create channel").click();
  await page.getByLabel("Name").fill("costs");
  await ana.button("Create channel").click();
  await expect(ana.heading("# costs")).toBeVisible();
  const box = page.getByRole("textbox", { name: "Message #costs" });
  await box.fill("Old cards cost too much");
  await box.press("Enter");
  const message = ana.message("Old cards cost too much");
  await message.hover();
  await message.getByRole("link", { name: "Reply", exact: true }).click();
  await ana.button("Create ticket").click();
  await title(ana).fill("What the old cards cost");
  await ana.button("Create ticket").click();
  await expect(
    page.getByRole("link", { name: "PAY-1 What the old cards cost" }).first(),
  ).toBeVisible();

  await bo.say("Have a look at PAY-1 today");
  await expect(cards(bo)).toContainText("What the old cards cost");
  await page.getByRole("link", { name: "Show people" }).click();
  await ana.button("Make channel private").click();
  await ana.button("Make channel private").click(); // the question
  await expect(ana.heading("# costs Private")).toBeVisible();

  // Bo still sees the project, so the page still asks for the name.
  for (const reload of [false, true]) {
    if (reload) await bo.page.reload();
    await bo.sees("Have a look at PAY-1 today");
    await expect(cards(bo)).toHaveCount(0);
    await expect(bo.page.getByRole("main")).not.toContainText("What the old");
    await expect(
      bo.page.getByRole("link", { name: "PAY Checkout" }),
    ).toBeVisible();
  }
});
