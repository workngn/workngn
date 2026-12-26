import { expect } from "@playwright/test";
import { createAgent } from "./agentPages";
import { work } from "./agentRuns";
import { startTeam, test } from "./journey";
import { pretendComputer } from "./pretendComputer";
import { openProject, startProject, title } from "./ticketing";

test("six tickets from the evening queue to an empty morning inbox", async ({
  open,
}) => {
  test.setTimeout(120_000);
  const { ana } = await startTeam(open);
  const computer = pretendComputer();
  await computer.connect(ana);
  await createAgent(ana, "Claude");
  await startProject(ana);
  const project = /\/p\/([^/]+)/.exec(ana.page.url())?.[1] ?? "";
  for (let n = 1; n <= 6; n++) {
    if (n > 1) await openProject(ana);
    await title(ana).fill(`Order ${n}`);
    await ana.button("Create ticket").click();
    await expect(ana.heading(`Order ${n}`)).toBeVisible();
    await ana.page.getByLabel("Assignee").selectOption("Claude");
    await ana.button("Start Claude").click();
    await expect(work(ana)).toContainText("No folder is approved");
  }
  await ana.page.getByRole("link", { name: "My work" }).click();
  await expect(ana.heading("Waiting to start")).toBeVisible();
  const queue = ana.page.locator("main li");
  await expect(queue.filter({ hasText: "No folder is approved" })).toHaveCount(
    6,
  );
  await computer.approve(false, project);
  await expect(queue.filter({ hasText: "offline" })).toHaveCount(6);
  const context = ana.page.context();
  const mine = ana.page.url();
  const inbox = mine.replace(/my-work$/, "inbox");
  await ana.page.close();

  await computer.runTicket(project, "PAY-1", "ask");
  await computer.runTicket(project, "PAY-2", "limit");
  await computer.runTicket(project, "PAY-3", "fail");
  await computer.runTicket(project, "PAY-4", "finish");
  await computer.runTicket(project, "PAY-5", "finish");

  const phone = await context.newPage();
  await phone.setViewportSize({ width: 360, height: 740 });
  await phone.clock.setFixedTime(new Date(Date.now() + 24 * 60 * 60 * 1000));
  await phone.goto(mine);
  const rows = phone.locator("main li");
  await expect(rows).toHaveText([
    /Order 1.*Which account\?/,
    /Order 2.*cost limit/,
    /Order 3.*make a copy/,
    /Order 6.*offline/,
    /Order 4.*Finished by Claude/,
    /Order 5.*Finished by Claude/,
  ]);
  await expect(rows.locator("time")).toHaveCount(6);
  const first = rows.first().locator("time");
  const yesterday = await first.evaluate((element: HTMLTimeElement) => {
    const at = new Date(element.dateTime);
    return at.toLocaleString(undefined, {
      day: "numeric",
      month: "short",
      year:
        at.getFullYear() === new Date().getFullYear() ? undefined : "numeric",
      hour: "numeric",
      minute: "2-digit",
    });
  });
  await expect(first).toHaveText(yesterday);
  expect(
    await phone.evaluate(
      () => document.documentElement.scrollWidth - innerWidth,
    ),
  ).toBeLessThanOrEqual(0);

  const page = await context.newPage();
  await page.goto(inbox);
  const items = page
    .getByRole("list", { name: "Your inbox" })
    .getByRole("listitem");
  await expect(items).toHaveText([
    /Order 1.*Which account\?/,
    /Order 3.*make a copy/,
    /Order 2.*cost limit/,
    /Order 5.*Ended/,
    /Order 4.*Ended/,
  ]);
  const heading = (n: number) =>
    page.getByRole("heading", { name: `Order ${n}`, exact: true });
  const status = page.getByLabel("Status");
  await page.getByRole("link", { name: "Order 6" }).click();
  await expect(heading(6)).toBeVisible();
  await page.getByRole("button", { name: "Stop Claude", exact: true }).click();
  await expect(status).toHaveValue("backlog");
  await expect(rows).toHaveCount(5);
  await page.goBack();
  await expect(items).toHaveText([
    /Order 1.*Which account\?/,
    /Order 3.*make a copy/,
    /Order 2.*cost limit/,
    /Order 5.*Ended/,
    /Order 4.*Ended/,
  ]);
  await items
    .first()
    .getByRole("link", { name: "Open question" })
    .press("Enter");
  await expect(heading(1)).toBeVisible();
  await page.getByRole("radio", { name: "Old", exact: true }).check();
  await page
    .getByRole("button", { name: "Answer Claude", exact: true })
    .click();
  const strip = page.locator(".inbox-strip");
  await expect(strip).toContainText("Not in your inbox any more");
  await expect(rows).toHaveCount(4);
  for (const n of [3, 2, 5, 4]) {
    await strip.getByRole("button", { name: "Next" }).click();
    await expect(heading(n)).toBeVisible();
    await status.selectOption(n < 4 ? "Backlog" : "Done");
    await expect(status).toHaveAttribute("aria-busy", "false");
    await expect(
      strip.getByRole("button", { name: "Take back" }),
    ).toBeVisible();
    await expect(rows.filter({ hasText: `Order ${n}` })).toHaveCount(0);
  }
  await strip.getByRole("button", { name: "Back to the inbox" }).click();
  await expect(
    page.getByRole("heading", { name: "Nothing waits for you" }),
  ).toBeVisible();
  await computer.runTicket(project, "PAY-1", "finish");
  await expect(items).toContainText([/Order 1/]);
  await items.getByRole("link", { name: "Open run" }).click();
  await expect(heading(1)).toBeVisible();
  await status.selectOption("Done");
  await expect(strip.getByRole("button", { name: "Take back" })).toBeVisible();
  await strip.getByRole("button", { name: "Back to the inbox" }).click();
  await expect(
    page.getByRole("heading", { name: "Nothing waits for you" }),
  ).toBeVisible();
  await expect(
    phone.getByRole("heading", { name: "Nothing is assigned to you" }),
  ).toBeVisible();
});
