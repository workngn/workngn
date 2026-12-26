import { expect } from "@playwright/test";
import { longTicket } from "../src/longTicketFixture";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { openProject, startProject, title } from "./ticketing";

async function monday(ana: Person) {
  const { page } = ana;
  await page.setViewportSize({ width: 1440, height: 900 });
  await startProject(ana);
  await title(ana).fill("Refunds");
  const created = page.waitForResponse(
    (response) =>
      response.request().method() === "POST" &&
      response.url().endsWith("/tickets"),
  );
  await ana.button("Create ticket").click();
  await expect(ana.heading("Refunds")).toBeVisible();
  const source = page.url();
  const { id, projectId, channelId, threadId } = await (await created).json();
  const ids = { id, projectId, channelId, threadId };
  await openProject(ana);
  await title(ana).fill("Bank approval");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Bank approval")).toBeVisible();
  const data = longTicket(ids);
  const blocker = data.links[0];
  if (!blocker) throw Error("Missing blocker");
  blocker.ticket.id = new URL(page.url()).pathname.split("/").at(-1) ?? "";
  const history: string[] = [];
  await page.route("**/api/v1/workspaces/**", async (route) => {
    const url = new URL(route.request().url());
    if (
      route.request().method() !== "GET" ||
      (!url.pathname.includes(`/tickets/${ids.id}`) &&
        !url.pathname.endsWith(`/messages/${ids.threadId}/replies`))
    )
      return route.fallback();
    const json = data.answer(url);
    if (!json) return route.fallback();
    if (url.pathname.endsWith("/changes"))
      history.push(url.searchParams.get("before") ?? "latest");
    return route.fulfill({ json });
  });
  await page.goto(source);
  await expect(ana.heading(data.ticket.title)).toBeVisible();
  await expect(page.getByText(/Use run 9/)).toBeInViewport();
  await expect(page.locator(".ticket-runs > li")).toHaveCount(9);
  await expect(page.locator(".ticket-links a")).toHaveCount(11);
  expect(history).toEqual([]);
  await page.getByText("History", { exact: true }).click();
  const lines = page.locator(".ticket-history li");
  await expect(lines).toHaveCount(50);
  await expect(lines.first()).toContainText("from Dia to Cem");
  return { data, lines, history };
}

test("Cem reaches the beginning and comes back from the blocker", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const { data, lines, history } = await monday(ana);
  await page.setViewportSize({ width: 390, height: 780 });
  await ana.button("Go to the first change").press("Enter");
  await expect(lines.last()).toBeFocused();
  await expect(lines.last()).toContainText("from Nobody to Ana");
  expect(history).toEqual(["latest", "81", "31"]);
  await expect(lines).toHaveCount(129);
  await expect(lines.filter({ hasText: "from Low to High" })).toContainText(
    "Dia changed the priority from Low to High and changed the description.",
  );
  const link = page.getByRole("link", { name: "PAY-2 Bank approval" });
  await link.evaluate((el) => el.scrollIntoView({ block: "center" }));
  const top = () => link.evaluate((el) => el.getBoundingClientRect().top);
  const before = await top();
  await link.click();
  await expect(ana.heading("Bank approval")).toBeVisible();
  await page.goBack();
  await expect(ana.heading(data.ticket.title)).toBeVisible();
  await expect(lines).toHaveCount(129);
  await expect(link).toBeFocused();
  await expect
    .poll(async () => Math.abs((await top()) - before))
    .toBeLessThan(2);
});

test("a reply, run and status arrive while Cem reads an older change", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const { data, lines } = await monday(ana);
  await ana.button("Show earlier changes").click();
  await expect(lines).toHaveCount(99);
  const line = lines.filter({ hasText: "from Bo to Dia" });
  await line.evaluate((el) => el.scrollIntoView({ block: "center" }));
  const top = () => line.evaluate((el) => el.getBoundingClientRect().top);
  const before = await top();
  const run = data.runs[0];
  const reply = data.replies.at(-1);
  if (!run || !reply) throw Error("Missing work");
  data.runs.unshift({ ...run, number: 10, id: "run-10" });
  data.replies.push({ ...reply, number: 242, id: "latest", text: "Approved" });
  data.ticket.version++;
  data.ticket.status = "in_review";
  data.changes.unshift({
    number: 131,
    field: "status",
    from: "in_progress",
    to: "in_review",
    agent: run.agent,
    changedAt: "2026-12-28T10:00:00Z",
  });
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(page.getByText("Approved", { exact: true })).toBeVisible();
  await expect(page.locator(".ticket-runs > li")).toHaveCount(10);
  await expect(page.getByLabel("Status")).toHaveValue("in_review");
  await expect(lines.first()).toContainText(
    "The agent Check changed the status",
  );
  await expect
    .poll(async () => Math.abs((await top()) - before))
    .toBeLessThan(2);
});

test("Cem comes back from the thread to the same place on the page", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const { lines } = await monday(ana);
  const link = page.getByRole("link", { name: "PAY-2 Bank approval" });
  await link.evaluate((el) => el.scrollIntoView({ block: "center" }));
  const top = () => link.evaluate((el) => el.getBoundingClientRect().top);
  const before = await top();
  await page.getByRole("link", { name: "Thread in #shop" }).click();
  await expect(link).toHaveCount(0);
  await page.goBack();
  await expect(lines).toHaveCount(50);
  await expect
    .poll(async () => Math.abs((await top()) - before))
    .toBeLessThan(2);
});

test("a link to an old run lands on it, with everything else loaded", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await monday(ana);
  await page.setViewportSize({ width: 390, height: 780 });
  const address = new URL(page.url());
  address.hash = "run-2";
  await page.goto("about:blank");
  await page.goto(address.href);
  const run = page.locator(".ticket-runs > li").nth(7);
  await expect(run).toBeFocused();
  await expect(page.locator(".ticket-links a")).toHaveCount(11);
  await expect(page.getByText(/Use run 9/)).toHaveCount(1);
  await expect(run).toBeInViewport();
});

test("a link to an old comment lands on it, however many came later", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Refunds");
  const created = ana.page.waitForResponse(
    (response) =>
      response.request().method() === "POST" &&
      response.url().endsWith("/tickets"),
  );
  await ana.button("Create ticket").click();
  const { channelId, threadId } = await (await created).json();
  const workspace = new URL(ana.page.url()).pathname.split("/")[2];
  const replies = `/workspaces/${workspace}/channels/${channelId}/messages/${threadId}/replies`;
  const ids = Array.from({ length: 120 }, () => crypto.randomUUID());
  for (const [i, id] of ids.entries())
    await ana.ask("POST", replies, { id, text: `Comment ${i + 1}` });
  await ana.page.goto(
    `/w/${workspace}/c/${channelId}/t/${threadId}?message=${ids[2]}`,
  );
  const row = ana.page.locator(`[data-message-id="${ids[2]}"]`);
  await expect(row).toBeFocused();
  await expect(row).toBeInViewport();
  await expect(row).toContainText("Comment 3");
});
