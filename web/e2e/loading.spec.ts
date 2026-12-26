import { expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";
import { threadsOf } from "./thread";
import { main, openProject, startProject, title, ways } from "./ticketing";

const reason = "The server can't be reached.";

/** Hold the first request until the loading sign appears, then fail it. */
async function delayFailure(page: Page, path: string) {
  let resolve = () => {};
  const promise = new Promise<void>((done) => {
    resolve = done;
  });
  await page.route(path, async (route) => {
    await promise;
    await route.abort();
  });
  return resolve;
}

for (const place of ["channel", "thread"] as const) {
  test(`a slow or failed ${place} does not look empty`, async ({ open }) => {
    const { ana } = await startTeam(open);
    const { page } = ana;
    const threads = threadsOf(ana);
    const channel = place === "channel";
    const history = (channel ? threads.channel : threads.panel).locator(
      ".history",
    );
    const fail = await delayFailure(
      page,
      channel ? "**/messages" : "**/replies",
    );
    if (channel) await page.reload();
    else {
      await ana.say("Lunch?");
      await threads.open("Lunch?");
    }
    await expect(history).toContainText("Loading…");
    fail();
    await expect(history.getByRole("alert")).toContainText(reason);
    await expect(history).not.toContainText("Loading…");
  });
}

test("a ticket says when its runs are late or missing", async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  const fail = await delayFailure(ana.page, "**/runs");
  await title(ana).fill("Old work");
  await ana.button("Create ticket").last().click();
  await expect(ana.heading("Old work")).toBeVisible();
  await expect(main(ana)).toContainText("Loading…");
  fail();
  await expect(ana.heading("Runs can't be shown")).toBeVisible();
  await expect(main(ana)).toContainText(reason);
});

test("a failed ticket search stops looking in the quick switcher", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.keyboard.press("ControlOrMeta+k");
  const jump = page.getByRole("dialog", { name: "Jump to" });
  const field = jump.getByRole("combobox");
  await field.fill("xyz");
  await expect(jump).toContainText("Nothing found");
  await page.route("**/search/tickets", (route) => route.abort());
  await field.fill("abc");
  await expect(jump).toContainText("Tickets can't be searched.");
  await expect(jump).not.toContainText("Looking…");
});

for (const view of ["list", "board"]) {
  test(`older tickets can be tried again on the ${view}`, async ({ open }) => {
    const { ana } = await startTeam(open);
    const { page } = ana;
    await startProject(ana);
    await title(ana).fill("Old work");
    await ana.button("Create ticket").last().click();
    await expect(ana.heading("Old work")).toBeVisible();
    await page.route("**/tickets", (route) =>
      route.fulfill({
        json: { tickets: [], older: { done: 1, cancelled: 0 } },
      }),
    );
    await openProject(ana);
    if (view === "board")
      await ways(ana, "View").getByRole("link", { name: "Board" }).click();
    const path = "**/tickets?older=true";
    const fail = await delayFailure(page, path);
    // The list has such a button too, until the board is there.
    const older = view === "board" ? /older tickets in Done/ : /older tickets/;
    await page.getByRole("button", { name: older }).press("Enter");
    await expect(main(ana)).toContainText("Loading older tickets…");
    fail();
    await expect(main(ana)).toContainText(reason);
    await page.unroute(path);
    await page.getByRole("button", { name: /Try again/ }).press("Enter");
    await expect(main(ana)).toContainText("Old work");
    await expect(main(ana)).not.toContainText(reason);
  });
}
