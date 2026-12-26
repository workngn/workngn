import { expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { threadsOf } from "./thread";

/**
 * The server does at once what the person asks, but the page hears so only when the test says
 * it. "sent" has the requests, such as "PUT 👍".
 */
async function holdAnswers(page: Page) {
  const sent: string[] = [];
  const held: (() => void)[] = [];
  await page.route("**/reactions/*", async (route) => {
    const emoji = decodeURIComponent(
      route.request().url().split("/").at(-1) ?? "",
    );
    sent.push(`${route.request().method()} ${emoji}`);
    const response = await route.fetch();
    await new Promise<void>((go) => held.push(go));
    await route.fulfill({ response });
  });
  async function answer() {
    await expect.poll(() => held.length).toBeGreaterThan(0);
    held.shift()?.();
    await page.waitForTimeout(200); // for the page to do something wrong with it
  }
  return { sent, answer };
}

async function choose(person: Person, text: string, emoji: string) {
  const row = person.message(text);
  await row.hover();
  await row.getByRole("button", { name: "React" }).click();
  await row.getByRole("group").getByRole("button", { name: emoji }).click();
}

test("a late answer doesn't bring back what is gone", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Lunch?");
  await bo.sees("Lunch?");
  const row = bo.message("Lunch?");
  const mine = row.getByRole("button", { name: "👍 You" });

  // Bo takes it back in another tab, before the first tab hears that it was added.
  const { answer } = await holdAnswers(bo.page);
  const other = await bo.page.context().newPage();
  await other.goto(bo.page.url());
  await choose(bo, "Lunch?", "👍");
  await other.getByRole("button", { name: "👍 You" }).click();
  await expect(other.getByRole("button", { name: "👍 You" })).toHaveCount(0);
  // Whoever sees the next message has heard everything before it.
  await ana.say("Next");
  await bo.sees("Next");
  await answer();
  await expect(mine).toHaveCount(0);

  // Ana deletes the message, which stays for its thread.
  const anas = threadsOf(ana);
  await anas.open("Lunch?");
  await anas.reply("At 12");
  await expect(row).toContainText("1 reply");
  await choose(bo, "Lunch?", "👍");
  await expect(anas.inChannel("Lunch?")).toContainText("👍");
  await anas.inChannel("Lunch?").hover();
  await anas.inChannel("Lunch?").getByText("Delete", { exact: true }).click();
  await ana.button("Delete message").click();
  await expect(bo.page.getByText("Message deleted")).toBeVisible();
  await answer();
  await expect(bo.page.getByRole("button", { name: "👍 You" })).toHaveCount(0);
});

test("quick clicks count, and each one shows at once", async ({ open }) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.say("Lunch?");
  await expect(ana.message("Lunch?")).toContainText("Edit"); // it is saved
  const row = ana.message("Lunch?");
  const mine = row.getByRole("button", { name: "👍 You" });
  const { sent, answer } = await holdAnswers(ana.page);

  // Twice the same choice is one choice, and is sent once.
  await row.hover();
  await row.getByRole("button", { name: "React" }).click();
  await row
    .getByRole("group")
    .getByRole("button", { name: "👍" })
    .evaluate((button: HTMLButtonElement) => {
      button.click();
      button.click();
    });
  await expect(mine).toHaveAttribute("aria-pressed", "true"); // before the answer
  await answer();
  expect(sent).toEqual(["PUT 👍"]);

  // Off and on again: the last click wins, whatever was on its way.
  await mine.click();
  await expect(mine).toHaveCount(0);
  await choose(ana, "Lunch?", "👍");
  await expect(mine).toBeVisible();
  await answer();
  await answer();
  expect(sent).toEqual(["PUT 👍", "DELETE 👍", "PUT 👍"]);
  await ana.page.unroute("**/reactions/*");
  await expect(mine).toBeVisible();
  await ana.page.reload();
  await expect(mine).toBeVisible();

  // One that fails goes back to how it was.
  await ana.page.route("**/reactions/*", (route) => route.abort());
  await mine.click();
  await expect(row.getByRole("alert")).toBeVisible();
  await expect(mine).toHaveAttribute("aria-pressed", "true");
});

test("taking a reaction back works even if only the first reply gets lost", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Lunch?");
  await bo.sees("Lunch?");
  const sent: string[] = [];
  let release!: () => void;
  const takenBack = new Promise<void>((resolve) => {
    release = resolve;
  });
  await bo.page.route("**/reactions/*", async (route) => {
    const method = route.request().method();
    sent.push(method);
    if (method !== "PUT") return route.continue();
    await route.fetch();
    await takenBack;
    await route.abort();
  });
  const theirs = ana.message("Lunch?").getByRole("button", { name: "👍 Bo" });
  const mine = bo.message("Lunch?").getByRole("button", { name: "👍 You" });
  try {
    await choose(bo, "Lunch?", "👍");
    await expect(theirs).toBeVisible();
    await mine.click();
    await expect(mine).toHaveCount(0);
  } finally {
    release();
  }
  await expect(theirs).toHaveCount(0);
  await expect(mine).toHaveCount(0);
  expect(sent).toEqual(["PUT", "DELETE"]);
});
