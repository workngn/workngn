import { execFileSync } from "node:child_process";
import { expect } from "@playwright/test";
import { agentTeam, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import { main, openProject, startProject, title } from "./ticketing";
import { databaseName } from "./worker";

test("Ana finds last month's repair and Bo sees it reopen", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  const workspace = `/workspaces/${new URL(ana.page.url()).pathname.split("/")[2]}`;
  const { projects } = await ana.ask("GET", `${workspace}/projects`);
  const create = (title: string) =>
    ana.ask("POST", `${workspace}/projects/${projects[0].id}/tickets`, {
      id: crypto.randomUUID(),
      title,
    });
  const repair = await create("Repair checkout");
  const waiting = await create("Ship checkout");
  const path = `${workspace}/tickets/${repair.id}`;
  await ana.ask("POST", `${path}/links`, {
    kind: "blocks",
    ticketId: waiting.id,
  });
  await ana.ask("PATCH", path, { assigneeId: (await bo.ask("GET", "/me")).id });
  await ana.ask("PATCH", path, { status: "done" });
  const database = new URL(process.env.E2E_MAIN_DATABASE_URL ?? "");
  database.pathname = `/${databaseName}`;
  execFileSync(
    "psql",
    [
      "-X",
      "-q",
      "-v",
      "ON_ERROR_STOP=1",
      database.href,
      "-c",
      "UPDATE tickets SET finished_at = now() - interval '31 days' WHERE title = 'Repair checkout'",
    ],
    { stdio: "pipe" },
  );

  await openProject(bo);
  const board = await bo.page.context().newPage();
  await board.setViewportSize({ width: 1900, height: 900 });
  await board.goto(bo.page.url());
  await board.getByRole("link", { name: "Board", exact: true }).click();
  const done = board.getByRole("region", { name: "Done", exact: true });
  await expect(
    done.getByRole("button", { name: /Show older tickets/ }),
  ).toBeVisible();
  await expect(done).not.toContainText(repair.title);
  await done.getByRole("button", { name: /Show older tickets/ }).click();
  await expect(done).toContainText(repair.title);
  const mine = await bo.page.context().newPage();
  await mine.goto(bo.page.url());
  await mine.getByRole("link", { name: "My work" }).click();
  await expect(
    mine.getByRole("heading", { name: "Nothing is assigned to you" }),
  ).toBeVisible();
  await expect(
    main(bo).getByRole("button", { name: "Show older tickets" }),
  ).toBeVisible();
  await expect(main(bo)).not.toContainText(repair.title);
  const read = () => bo.ask("GET", `${workspace}/tickets/${waiting.id}`);
  const before = await read();
  expect(before.blocked).toBeFalsy();

  const search = ana.page
    .getByRole("banner")
    .getByRole("searchbox", { name: "Search" });
  await search.fill("PAY-1");
  await search.press("Enter");
  await expect(ana.heading("Search")).toBeVisible();
  const results = main(ana).getByRole("list", { name: "Tickets", exact: true });
  await expect(results).toContainText(repair.title);
  await results.getByRole("link").click();
  await expect(ana.heading(repair.title)).toBeVisible();
  await ana.page.getByLabel("Status").selectOption("Todo");
  const todo = board.getByRole("region", { name: "Todo", exact: true });
  await expect(todo).toContainText(repair.title);
  await expect(done).not.toContainText(repair.title);
  await expect(mine.getByRole("main")).toContainText(repair.title);
  await expect(main(bo)).toContainText(repair.title);
  const row = main(bo).getByRole("listitem").filter({ hasText: waiting.title });
  await expect(row).toContainText("Blocked");
  const after = await read();
  expect(after.blocked).toBe(true);

  await ana.page.getByLabel("Status").selectOption("Done");
  await expect(done).toContainText(repair.title);
  await expect(main(bo)).toContainText(repair.title);
  await expect(row).not.toContainText("Blocked");
  await expect(
    mine.getByRole("heading", { name: "Nothing is assigned to you" }),
  ).toBeVisible();
});

test("a result marked Done without acceptance can go back after its copy is gone", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  await laptop.showChanges("PAY");
  await laptop.run();
  await title(ana).fill("Repair checkout");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Repair checkout")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("It works on this ticket now.");
  laptop.letAgentFinish();
  const status = ana.page.getByLabel("Status");
  await expect(status).toHaveValue("in_review");
  const changes = main(ana).getByRole("link", { name: "Read the changes" });
  await changes.click();
  const field = ana.page.getByLabel("Comment on the whole result");
  await field.fill("Check the receipt");
  await ana.button("Add comment").click();
  await expect(field).toHaveValue("");
  await main(ana).getByRole("link", { name: "PAY-1 Repair checkout" }).click();
  await expect(ana.heading("Repair checkout")).toBeVisible();
  await status.selectOption("Done");
  await expect(status).toHaveAttribute("aria-busy", "false");

  await laptop.close();
  expect(await laptop.command("copies", "--remove", "PAY-1-1")).toContain(
    "The branch agent/PAY-1-1 stays.",
  );
  laptop.keepAgentWorking();
  await laptop.run();
  await status.selectOption("In review");
  await expect(status).toHaveAttribute("aria-busy", "false");
  await changes.click();
  await expect(main(ana)).toContainText("Check the receipt");
  await ana.button("Send back to Claude").click();
  await ana.button("Send back").click();
  await main(ana).getByRole("link", { name: "See run 2" }).click();
  await expect(work(ana)).toContainText("It goes on from run 1");
  await expect(work(ana).getByRole("log")).toContainText(
    "The earlier copy is gone, so this is a new one, from the branch agent/PAY-1-1",
  );
  await work(ana).getByText("What Claude received").first().click();
  await expect(
    work(ana).locator("pre", { hasText: "Check the receipt" }),
  ).toBeVisible();
  laptop.letAgentFinish();
  await expect(status).toHaveValue("in_review");
});
