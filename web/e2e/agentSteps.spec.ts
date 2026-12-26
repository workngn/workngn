import { expect } from "@playwright/test";
import {
  connectComputer,
  createAgent,
  fits,
  lines,
  link,
  main,
  notYet,
  openAgents,
} from "./agentPages";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";

const title = "Before this agent can work";
const steps = (person: Person) =>
  person.page.getByRole("region", { name: title });
const next = (person: Person) => steps(person).locator("[aria-current=step]");

test("Bo sees what his agent still needs, step by step, and Ana only that something is missing", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await link(ana, "All projects").click();
  await ana.button("Create project").click();
  await ana.page.getByLabel("Name").fill("Web app");
  await ana.page.getByLabel("Prefix").fill("APP");
  await ana.page.getByLabel("Home channel").selectOption("# general");
  await ana.button("Create project").click();
  await expect(ana.heading("Web app")).toBeVisible();

  const runner = newRunner();
  runner.installClaude("strange");
  await connectComputer(bo, runner);
  await createAgent(bo, "Claude");
  // This runner may not use that Claude Code, and nobody can do anything about it.
  await expect(main(bo)).toContainText(notYet);
  await expect(next(bo)).toContainText("Approve a folder");
  await expect(steps(bo)).toContainText("Done: Connect a computer");
  await expect(steps(bo)).toContainText("Done: Install Git and Claude Code");
  await expect(steps(bo)).not.toContainText("API key");
  await expect(steps(bo)).not.toContainText("Save a key"); // this runner can't keep one
  await fits(bo);
  // Ana hears nothing about Bo's computer.
  await openAgents(ana);
  await link(ana, "Claude").click();
  const waiting = "Ask Bo to finish setting up this agent before it can work.";
  await expect(main(ana)).toContainText("Only Bo can edit this agent.");
  await expect(main(ana)).toContainText(notYet);
  await expect(main(ana)).not.toContainText(waiting); // the page doesn't tell others about folders

  await runner.close();
  await expect(next(bo)).toContainText("Bring the computer online");
  const away = "Bo's computer has been offline since";
  await expect(main(ana)).toContainText(away);
  await expect(main(ana)).not.toContainText(waiting);
  await expect(steps(ana)).toHaveCount(0);
  await expect(next(bo)).toContainText("workngn-runner run");
  runner.installClaude("pretend");
  await runner.run();
  // It's there now, but nobody has said yes to it. Until then, no agent starts.
  await expect(next(bo)).toContainText("Connect Claude Code", {
    timeout: 20_000,
  });
  await expect(next(bo)).toContainText(
    "workngn-runner coding-tools connect claude",
  );
  await fits(bo);
  await runner.connectClaude();
  await expect(next(bo)).toContainText("Approve a folder", { timeout: 20_000 });
  await expect(main(ana)).not.toContainText(waiting);

  await expect(main(ana)).not.toContainText(away);

  // With the last step done, the list goes away. Then nothing says any more that it can't work.
  await runner.command("allow", "APP", runner.newProject("web-app"));
  await expect(steps(bo)).toHaveCount(0);
  await expect(main(bo)).not.toContainText(notYet);

  // Ana disconnects the computer as a workspace owner. Then everything starts again.
  await openMenu(ana.page);
  await link(ana, "Computers").click();
  const disconnect = lines(ana).getByRole("button", { name: /^Disconnect/ });
  await disconnect.click();
  await disconnect.click();
  await expect(next(bo)).toContainText("Next: Connect a computer");
  await expect(link(bo, "Choose another computer")).toBeVisible();
});
