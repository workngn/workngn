import { expect, type Route } from "@playwright/test";
import {
  connectComputer,
  createAgent,
  escapeFromWords,
  fits,
  link,
  main,
} from "./agentPages";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";

type Secret = { name: string; website: string; changedAt: string };

/**
 * Secrets are off, so the real server refuses them. This pretends that they are on. The tests of the
 * server itself try the real requests.
 */
async function turnOn({ page }: Person) {
  let secrets: Secret[] = [];
  await page.route("**/api/v1/workspaces", async (route: Route) => {
    const response = await route.fetch();
    const body = await response.json();
    for (const one of body.workspaces ?? []) one.agentSecrets = true;
    await route.fulfill({ response, json: body });
  });
  await page.route(/\/agents\/[^/]+\/secrets(\/[^/]+)?$/, async (route) => {
    const request = route.request();
    const name = request.url().split("/secrets/")[1];
    if (request.method() === "POST") {
      const { name, website } = request.postDataJSON();
      if (name !== name.toUpperCase())
        return route.fulfill({
          status: 400,
          json: { code: "invalid_request", message: "Capital letters only." },
        });
      secrets.push({ name, website, changedAt: "2027-01-02T14:02:00Z" });
    }
    if (request.method() === "DELETE")
      secrets = secrets.filter((one) => one.name !== name);
    await route.fulfill({ json: { secrets } });
  });
  await page.reload();
}

test("as long as secrets are off, no page says a word about them", async ({
  open,
  newRunner,
}) => {
  const { bo } = await startTeam(open);
  await connectComputer(bo, newRunner());
  await createAgent(bo, "Claude");
  await expect(bo.heading("Skills")).toBeVisible();
  await bo.button("Archive agent").click();
  await expect(main(bo)).toContainText("You can restore it later.");
  await expect(main(bo)).not.toContainText(/secret/i);
});

test("Bo adds, replaces and deletes a secret, and each question warns him", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  await connectComputer(bo, newRunner());
  await createAgent(bo, "Claude");
  await turnOn(bo);
  const { page } = bo;
  await expect(main(bo)).toContainText("Claude has no secrets.");
  await bo.button("Add a secret").click();
  await expect(page.getByLabel("Name")).toBeFocused();
  await page.getByLabel("Name").fill("npm");
  await escapeFromWords(page.getByLabel("Name"));
  await expect(page.getByLabel("Name")).toHaveValue("npm");
  await page.getByLabel("Name").press("Escape");
  await expect(page.getByLabel("Name")).toHaveCount(0);
  await bo.button("Add a secret").click();
  await page.getByLabel("Name").fill("npm");
  await page.getByLabel("Website").fill("registry.npmjs.org");
  await page.getByLabel("Secret", { exact: true }).fill("a-made-up-value");
  await expect(page.getByLabel("Secret", { exact: true })).toHaveAttribute(
    "type",
    "password",
  );
  await bo.button("Add secret").click();
  await expect(page.getByRole("alert")).toContainText("Capital letters only.");
  await page.getByLabel("Name").fill("NPM_TOKEN");
  await bo.button("Add secret").click();
  await expect(main(bo)).toContainText("You added a secret.");
  await expect(main(bo)).toContainText("Only for registry.npmjs.org");
  await expect(bo.heading("Secrets")).toBeFocused();

  await bo.button("Replace NPM_TOKEN").click();
  await page.getByLabel("New secret").fill("another-value");
  await bo.button("Replace secret").click();
  await expect(main(bo)).toContainText("You replaced NPM_TOKEN.");
  await bo.button("Delete NPM_TOKEN").click();
  await expect(bo.button("Keep secret")).toBeFocused();
  await expect(main(bo)).toContainText(
    "Delete the secret NPM_TOKEN for Claude? Nobody can bring it back here.",
  );
  await bo.button("Delete secret").click();
  await expect(main(bo)).toContainText("Claude has no secrets.");

  // Each way to lose them says so before.
  const gone = "secrets are deleted";
  await bo.button("Archive agent").click();
  await expect(main(bo)).toContainText(`Its ${gone}`);
  await openMenu(page);
  await link(bo, "Computers").click();
  await page.getByRole("button", { name: /^Disconnect/ }).click();
  await expect(main(bo)).toContainText(`Its agents' ${gone}`);
  // Ana can't change the agent, so she sees nothing of it, although she owns the workspace.
  await turnOn(ana);
  await openMenu(ana.page);
  await link(ana, "Agents").click();
  await link(ana, "Claude").click();
  await expect(ana.heading("Skills")).toBeVisible();
  await expect(ana.heading("Secrets")).toHaveCount(0);
  await openMenu(ana.page);
  await link(ana, "Members").click();
  await ana.button("Remove Bo").click();
  await expect(main(ana)).toContainText(`Their agents' ${gone}`);
});

test("on a phone, the form for a secret fits", async ({ open, newRunner }) => {
  const { bo } = await startTeam(open, { phone: true });
  await connectComputer(bo, newRunner());
  await createAgent(bo, "Claude");
  await turnOn(bo);
  await bo.button("Add a secret").click();
  await expect(bo.page.getByLabel("Website")).toBeVisible();
  await fits(bo);
});

test("the secret form explains both lengths", async ({ open, newRunner }) => {
  const { bo } = await startTeam(open);
  await connectComputer(bo, newRunner());
  await createAgent(bo, "Claude");
  await turnOn(bo);
  await bo.button("Add a secret").click();
  await expect(bo.page.getByLabel("Name")).toHaveAccessibleDescription(
    /100 characters.*digit/,
  );
  await expect(
    bo.page.getByLabel("Secret", { exact: true }),
  ).toHaveAccessibleDescription(/8 to 4,000 characters/);
});
