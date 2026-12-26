import { expect } from "@playwright/test";
import { choose, text } from "./choosing";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { threadsOf } from "./thread";

const train = ["In the tunnel", "Still in the tunnel", "Nearly there"];

test("what Bo writes without a connection goes out by itself, once and in order", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  await bo.say("On my way");
  await bo.hasSentAll();
  // The first one is saved, but the answer gets lost. The computer doesn't say so.
  const lost = bo.loseConnection("before an answer", false);
  await bo.say(train[0] ?? "");
  await lost;
  await bo.sayAll(train.slice(1));
  await expect(bo.page.getByText(/goes out by itself/).first()).toBeVisible();
  await expect(bo.page.getByRole("link", { name: /^# general/ })).toContainText(
    "Not sent",
  );
  await bo.getConnectionBack();
  await bo.hasSentAll(); // without pressing anything
  const lines = ana.page.getByRole("main").getByRole("listitem");
  await expect(lines.filter({ hasText: "Nearly there" })).toHaveCount(1);
  const texts = (await lines.allInnerTexts()).join("\n");
  const places = train.map((text) => texts.indexOf(text));
  expect(places).toEqual([...places].sort((a, b) => a - b));
  for (const text of train) expect(texts.split(text)).toHaveLength(2);
});

test("a phone that threw the page away brings back what wasn't sent", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  bo.page.on("dialog", (dialog) => dialog.accept()); // a phone doesn't ask
  await bo.say("Lunch?");
  await bo.hasSentAll();
  await threadsOf(bo).open("Lunch?");
  // Until the replies have loaded, losing the connection takes the box away.
  await expect(threadsOf(bo).inThread("Lunch?")).toBeVisible();
  await bo.loseConnection("now", false);
  await threadsOf(bo).reply("At twelve");
  await expect(bo.page.getByText(/goes out by itself/).first()).toBeVisible();
  await bo.writeBox.fill("And then we could");
  await bo.getConnectionBack();
  await bo.page.reload();
  await expect(bo.writeBox).toHaveValue("And then we could");
  await bo.hasSentAll();
  await threadsOf(ana).open("Lunch?");
  await expect(threadsOf(ana).panel.getByText("At twelve")).toHaveCount(1);
});

const filesOf = ({ page }: Person) =>
  page.getByRole("list", { name: "Files of this message" });

test("a file that found no connection goes up by itself", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  await bo.say("On my way");
  await bo.hasSentAll(); // so the channel has loaded
  await bo.loseConnection("now", false);
  await choose(bo, [text("plan.txt")]);
  await expect(filesOf(bo)).toContainText("This goes up by itself");
  await bo.getConnectionBack();
  await expect(filesOf(bo)).toContainText("5 bytes"); // without pressing anything
  await bo.button("Send").click();
  await expect(ana.page.getByRole("link", { name: /plan/ })).toBeVisible();
});

test("after a reload, uploaded files are still there, and a lost one says so", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  const { page } = bo;
  page.on("dialog", (dialog) => dialog.accept());
  await choose(bo, [text("plan.txt")]);
  await expect(filesOf(bo)).toContainText("5 bytes");
  await bo.loseConnection("now", false);
  await choose(bo, [text("sketch.txt")]);
  await expect(filesOf(bo)).toContainText("This goes up by itself");
  // The connection is back only for the new page.
  await page.route("**/files", (route) => route.abort());
  await bo.getConnectionBack();
  await page.reload();
  await page.unroute("**/files");
  const file = (name: string) =>
    filesOf(bo).getByRole("listitem").filter({ hasText: name });
  await expect(file("plan.txt")).toContainText("5 bytes");
  await expect(file("sketch.txt")).toContainText("Its upload was cut off.");
  // The page has it no more, so it can't try again.
  await expect(bo.button("Try again with sketch.txt")).toHaveCount(0);

  await bo.button("Send").click();
  await expect(
    page.getByText('Nothing was sent. "sketch.txt" isn\'t uploaded.'),
  ).toBeVisible();
  await bo.button("Remove sketch.txt").click();
  await bo.button("Send").click();
  await expect(ana.page.getByRole("link", { name: /plan/ })).toBeVisible();
});

test("what waits in one workspace goes out while another one is open", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  const { id } = await bo.ask("POST", "/workspaces", { name: "Beta" });
  page.on("dialog", (dialog) => dialog.accept());
  await page.route("**/messages", (route) =>
    route.request().method() === "POST" ? route.abort() : route.fallback(),
  );
  await bo.say("Lunch?");
  await expect(page.getByText(/goes out by itself/)).toBeVisible();
  await page.goto(`/w/${id}`); // a new page, so its memory is empty
  await expect(bo.heading("# general")).toBeVisible();
  await page.unroute("**/messages");
  await expect(ana.message("Lunch?")).toBeVisible({ timeout: 20_000 });
  await expect(page).toHaveURL(new RegExp(id));
});

test("after a night offline Bo decides whether to send yesterday's message", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  await bo.say("Good evening");
  await bo.hasSentAll(); // the page has loaded, before the cable comes out
  await bo.loseConnection("now", true);
  await bo.say("Lunch today?");
  await expect(bo.page.getByText(/goes out by itself/)).toBeVisible();

  await bo.page.clock.setFixedTime(Date.now() + 13 * 60 * 60 * 1000);
  await bo.getConnectionBack();
  await expect(
    bo.page.getByText("It was written more than 12 hours ago."),
  ).toBeVisible();
  await bo.say("Good morning");
  await ana.sees("Good morning");
  await ana.doesNotSee("Lunch today?");
  await bo.button("Try again").click();
  await ana.sees("Lunch today?");
  await bo.hasSentAll();
});

test("a channel that wasn't open before explains that it keeps trying and comes back on its own", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  const { page } = bo;
  await page.getByRole("link", { name: "All channels" }).click();
  await expect(bo.heading("All channels")).toBeVisible();
  const at = `/workspaces/${/\/w\/([^/]+)/.exec(ana.page.url())?.[1]}/channels`;
  const { id } = await ana.ask("POST", at, { name: "trains" });
  await ana.ask("POST", `${at}/${id}/messages`, {
    id: crypto.randomUUID(),
    text: "Back in range",
  });
  const trains = page.getByRole("main").getByRole("link", { name: /trains/ });
  await expect(trains).toBeVisible();
  await bo.loseConnection("now", false);
  await trains.click();
  const alert = page.locator(".channel .history").getByRole("alert");
  await expect(alert).toHaveText(
    "The server can't be reached. This page keeps trying.",
  );
  await expect(bo.button("Reload page")).toHaveCount(0);
  await bo.getConnectionBack();
  await bo.sees("Back in range");
  await expect(alert).toHaveCount(0);
});
