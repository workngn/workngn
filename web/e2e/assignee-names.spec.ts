import { expect } from "@playwright/test";
import { agentTeam } from "./agentRuns";
import { test } from "./journey";
import { title } from "./ticketing";

test("Assignee tells people and agents with the same name apart", async ({
  open,
  newRunner,
}) => {
  const { ana } = await agentTeam(open, newRunner());
  const { page } = ana;
  await page.route("**/members", async (route) => {
    const response = await route.fetch();
    const { members } = await response.json();
    members.push({
      ...members.find((person: { name: string }) => person.name === "Ana"),
      id: "other-ana",
      joinedAt: "2020-01-02T12:00:00Z",
    });
    await route.fulfill({ response, json: { members } });
  });
  await page.route("**/agents", async (route) => {
    const response = await route.fetch();
    const { agents } = await response.json();
    agents.push({ ...agents[0], id: "other-agent", ownerName: "Bo" });
    await route.fulfill({ response, json: { agents } });
  });
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await page.reload();
  const options = page.getByLabel("Assignee").locator("option");
  await expect(options.filter({ hasText: /^Ana, joined / })).toHaveCount(2);
  await expect(options.filter({ hasText: /^Ana, joined .*2020/ })).toHaveCount(
    1,
  );
  await expect(options.filter({ hasText: /^Bo$/ })).toHaveCount(1);
  for (const owner of ["Ana", "Bo"]) {
    await expect(
      options.filter({ hasText: `Claude, ${owner}'s agent` }),
    ).toHaveCount(1);
  }
});
