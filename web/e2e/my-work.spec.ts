import { expect } from "@playwright/test";
import {
  connectComputer,
  createAgent,
  fits,
  link,
  openAgents,
} from "./agentPages";
import { agentTeam, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import { main, openProject, startProject, title } from "./ticketing";

test("Bo finds the tickets assigned to him under My work, live", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await bo.page.getByRole("link", { name: "My work" }).click();
  await expect(bo.heading("My work")).toBeVisible();
  await expect(bo.heading("Nothing is assigned to you")).toBeVisible();
  await main(bo).getByRole("link", { name: "See all projects" }).click();
  await expect(bo.heading("All projects")).toBeVisible();
  await bo.page.getByRole("link", { name: "My work" }).click();

  const give = async (name: string, priority: string) => {
    await openProject(ana);
    await title(ana).fill(name);
    await ana.button("Create ticket").click();
    await expect(ana.heading(name)).toBeVisible();
    await ana.page.getByLabel("Priority").selectOption(priority);
    await ana.page.getByLabel("Assignee").selectOption("Bo");
  };
  const rows = main(bo).getByRole("listitem");
  await give("Search is slow", "Low");
  await expect(rows).toHaveText([/PAY-1 Search is slow.*Low.*Todo/]);
  await give("Paying fails", "Urgent");
  await expect(rows).toHaveText([/PAY-2 Paying fails.*Urgent/, /PAY-1/]);

  // What someone works on right now stands above what is more important.
  await ana.page.getByLabel("Status").selectOption("Backlog");
  await expect(rows).toHaveText([/PAY-1/, /PAY-2/]);
  await expect(bo.heading("Backlog (1)")).toBeVisible();
  await ana.page.getByLabel("Status").selectOption("In review");
  await expect(rows).toHaveText([/PAY-2/, /PAY-1/]);
  await expect(bo.heading("Working on now (1)")).toBeVisible();
  await expect(main(bo).getByLabel("Find a ticket")).toHaveCount(0);

  // On a phone too, and a row leads to its ticket.
  await bo.page.setViewportSize({ width: 360, height: 740 });
  const tooWide = await bo.page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth,
  );
  expect(tooWide, "pixels that stick out").toBeLessThanOrEqual(0);
  await rows.first().getByRole("link").click();
  await expect(bo.heading("Paying fails")).toBeVisible();
  await expect(
    main(bo).getByRole("navigation", { name: "Tickets" }),
  ).toContainText("1 of 2");
  await expect(
    main(bo).getByRole("link", { name: "Next ticket" }),
  ).toBeVisible();
  await expect(
    main(bo).getByRole("link", { name: "Previous ticket" }),
  ).toHaveCount(0);
  await bo.page.goBack();
  await expect(rows.first().getByRole("link")).toBeFocused();
  await expect(rows.first()).toBeInViewport();
  await bo.page.keyboard.press("Enter");
  await expect(bo.heading("Paying fails")).toBeVisible();

  // What is done isn't open any more.
  await bo.page.getByLabel("Status").selectOption("Done");
  await openMenu(bo.page);
  await bo.page
    .locator(".sidebar")
    .getByRole("link", { name: "My work" })
    .click();
  await expect(rows).toHaveText([/PAY-1/]);
});

test("Ana finds what Claude finished for her under My work, until it's decided", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  const laptop = newRunner();
  await connectComputer(ana, laptop);
  await createAgent(ana, "Claude");
  await startProject(ana);
  expect(
    await laptop.command("allow", "PAY", laptop.newProject("checkout")),
  ).toContain("Allowed.");
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(ana.page.getByLabel("Status")).toHaveValue("in_progress");

  // While Claude works, there is nothing to decide. The result then appears by itself.
  const myWork = { name: "My work" };
  await ana.page.getByRole("link", myWork).click();
  await expect(ana.heading("Nothing is assigned to you")).toBeVisible();
  laptop.letAgentFinish();
  await expect(ana.heading("Waiting for your decision")).toBeVisible();
  const row = main(ana).getByRole("listitem");
  await expect(row).toHaveText([/PAY-1 Paying fails.*Finished by Claude/]);
  await expect(ana.heading("Nothing is assigned to you")).toHaveCount(0);
  await ana.page.setViewportSize({ width: 375, height: 800 });
  await fits(ana);

  // Bo didn't start it.
  await bo.page.getByRole("link", myWork).click();
  await expect(bo.heading("Nothing is assigned to you")).toBeVisible();

  // The row leads to the ticket. Once it's done, nothing waits any more.
  await row.getByRole("link").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await expect(
    main(ana).getByRole("navigation", { name: "Tickets" }),
  ).toHaveCount(0);
  // On a phone, the run is far below the top, so the link leads right to it.
  await expect(
    ana.page.getByRole("link", { name: "Read the changes" }),
  ).toBeInViewport();
  await ana.page.getByLabel("Status").selectOption("Done");
  await openMenu(ana.page);
  await ana.page.getByRole("link", myWork).click();
  await expect(ana.heading("Nothing is assigned to you")).toBeVisible();
});

test("work that ended without a result stays under My work until Bo does something about it", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(open, laptop);
  await openAgents(ana);
  await link(ana, "Claude").click();
  await ana.page.getByLabel("Share with").selectOption("Bo");
  await ana.button("Share agent").click();
  await expect(main(ana)).toContainText("Bo can use Claude now.");
  await laptop.run();
  await openProject(bo);
  await title(bo).fill("Refund twice");
  await bo.button("Create ticket").click();
  await bo.page.getByLabel("Assignee").selectOption("Claude");
  await bo.button("Start Claude").click();
  await expect(work(bo)).toContainText("It works on this ticket now.");
  const ticket = bo.page.url();
  const mine = bo.page.getByRole("link", { name: "My work" });
  await mine.click();
  await expect(bo.heading("Nothing is assigned to you")).toBeVisible();

  // Ana takes the agent away. Then nobody works on Bo's ticket, although it's still in progress.
  await ana.button("Stop sharing with Bo").click();
  await expect(bo.heading("Ended without a result")).toBeVisible();
  const row = main(bo).getByRole("listitem");
  await expect(row).toHaveText([
    /PAY-1 Refund twice.*Claude was stopped\. Nobody works on it now\./,
  ]);
  await row.getByRole("link").click();
  expect(bo.page.url()).toContain(ticket);
  await bo.page.getByLabel("Assignee").selectOption("Bo");
  await mine.click();
  await expect(bo.heading("Working on now (1)")).toBeVisible();
  await expect(bo.heading("Ended without a result")).toHaveCount(0);
});

test("forty tickets across five projects stay in order through filtering, reading and editing", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  const { page } = ana;
  await page.evaluate(async () => {
    const [, , workspace, , checkout] = location.pathname.split("/");
    const { id } = await (await fetch("/api/v1/me")).json();
    const root = `/api/v1/workspaces/${workspace}/projects`;
    const headers = {
      "Content-Type": "application/json",
      "Workbench-Account": id,
    };
    const { projects } = await (await fetch(root, { headers })).json();
    const { homeChannelId } = projects[0];
    async function create(path: string, body: object) {
      const response = await fetch(path, {
        method: "POST",
        headers,
        body: JSON.stringify(body),
      });
      if (!response.ok) throw new Error(await response.text());
    }
    await create(`${root}/${checkout}/labels`, {
      id: crypto.randomUUID(),
      name: "Bug",
      color: "purple",
    });
    for (const prefix of ["PAY", "CAT", "WEB", "APP", "OPS"]) {
      const project = prefix === "PAY" ? checkout : crypto.randomUUID();
      if (prefix !== "PAY")
        await create(root, {
          id: project,
          name: prefix,
          prefix,
          homeChannelId,
        });
      for (let n = 1; n <= 8; n++)
        await create(`${root}/${project}/tickets`, {
          id: crypto.randomUUID(),
          title: `${prefix} ${n === 1 ? "Café" : "Job"} ${n}`,
          assigneeId: id,
          priority: n === 1 ? "high" : "low",
        });
    }
  });
  await page.getByRole("link", { name: "My work" }).click();
  const work = main(ana);
  const rows = work.getByRole("listitem");
  await expect(rows).toHaveCount(40);
  const find = work.getByLabel("Find a ticket");
  const project = work.getByRole("combobox", { name: "Project" });
  await project.selectOption("Checkout (8)");
  await expect(rows).toHaveCount(8);
  await find.fill("pay-1");
  await expect(rows).toHaveText([/PAY-1/]);
  await find.fill("CAFE");
  await work.getByLabel("Priority").selectOption("High");
  await expect(page).toHaveURL(/priority=high/);
  await expect(page).not.toHaveURL(/CAFE/); // the browser's history would keep it
  await page.reload();
  await expect(find).toHaveValue("CAFE");
  await expect(work.getByLabel("Priority")).toHaveValue("high");
  await expect(rows).toHaveText([/PAY-1/]);
  await project.selectOption("All projects");
  await expect(rows).toHaveCount(5);
  const links = rows.getByRole("link");
  const second = await links.nth(1).getAttribute("href");
  await links.first().click();
  await work.getByRole("link", { name: "Next ticket" }).click();
  await expect(work.getByText("2 of 5")).toBeVisible();
  expect(new URL(page.url()).pathname).toBe(second);
  await expect(
    work.getByRole("link", { name: "Previous ticket" }),
  ).toBeVisible();
  await page.goBack();
  await expect(links.nth(1)).toBeFocused();
  await expect(find).toHaveValue("CAFE");
  const third = await links.nth(2).getAttribute("href");
  const fourth = await links.nth(3).getAttribute("href");
  await page.route(
    `**/tickets/${third?.split("/").at(-1)}`,
    (route) =>
      route.fulfill({
        status: 404,
        json: { code: "not_found", message: "This ticket doesn't exist." },
      }),
    { times: 1 },
  );
  await links.nth(1).click();
  await work.getByRole("link", { name: "Next ticket" }).click();
  await expect(work.getByText("3 of 4")).toBeVisible();
  expect(new URL(page.url()).pathname).toBe(fourth);
  await work.getByRole("link", { name: "Previous ticket" }).click();
  await expect(work.getByText("2 of 4")).toBeVisible();
  await work.getByRole("link", { name: "My work" }).click();
  await expect(links.nth(1)).toBeFocused();
  await expect(rows).toHaveCount(5);
  await expect(find).toHaveValue("CAFE");
  await find.fill("missing");
  await expect(work.getByText("No tickets found.")).toBeVisible();
  await ana.button("Clear filters").click();
  await expect(rows).toHaveCount(40);

  await page.setViewportSize({ width: 320, height: 700 });
  const row = rows.filter({ hasText: "PAY-1 " });
  const edit = ana.button("Change PAY-1");
  await edit.click();
  const status = row.getByLabel("Status");
  await expect(status).toBeFocused();
  await expect(row.getByLabel("Assignee")).toBeVisible();
  await expect(row.getByText("Labels", { exact: true })).toBeVisible();
  await fits(ana);
  expect(
    await work
      .locator("a,button,select,input,summary")
      .evaluateAll((nodes) =>
        nodes
          .filter(
            (node) =>
              node.getClientRects().length &&
              node.getBoundingClientRect().height < 44,
          )
          .map((node) => node.outerHTML),
      ),
  ).toEqual([]);
  await row.getByText("Labels", { exact: true }).click();
  await fits(ana);
  const saved = page.waitForResponse(
    (response) =>
      response.request().method() === "PATCH" &&
      response.ok() &&
      response.url().includes("/tickets/"),
  );
  await row.getByRole("checkbox", { name: "Bug" }).check();
  await saved;
  await page.keyboard.press("Escape");
  await expect(
    row.getByRole("button", { name: "Remove the label Bug" }),
  ).toBeVisible();
  let refuse = true;
  await page.route(/\/tickets\/[^/]+$/, (route) => {
    if (refuse && route.request().method() === "PATCH") {
      refuse = false;
      return route.fulfill({
        status: 409,
        json: { code: "changed_meanwhile", message: "This ticket changed." },
      });
    }
    return route.fallback();
  });
  await status.selectOption("In review");
  await expect(row.getByRole("alert")).toContainText(
    "In review wasn't saved. This ticket changed.",
  );
  await row.getByRole("button", { name: "Try again" }).click();
  await expect(row.getByRole("link")).toContainText("In review");
  await expect(ana.heading("Todo (40)")).toBeVisible();
  await status.press("Escape");
  await expect(edit).toBeFocused();
  await expect(ana.heading("Working on now (1)")).toBeVisible();
  await expect(work.getByText("PAY-1 is in review now.")).toBeVisible();

  await edit.click();
  await bo.page.goto(
    new URL(
      (await row.getByRole("link").getAttribute("href")) ?? "",
      page.url(),
    ).href,
  );
  await expect(bo.heading("PAY Café 1")).toBeVisible();
  await expect(bo.button("Remove the label Bug")).toBeVisible();
  await bo.page.getByLabel("Status").selectOption("Backlog");
  await expect(status).toHaveValue("backlog");
  await expect(ana.heading("Working on now (1)")).toBeVisible();
  await expect(status).toBeFocused();
  const next = await links.nth(1).getAttribute("href");
  await status.selectOption("Done");
  await expect(row.getByRole("link")).toContainText("Done");
  await status.press("Escape");
  await expect(rows).toHaveCount(39);
  await expect(
    work.getByRole("link", { name: "PAY-1", exact: true }),
  ).toBeVisible();
  await expect(rows.first().getByRole("button")).toBeFocused();
  await expect(links.first()).toHaveAttribute("href", next ?? "");
  await fits(ana);

  // A ticket done in its row opens from there, also after a reload. It doesn't skip to the next one.
  const other = rows.filter({ hasText: "CAT-1 " });
  await ana.button("Change CAT-1").click();
  await other.getByLabel("Status").selectOption("Done");
  await expect(other.getByRole("link")).toContainText("Done");
  await other.getByRole("link").click();
  await expect(ana.heading("CAT Café 1")).toBeVisible();
  await page.reload();
  await expect(ana.heading("CAT Café 1")).toBeVisible();
  await work.getByRole("link", { name: "My work" }).click();
  await expect(rows).toHaveCount(38);
});
