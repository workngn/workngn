import { expect } from "@playwright/test";
import {
  connectComputer,
  createAgent,
  fits,
  lines,
  link,
  main,
  openAgents,
} from "./agentPages";
import { startTeam, test } from "./journey";

for (const width of [1280, 375]) {
  test(`find an agent and return to its row at ${width}px`, async ({
    open,
    newRunner,
  }) => {
    const { ana, bo } = await startTeam(open);
    const { page } = ana;
    await page.setViewportSize({ width, height: 720 });
    await connectComputer(bo, newRunner());
    await createAgent(bo, "Scout");
    await page.route(/\/workspaces\/[^/]+\/agents$/, async (route) => {
      const response = await route.fetch();
      const {
        agents: [agent],
      } = await response.json();
      const me = {
        id: route.request().headers()["workbench-account"],
        name: "Ana",
      };
      const agents = Array.from({ length: 40 }, (_, i) => ({
        ...agent,
        id: i === 35 ? agent.id : `other-${i}`,
        name: `Café ${String(i).padStart(2, "0")}`,
        users: i < 37 && i !== 1 ? [me] : agent.users,
        archived: i === 39,
      }));
      await route.fulfill({
        response,
        json: { agents, defaultAgentId: "other-10" },
      });
    });
    await openAgents(ana);
    const field = main(ana).getByLabel("Find an agent");
    const choice = main(ana).getByLabel("Show", { exact: true });
    await expect(lines(ana).first()).toContainText("Café 10");
    await field.fill("bo CAFE");
    await expect(choice.locator("option")).toHaveText([
      "All (40)",
      "You can use (36)",
      "Yours (0)",
      "Needs a computer (0)",
    ]);
    await ana.button("Show archived agents (1)").click();
    await expect(lines(ana).last()).toContainText("Archived");
    await choice.selectOption("yours");
    await expect(main(ana)).toContainText("No agents found.");
    await ana.button("Clear filters").press("Enter");
    await expect(field).toBeFocused();
    await expect(field).toHaveValue("");
    await expect(choice).toHaveValue("all");
    await field.fill("CAFE Bo");
    const row = link(ana, "Café 01");
    await row.focus();
    const before = await row.evaluate(
      (node) => node.getBoundingClientRect().top,
    );
    await bo.page.getByLabel("Share with").selectOption("Ana");
    await bo.button("Share agent").click();
    await expect(lines(ana).nth(36)).toContainText(/Café 01.*You can use it/);
    await expect(row).toBeFocused();
    expect(
      await row.evaluate((node) => node.getBoundingClientRect().top),
    ).toBeCloseTo(before, 0);
    await choice.selectOption("usable");
    await fits(ana);
    const scout = link(ana, "Café 35");
    for (const back of ["browser", "link"]) {
      await scout.press("Enter");
      await expect(ana.heading("Café 35 Agent")).toBeVisible();
      if (back === "browser") await page.goBack();
      else await link(ana, "See all agents").press("Enter");
      await expect(scout).toBeFocused();
      await expect(scout).toBeInViewport();
      await expect(field).toHaveValue("CAFE Bo");
      await expect(choice).toHaveValue("usable");
      await expect(page).toHaveURL(/\/agents$/);
    }
  });

  test(`long instructions and section links for both people at ${width}px`, async ({
    open,
    newRunner,
  }) => {
    const { ana, bo } = await startTeam(open);
    const runner = newRunner();
    await connectComputer(bo, runner);
    await openAgents(bo);
    await link(bo, "Create an agent").click();
    await bo.page.getByLabel("Name").fill("Scout");
    await bo.page
      .getByLabel("Instructions")
      .fill(Array.from({ length: 60 }, (_, i) => `Step ${i + 1}.`).join("\n"));
    await bo.button("Create agent").click();
    await expect(bo.heading("Scout Agent")).toBeVisible();
    await openAgents(ana);
    await link(ana, "Scout").click();
    for (const person of [bo, ana]) {
      const { page } = person;
      await page.setViewportSize({ width, height: 720 });
      await expect(person.heading("Scout Agent")).toBeVisible();
      const nav = main(person).getByRole("navigation", {
        name: "On this page",
      });
      const share = page.getByLabel("Share with");
      if (person === bo) {
        await expect(link(bo, "Edit agent")).toBeInViewport();
        await share.selectOption("Ana");
        await runner.close();
        await expect(main(bo)).toContainText("Computer is offline");
      } else {
        await expect(main(ana)).toContainText("Ask Bo to use it");
        await expect(link(ana, "Edit agent")).toHaveCount(0);
      }
      const show = main(person)
        .locator("summary")
        .filter({ hasText: "Show all instructions (60 lines)" });
      await expect(main(person).getByText(/Step 60\./)).toBeHidden();
      await show.press("Enter");
      await expect(main(person).getByText(/Step 60\./)).toBeVisible();
      await expect(
        main(person).getByText("Show fewer instructions"),
      ).toBeVisible();
      await show.press("Enter");
      await expect(person.heading("Instructions")).toBeInViewport();
      if (width === 375) await person.button("On this page").press("Enter");
      const headings = main(person).getByRole("heading", { level: 2 });
      await expect
        .poll(async () => {
          const names = await headings.allTextContents();
          const links = await nav.getByRole("link").allTextContents();
          return names.length > 0 && names.join("\n") === links.join("\n");
        })
        .toBe(true);
      if (person === ana)
        await expect(nav).not.toContainText(
          /Secrets|Archiving|Instructions in earlier runs/,
        );
      await nav.getByRole("link", { name: "Who may use it" }).press("Enter");
      await expect(person.heading("Who may use it")).toBeFocused();
      await expect(page).toHaveURL(/#who-may-use-it$/);
      if (person === bo)
        await expect(share.locator("option:checked")).toHaveText("Ana");
      await fits(person);
      await page.reload();
      await expect(person.heading("Who may use it")).toBeFocused();
      await page.setViewportSize({ width: 320, height: 640 });
      await fits(person);
    }
    let finish = () => {};
    const wait = new Promise<void>((resolve) => {
      finish = resolve;
    });
    await bo.page.route("**/agents/*/tools", async (route) => {
      await wait;
      await route.fulfill({
        json: {
          tools: [
            {
              id: "tool",
              name: "Search",
              address: "https://example.com",
              on: false,
              actions: [],
            },
          ],
        },
      });
    });
    await bo.page.goto(`${bo.page.url().split("#")[0]}#connected-tools`);
    await bo.page.reload();
    await expect(bo.heading("Scout Agent")).toBeVisible();
    await expect(bo.heading("Connected tools")).toHaveCount(0);
    finish();
    await expect(bo.heading("Connected tools")).toBeFocused();
  });
}
