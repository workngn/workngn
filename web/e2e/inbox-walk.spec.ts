import { expect } from "@playwright/test";
import { agentTeam } from "./agentRuns";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { signOut } from "./signing";
import { threadsOf } from "./thread";
import { main, openProject, startProject, title } from "./ticketing";

function walk({ page }: Person) {
  const strip = page.locator(".inbox-strip");
  const items = page.getByRole("list", { name: "Your inbox" }).locator("> li");
  return {
    strip,
    items,
    inbox: page.getByRole("link", { name: /^Inbox/ }),
    button: (name: string) => strip.getByRole("button", { name, exact: true }),
    position: (n: number, total: number) =>
      expect(strip.getByRole("status")).toHaveText(`Inbox, ${n} of ${total}`),
  };
}

test("four clicks per result from the inbox", async ({ open, newRunner }) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  const { page } = ana;
  await laptop.showChanges("PAY");
  await laptop.run();
  laptop.letAgentFinish();
  for (let n = 1; n <= 3; n++) {
    if (n > 1) await openProject(ana);
    await title(ana).fill(`Order ${n}`);
    await ana.button("Create ticket").click();
    await expect(ana.heading(`Order ${n}`)).toBeVisible(); // the form has an assignee too
    await page.getByLabel("Assignee").selectOption("Claude");
    await ana.button("Start Claude").click();
    // On a busy computer, the copy for an agent takes a while.
    await expect(page.getByLabel("Status")).toHaveValue("in_review", {
      timeout: 30_000,
    });
  }

  const { strip, items, inbox, button, position } = walk(ana);
  const read = main(ana).getByRole("link", { name: "Read the changes" });
  await read.click();
  await expect(ana.heading("What Claude changed")).toBeVisible();
  await expect(strip).toHaveCount(0);
  await inbox.click();
  await items.first().getByRole("link", { name: "Open run" }).click();
  const clicks = await page.evaluateHandle(() => {
    const count = { value: 0 };
    document.addEventListener("click", () => count.value++, true);
    return count;
  });
  for (let n = 1; n <= 3; n++) {
    await expect(ana.heading(`Order ${4 - n}`)).toBeVisible();
    await position(n, 3);
    await read.click();
    await expect(ana.heading("What Claude changed")).toBeVisible();
    await position(n, 3);
    if (n === 3) {
      // The way back to the ticket keeps the place too. These two clicks are extra.
      await main(ana).getByRole("link", { name: "Order 1" }).click();
      await position(n, 3);
      await read.click();
      await position(n, 3);
      await clicks.evaluate((count) => {
        count.value -= 2;
      });
    }
    await ana.button("Accept result").click();
    await page
      .getByRole("group", { name: /^Accept the result/ })
      .getByRole("button", { name: "Accept result" })
      .click();
    await expect(ana.heading("Accepted by Ana")).toBeVisible();
    await position(n, 3);
    await button(n < 3 ? "Next" : "Back to the inbox").click();
    expect(await clicks.evaluate((count) => count.value)).toBe(4 * n);
  }
  await expect(ana.heading("Nothing waits for you")).toBeVisible();
});

for (const keyboard of [false, true]) {
  test(`ten inbox entries with the ${keyboard ? "keyboard" : "mouse"}`, async ({
    open,
  }) => {
    const { ana, bo } = await startTeam(open);
    await ana.saveAll(
      Array.from({ length: 9 }, (_, i) => `<@channel> Order ${i + 1}.`),
    );
    await startProject(ana);
    await title(ana).fill("Check the orders");
    await ana.button("Create ticket").click();
    await ana.page.getByLabel("Assignee").selectOption("Bo");
    const { page } = bo;
    const { items, inbox, button, position } = walk(bo);
    await expect(inbox).toHaveAccessibleName("Inbox 10 waiting for you");
    const first = items.first().getByRole("link", { name: "Open ticket" });
    if (keyboard) {
      await inbox.press("Enter");
      await expect(bo.heading("Inbox")).toBeFocused();
      await expect(first).toBeVisible();
      for (
        let i = 0;
        i < 10 &&
        !(await first.evaluate((el) => el === document.activeElement));
        i++
      )
        await page.keyboard.press(tabKey(page));
      await expect(first).toBeFocused();
      await page.keyboard.press("Enter");
    } else {
      await inbox.click();
      await first.click();
    }
    await expect(bo.heading("Check the orders")).toBeFocused();
    await expect(page.getByRole("link", { name: "Next ticket" })).toHaveCount(
      0,
    );
    for (let n = 1; n <= 10; n++) {
      await position(n, 10);
      if (n === 10) break;
      if (keyboard) {
        await page.keyboard.press(`Shift+${tabKey(page)}`);
        await expect(button("Next")).toBeFocused();
        await page.keyboard.press("Enter");
      } else await button("Next").click();
      await expect(
        threadsOf(bo)
          .panel.locator(".message")
          .filter({ hasText: `Order ${10 - n}.` }),
      ).toBeFocused();
    }
    await expect(button("Next")).toHaveCount(0);
    await expect(button("Back to the inbox")).toBeVisible();
    // Going through them marks nothing as done.
    await expect(button("Mark as done")).toBeVisible();
    await expect(inbox).toHaveAccessibleName("Inbox 10 waiting for you");
    await page.reload();
    await position(10, 10);
    await page.goBack();
    await expect(items.last().getByRole("link")).toBeFocused();
    await expect(items.last()).toContainText("Order 1.");
  });
}

test("drafts, live completion, a refusal and new arrivals", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.saveAll(
    ["Last", "Middle", "First"].map((word) => `<@channel> ${word}`),
  );
  const { page } = bo;
  const { strip, inbox, items, button, position } = walk(bo);
  await inbox.click();
  await expect(items).toHaveCount(3);
  const other = await page.context().newPage();
  await other.goto(page.url());
  await items.first().getByRole("link").click();
  await position(1, 3);
  const address = page.url();
  await page.route(
    "**/inbox/*/done",
    (route) =>
      route.fulfill({
        status: 409,
        json: { code: "conflict", message: "Try again later." },
      }),
    { times: 1 },
  );
  await button("Mark as done").click();
  await expect(strip.getByRole("alert")).toContainText("Try again later.");
  await expect(button("Mark as done")).toBeVisible();
  await button("Mark as done").click();
  await expect(button("Take back")).toBeVisible();
  await expect(inbox).toHaveAccessibleName("Inbox 2 waiting for you");
  await button("Take back").click();
  await expect(inbox).toHaveAccessibleName("Inbox 3 waiting for you");
  // What came back above the others waits there behind "Show 1 new".
  await other.reload();
  const elsewhere = other.getByRole("list", { name: "Your inbox" });
  for (const word of ["Middle", "First"])
    await elsewhere
      .getByRole("listitem")
      .filter({ hasText: word })
      .getByRole("button", { name: /Mark as done/ })
      .click();
  await expect(button("Take back")).toBeVisible();
  await expect(inbox).toHaveAccessibleName("Inbox 1 waiting for you");
  await ana.saveAll(["<@channel> Later", "<@channel> Latest"]);
  await expect(strip.getByText("2 new")).toBeVisible();
  await position(1, 3);
  await threadsOf(bo).box.fill("Keep this reply");
  await button("Next").click();
  await position(3, 3);
  await expect(threadsOf(bo).panel).toContainText("Last");
  await button("Previous").click();
  await position(2, 3);
  await button("Previous").click();
  await expect(threadsOf(bo).box).toHaveValue("Keep this reply");
  await threadsOf(bo).box.fill("");
  await inbox.click();
  await expect(strip).toHaveCount(0);
  await expect(items).toHaveCount(3);
  await page.goto(address);
  await expect(threadsOf(bo).panel).toContainText("First");
  await expect(strip).toHaveCount(0);
});

test("the strip fits above the reply at 320 pixels", async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await bo.page.setViewportSize({ width: 320, height: 640 });
  await ana.say("<@channel> Read this");
  await openMenu(bo.page);
  const { strip, items, inbox, button, position } = walk(bo);
  await inbox.tap();
  await items.first().getByRole("link").tap();
  await position(1, 1);
  await button("Mark as done").tap();
  await expect(strip).toContainText("Nothing waits for you.");
  await expect(threadsOf(bo).box).toBeInViewport();
  expect(
    await strip.evaluate((el) => {
      const bounds = el.getBoundingClientRect();
      return [...el.querySelectorAll("button")].every((button) => {
        const rect = button.getBoundingClientRect();
        return (
          rect.width >= 44 &&
          rect.height >= 44 &&
          rect.left >= 0 &&
          rect.right <= innerWidth &&
          rect.top >= bounds.top &&
          rect.bottom <= bounds.bottom
        );
      });
    }),
  ).toBe(true);
  await button("Back to the inbox").tap();
  await expect(bo.heading("Nothing waits for you")).toBeVisible();
});

test("signing out forgets the walk", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("<@channel> Private order");
  const { page } = bo;
  const { inbox, items, position } = walk(bo);
  await inbox.click();
  await items.first().getByRole("link").click();
  await position(1, 1);
  const pages = () =>
    page.evaluate(() =>
      Object.keys(sessionStorage)
        .filter((key) => key.startsWith("page."))
        .map((key) => sessionStorage.getItem(key)),
    );
  expect(JSON.stringify(await pages())).toContain("entries");
  expect(JSON.stringify(await pages())).not.toContain("Private order");
  await signOut(page);
  expect(await pages()).toEqual([]);
});

test("reading a reply updates the strip without a press", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await bo.say("Lunch?");
  await bo.hasSentAll();
  const { inbox, items, button, position } = walk(bo);
  await inbox.click();
  await ana.sees("Lunch?");
  await threadsOf(ana).open("Lunch?");
  await threadsOf(ana).reply("At twelve");
  await items.getByRole("link", { name: "Open thread" }).click();
  await position(1, 1);
  await expect(threadsOf(bo).inThread("At twelve")).toBeFocused();
  await expect(button("Take back")).toBeVisible();
  await expect(inbox).toHaveAccessibleName("Inbox");
});

test("going on from an entry keeps the page and the place in it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.saveAll([
    ...Array.from({ length: 40 }, (_, i) => `Line ${i + 1}.`),
    "<@channel> Look",
  ]);
  const { page } = bo;
  const { inbox, items, strip, position } = walk(bo);
  await inbox.click();
  await items.first().getByRole("link").click();
  await position(1, 1);
  const line = page.locator(".message", { hasText: "Line 20." });
  // Half under the channel's name counts as in view too, and then the name covers the buttons of the line.
  await line.evaluate((el) => el.scrollIntoView({ block: "center" }));
  const before = await line.elementHandle();
  await line.hover();
  await line.getByRole("link", { name: "Reply" }).click();
  await expect(strip).toHaveCount(0);
  await expect(threadsOf(bo).panel).toContainText("Line 20.");
  await expect(line.first()).toBeInViewport();
  expect(await before?.evaluate((el) => el.isConnected)).toBe(true);
});
