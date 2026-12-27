import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { startProject } from "./ticketing";

const inbox = ({ page }: Person) => page.getByRole("link", { name: /^Inbox/ });
const waits = (count: number) => `Inbox ${count} waiting for you`;
const items = ({ page }: Person) =>
  page.getByRole("list", { name: "Your inbox" }).locator("> li");

test("the phone first, and then the computer that slept", async ({ open }) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  await ana.say("Have a good time!");
  await bo.sees("Have a good time!");
  await inbox(bo).click();
  await expect(bo.heading("Nothing waits for you")).toBeVisible();
  await bo.loseConnection("now", true);

  await ana.saveAll(Array.from({ length: 80 }, (_, n) => `News ${n + 1}`));
  await ana.saveAll(
    Array.from({ length: 60 }, (_, n) => `<@channel> Question ${n + 1}.`),
  );

  const phone = await open("Bo", { phone: true });
  await phone.signIn("some other random words");
  await expect(phone.page.getByText("Question 60.")).toBeVisible();
  // The closed menu says the number of the inbox, not how many channels are new.
  const menu = phone.page.getByRole("button", { name: /^Menu/ });
  await expect(menu).toHaveAccessibleName("Menu 60 waiting for you");
  await expect(phone.message("News 1")).toBeInViewport();
  await phone.page
    .getByRole("button", { name: /^Go to newest \(\d+\)$/ })
    .tap();
  await expect(phone.page.getByText("Question 60.")).toBeInViewport();
  // What was skipped stays new.
  await expect(phone.button("Go to new messages")).toBeVisible();
  await openMenu(phone.page);
  await expect(
    phone.page.getByRole("link", { name: /^# general.*Mentions you$/ }),
  ).toBeVisible();

  // The computer wakes up, and shows the whole list.
  await bo.getConnectionBack();
  await expect(inbox(bo)).toHaveAccessibleName(waits(60));
  await expect(items(bo)).toHaveCount(50);
  await bo.button("Show earlier").click();
  await expect(items(bo)).toHaveCount(60);
  await expect(
    bo.page.getByRole("link", { name: /^# general.*Mentions you$/ }),
  ).toBeVisible();

  // Something far down is done on the phone. The computer follows, though it's not on the first page.
  await inbox(phone).click();
  await phone.button("Show earlier").click();
  const old = items(phone).filter({ hasText: "Question 3." });
  await old.getByRole("button", { name: "Mark as done" }).click();
  await expect(inbox(bo)).toHaveAccessibleName(waits(59));
  await expect(items(bo).filter({ hasText: "Question 3." })).toHaveCount(0);
  await expect(items(bo).filter({ hasText: "Question 2." })).toBeVisible();
  await expect(menu).toHaveAccessibleName("Menu 59 waiting for you");
});

test("a ticket that others finished doesn't wait any more", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  const workspace = /\/w\/([^/]+)/.exec(ana.page.url())?.[1];
  const acme = `/workspaces/${workspace}`;
  const { projects } = await ana.ask("GET", `${acme}/projects`);
  const bosId = (await bo.ask("GET", "/me")).id;
  const ids: string[] = [];
  for (const title of ["Pay by card", "Pay by phone"]) {
    const path = `${acme}/projects/${projects[0].id}/tickets`;
    const id = crypto.randomUUID();
    const ticket = await ana.ask("POST", path, { id, title });
    ids.push(ticket.id);
    await ana.ask("PATCH", `${acme}/tickets/${ticket.id}`, {
      assigneeId: bosId,
    });
  }
  await expect(inbox(bo)).toHaveAccessibleName(waits(2));
  await ana.ask("PATCH", `${acme}/tickets/${ids[0]}`, { status: "done" });
  await expect(inbox(bo)).toHaveAccessibleName(waits(1));
  await inbox(bo).click();
  await expect(items(bo)).toHaveCount(1);
  await expect(items(bo)).toContainText("Pay by phone");
});

test("a message from another day says which day", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Can you look?");
  await bo.sees("Can you look?");
  const time = bo.page.locator(".message time").last();
  await expect(time).toHaveText(/^\d{1,2}:\d{2}( [AP]M)?$/);
  await bo.page.clock.setFixedTime(Date.now() + 3 * 24 * 60 * 60 * 1000);
  await bo.page.reload();
  await bo.sees("Can you look?");
  await expect(time).toHaveText(/[A-Z][a-z]{2}.*\d{1,2}:\d{2}/);
});
