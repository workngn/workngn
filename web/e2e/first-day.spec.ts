import { expect } from "@playwright/test";
import { link, main, openAgents } from "./agentPages";
import { approve, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import { openAccount } from "./menu";
import { openProject, startProject, title } from "./ticketing";

test("from a shared invitation to the team's first result", async ({
  open,
  newRunner,
}) => {
  test.setTimeout(120_000);
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  const message = page.getByLabel("Message #general");
  await message.fill("We need to check payments.");
  await message.press("Enter");
  await bo.sees("We need to check payments.");
  const invite = await ana.createInviteLink();
  const cy = await open("Cy");
  await link(ana, "Members").click();
  await cy.joinWith(invite, "Acme");
  await expect(ana.button("Make owner Cy")).toBeVisible();
  await cy.page.goto(invite);
  await cy.button("Join Acme").click();
  await expect(cy.heading("# general")).toBeVisible();
  await (await open("Dan")).joinWith(invite, "Acme");
  await expect(ana.button("Make owner Dan")).toBeVisible();
  await expect(ana.button("Make owner Cy")).toHaveCount(1);

  await link(cy, "All channels").click();
  await link(ana, "All channels").click();
  await ana.button("Create channel").click();
  await page.getByLabel("Name").fill("dispatch");
  await ana.button("Create channel").click();
  await expect(ana.heading("# dispatch")).toBeVisible();
  await expect(
    main(cy).getByRole("button", { name: /Join #\s*dispatch/ }),
  ).toBeVisible();

  await link(ana, "All channels").click();
  await ana.button("Create channel").click();
  await page.getByLabel("Name").fill("plans");
  await page.getByLabel("Who can see it").selectOption("private");
  await ana.button("Create channel").click();
  await expect(ana.heading("# plans Private")).toBeVisible();
  await link(ana, "Show people").click();
  await page.getByLabel("Add someone from the workspace").selectOption("Bo");
  await ana.button("Add person").click();
  await expect(link(bo, /^# plans/)).toBeVisible();
  await expect(link(cy, /^# plans/)).toHaveCount(0);
  await expect(main(cy)).not.toContainText("plans");

  await startProject(ana);
  await expect(main(ana)).toContainText("No tickets yet");
  await openProject(bo);
  const assignee = page.getByLabel("Assignee");
  for (let number = 1; number <= 10; number++) {
    if (number > 1) await openProject(ana);
    const name = `Check payment ${number}`;
    await title(ana).fill(name);
    await ana.button("Create ticket").click();
    await expect(ana.heading(name)).toBeVisible();
    const ticket = main(bo).getByRole("link", {
      name: `PAY-${number} ${name}`,
    });
    await expect(ticket).toBeVisible();
    if (number === 1) {
      await expect(main(bo)).not.toContainText("No tickets yet");
      await assignee.selectOption("Bo");
      await expect(ticket).toContainText("Bo");
    }
    if (number === 10) await ticket.click();
  }
  await expect(assignee.getByRole("option", { name: "Eve" })).toHaveCount(0);
  await (await open("Eve")).joinWith(invite, "Acme");
  await assignee.selectOption("Eve");
  await expect(
    bo.page.getByLabel("Assignee").locator("option:checked"),
  ).toHaveText("Eve");

  await openAccount(page);
  await link(ana, "Example: small shop").click();
  await link(ana, "Open your projects").click();
  await expect(ana.heading("All projects")).toBeVisible();
  await expect(ana.heading("No projects yet")).toHaveCount(0);

  const laptop = newRunner();
  laptop.installClaude("pretend");
  await page.route("**/computers", (route) => route.abort());
  await openAgents(ana);
  await expect(ana.heading("Your computers can't be shown")).toBeVisible();
  await expect(link(ana, "Create an agent")).toHaveCount(0);
  await page.unroute("**/computers");
  await expect(link(ana, "Connect a computer")).toBeVisible({
    timeout: 10_000,
  });
  await link(ana, "Connect a computer").click();
  await page.getByLabel("Code").fill(await laptop.startConnecting());
  await ana.button("Check code").click();
  await ana.button("Connect computer").click();
  await expect(ana.heading("Now type yes on the computer")).toBeVisible();
  await laptop.answer("yes");
  await link(ana, "Create an agent").click();
  await page.getByLabel("Name").fill("Claude");
  await ana.button("Create agent").click();
  await expect(ana.heading("Claude Agent")).toBeVisible();
  await page.reload();
  await expect(main(ana)).toContainText("workngn-runner allow PAY .");
  await approve(laptop);
  await expect(link(ana, "Open PAY tickets")).toBeVisible();
  await expect(main(ana)).not.toContainText("workngn-runner allow PAY .");
  await link(ana, "Open PAY tickets").press("Enter");
  await main(ana)
    .getByRole("link", { name: "PAY-10 Check payment 10" })
    .click();
  await assignee.selectOption("Claude");
  await ana.button("Start Claude").click();
  await expect(work(bo)).toContainText("It works on this ticket now.", {
    timeout: 30_000,
  });
  await page.reload();
  laptop.letAgentFinish();
  for (const person of [ana, bo]) {
    await expect(person.page.getByLabel("Status")).toHaveValue("in_review");
    await expect(
      work(person).getByRole("region", { name: "Claude says" }),
    ).toContainText("Changed: Paying is tried again.");
  }
});
