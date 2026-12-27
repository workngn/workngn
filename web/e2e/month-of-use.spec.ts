import { expect } from "@playwright/test";
import { link, openAgents } from "./agentPages";
import { startTeam, test } from "./journey";
import type { Person } from "./person";

// The page gets monthly totals, without ticket names, states or dates.
// Bo started a failed run. Dee stopped one with no known cost or tokens.
// Ana's run worked for 2 min, then 3 more after review. The last part
// began at 23:59 UTC on November 30 and ended on December 1.
const months = ["2026-12", "2026-11"];
const empty = {
  name: "",
  runs: 0,
  seconds: 0,
  cost: 0,
  unknownCost: 0,
  input: 0,
  cached: 0,
  output: 0,
  unknownTokens: 0,
};
const failed = {
  ...empty,
  runs: 1,
  seconds: 90,
  cost: 14_000_000,
  input: 600,
  output: 20,
};
const stopped = {
  ...empty,
  runs: 1,
  seconds: 90,
  unknownCost: 1,
  unknownTokens: 1,
};
const reviewed = { ...failed, seconds: 300, cost: 24_000_000 };
const shared = {
  ...failed,
  runs: 2,
  seconds: 390,
  cost: 38_000_000,
  input: 1200,
  output: 40,
};
const all = {
  ...shared,
  runs: 3,
  seconds: 480,
  unknownCost: 1,
  unknownTokens: 1,
};
const request = {
  name: "",
  requests: 1,
  input: 0,
  output: 0,
  unsettled: 1,
  overcounted: 0,
  cost: 14_000_000,
};

async function openMonth(person: Person, owner: boolean) {
  const { page } = person;
  const use = owner ? shared : failed;
  await page.route(/\/agent-use(\?|$)/, (route) => {
    const past = route.request().url().includes("month=2026-11");
    const total = owner ? all : failed;
    return route.fulfill({
      json: past
        ? {
            months,
            month: "2026-11",
            total,
            people: owner
              ? [
                  { ...reviewed, name: "Ana" },
                  { ...failed, name: "Bo" },
                  { ...stopped, name: "Dee", gone: true },
                ]
              : undefined,
            agents: [
              { ...use, name: "Helper", owner: "Bo" },
              ...(owner
                ? [{ ...stopped, name: "Helper", owner: "Ana", gone: true }]
                : []),
            ],
            tools: [{ ...total, name: "claude" }],
            models: [
              { ...use, name: "Small" },
              ...(owner ? [{ ...stopped, name: "Unpriced" }] : []),
            ],
          }
        : {
            months,
            month: "2026-12",
            total: empty,
            agents: [],
            tools: [],
            models: [],
          },
    });
  });
  await page.route(/\/ai\/use(\?|$)/, (route) => {
    const past = route.request().url().includes("month=2026-11");
    return route.fulfill({
      json: {
        months,
        month: past ? "2026-11" : "2026-12",
        limit: owner ? 50_000_000_000 : undefined,
        total: past
          ? request
          : { ...request, requests: 0, unsettled: 0, cost: 0 },
        people: owner && past ? [{ ...request, name: "Bo" }] : undefined,
        services: past ? [{ ...request, name: "Service" }] : [],
        models: past ? [{ ...request, name: "Small", service: "Service" }] : [],
      },
    });
  });
  if (owner) {
    await page.goto(`${new URL(page.url()).pathname.split("/c/")[0]}/ai`);
  } else {
    await openAgents(person);
    await link(person, "Your use of agents").press("Enter");
  }
  await expect(
    page.getByRole("heading", { name: "AI help", exact: true }),
  ).toBeVisible();
  const region = (name: string) =>
    page.getByRole("region", { name, exact: true });
  const agents = region(owner ? "Use by agents" : "Your use of agents");
  const help = region(owner ? "Use of AI help" : "Your use of AI help");
  await expect(agents).toContainText("No agent finished");
  await expect(help).toContainText("AI help in this month");
  for (const section of [agents, help]) {
    const menu = section.getByRole("combobox", { name: "Month" });
    await menu.focus();
    await menu.selectOption("2026-11");
    await expect(
      section.getByRole("table", { name: "By model" }),
    ).toBeVisible();
    await expect(menu).toBeFocused();
    await expect(section).toContainText("midnight in UTC");
  }
  await expect(help).toContainText("The tokens of 1 request aren't known.");
  await expect(help).not.toContainText("0 tokens");
  await expect(help.getByRole("table", { name: "By model" })).toContainText(
    "tokens not known",
  );
  return agents;
}

test("Ana can read the month by starter, agent and model", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const agents = await openMonth(ana, true);
  await expect(agents).toContainText("3 runs, 8 min, at least $0.03");
  await expect(agents).toContainText("The cost of 1 run");
  await expect(agents).toContainText("The tokens of 1 run");
  await expect(agents.getByRole("row", { name: /Ana 1 run/ })).toContainText(
    "5 min",
  );
  await expect(
    agents.getByRole("row", { name: /Dee \(removed\)/ }),
  ).toContainText("cost unknown");
  await expect(agents.getByRole("row", { name: /Unpriced/ })).toContainText(
    "tokens not known",
  );
  const table = agents.getByRole("table", { name: "By agent" });
  await expect(table.getByRole("columnheader")).toHaveText([
    "Name",
    "Use",
    "Cost",
  ]);
  await expect(table.getByRole("rowheader")).toHaveText([
    "Helper of Bo",
    "Helper of Ana (archived)",
  ]);
  await expect(table.getByRole("row").nth(1)).toContainText("about $0.04");
  await expect(table.getByRole("row").nth(2)).toContainText("cost unknown");

  await bo.page.setViewportSize({ width: 390, height: 844 });
  const own = await openMonth(bo, false);
  await expect(own).toContainText("runs that you started");
  await expect(own).not.toContainText("By person");
  await expect(own).not.toContainText("Dee");
  await expect(own).not.toContainText("archived");
  const row = own.getByRole("row", { name: /Helper of Bo/ });
  await expect(row).toContainText("1 run, 1 min");
  await expect(row).toContainText("about $0.01");
  await ana.page.setViewportSize({ width: 390, height: 844 });
  for (const { page } of [ana, bo]) {
    for (const line of await page.locator(".ai-lines tbody tr").all()) {
      await expect(line.getByRole("rowheader")).toBeVisible();
      await expect(line.getByRole("cell")).toHaveCount(2);
      expect(
        await line.evaluate((tr) => {
          const box = tr.getBoundingClientRect();
          return (
            box.left >= 0 &&
            box.right <= window.innerWidth &&
            [...tr.children].every(
              (cell) => cell.scrollWidth <= cell.clientWidth,
            )
          );
        }),
      ).toBe(true);
    }
  }
});
