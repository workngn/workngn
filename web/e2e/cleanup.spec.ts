import { expect } from "@playwright/test";
import { connectComputer, createAgent, link, openAgents } from "./agentPages";
import { startTeam, test } from "./journey";
import { refuse } from "./refusal";
import { main, ways } from "./ticketing";

test("an owner keeps their place while tidying a workspace", async ({
  open,
  newRunner,
}) => {
  test.setTimeout(60_000);
  const { ana, bo } = await startTeam(open);
  const { page, button } = ana;
  const cy = await open("Cy");
  await cy.joinWith(await ana.createInviteLink(), "Acme");
  const root = `/workspaces/${new URL(page.url()).pathname.split("/")[2]}`;
  // Only the three people taking part need accounts.
  await page.route("**/workspaces/*/members", async (route) => {
    const response = await route.fetch();
    const data = await response.json();
    for (let i = 0; i < 27; i++)
      data.members.push({
        ...data.members[0],
        id: `person-${i}`,
        name: `Member ${i}`,
        role: "member",
      });
    await route.fulfill({ response, json: data });
  });
  const bosId = (await bo.ask("GET", "/me")).id;
  for (let i = 1; i < 40; i++) {
    const home = await ana.ask("POST", `${root}/channels`, {
      name: `team-${String(i).padStart(2, "0")}`,
    });
    if (i > 6) continue;
    const project = await ana.ask("POST", `${root}/projects`, {
      id: crypto.randomUUID(),
      name: `Project ${i}`,
      prefix: `PR${String.fromCharCode(64 + i)}`,
      homeChannelId: home.id,
    });
    if (i > 2) continue;
    const ticket = await ana.ask(
      "POST",
      `${root}/projects/${project.id}/tickets`,
      {
        id: crypto.randomUUID(),
        title: `Handover ${i}`,
      },
    );
    await ana.ask("PATCH", `${root}/tickets/${ticket.id}`, {
      assigneeId: bosId,
    });
  }
  await connectComputer(ana, newRunner());
  await createAgent(ana, "Scout");
  const { agents } = await ana.ask("GET", `${root}/agents`);
  for (let i = 1; i <= 7; i++) {
    const agent = await ana.ask("POST", `${root}/agents`, {
      id: crypto.randomUUID(),
      name: `Helper ${i}`,
      instructions: "",
      computerId: agents[0].computerId,
    });
    if (i === 7) await ana.ask("PUT", `${root}/agents/${agent.id}/archive`);
  }

  const browse = () =>
    ways(ana, "Channels").getByRole("link", { name: "All channels" }).click();
  const channel = (n: number) =>
    main(ana).getByRole("link", {
      name: `# team-${String(n).padStart(2, "0")}`,
      exact: true,
    });
  await browse();
  await expect(main(ana).getByRole("listitem")).toHaveCount(40);
  await channel(15).evaluate((el) => el.scrollIntoView({ block: "center" }));
  const top = (n: number) =>
    channel(n).evaluate((el) => el.getBoundingClientRect().top);
  const before = await top(15);
  for (let i = 15; i < 20; i++) {
    await channel(i).press("Enter");
    await page.getByText("Channel settings").click();
    await button("Archive channel").press("Enter");
    await expect(button("Keep channel open")).toBeFocused();
    await expect(main(ana)).toContainText("The tickets leave My work");
    if (i === 16) {
      await page.route("**/archive", refuse, { times: 1 });
      await button("Archive channel").press("Enter");
      await expect(main(ana)).toContainText("Something went wrong here.");
      await expect(button("Restore channel")).toHaveCount(0);
    }
    await button("Archive channel").press("Enter");
    await expect(button("Restore channel")).toBeVisible();
    await page.goBack();
    await expect(channel(i + 1)).toBeFocused();
    expect(await top(i + 1)).toBeCloseTo(before, 0);
  }
  await expect(ana.heading("Archived")).toBeVisible();
  await channel(16).press("Enter");
  await expect(main(ana)).toContainText("This channel is archived");
  await button("Restore channel").press("Enter");
  await expect(page.getByLabel("Message #team-16")).toBeVisible();
  await page.goBack();
  await expect(channel(17)).toBeFocused();

  await link(ana, "Members").click();
  const people = page.locator(".workspace-members > li");
  await expect(people).toHaveCount(30);
  await link(cy, "Members").click();
  await cy.button("Leave workspace").click();
  await cy.button("Leave workspace").click();
  await expect(people).toHaveCount(29);
  await button("Remove Bo").click();
  await button("Remove Bo").last().click();
  await link(ana, "2 open tickets need somebody else").press("Enter");
  const rows = main(ana).getByRole("listitem");
  await expect(rows).toHaveCount(2);
  const next = await rows.last().innerText();
  const ticketSaved = () =>
    page.waitForResponse(
      (r) => r.request().method() === "PATCH" && r.url().includes("/tickets/"),
    );
  for (const remaining of [1, 0]) {
    await rows.first().getByRole("link").press("Enter");
    const saved = ticketSaved();
    await page.getByLabel("Assignee").selectOption("Ana");
    expect((await saved).ok()).toBe(true);
    await page.goBack();
    await expect(ana.heading("Tickets to reassign")).toBeVisible();
    await expect(rows).toHaveCount(remaining);
    if (remaining) {
      await expect(rows.getByRole("link")).toBeFocused();
      expect(await rows.innerText()).toBe(next);
    }
  }
  await expect(main(ana)).toContainText("No tickets need somebody else.");
  await expect(ana.heading("Tickets to reassign")).toBeFocused();

  // Move the only use of Defect to Bug, leaving the old label intact.
  await ways(ana, "Projects")
    .getByRole("link", { name: "PRA Project 1", exact: true })
    .click();
  await main(ana)
    .getByRole("link", { name: /Handover 1/ })
    .click();
  for (const name of ["Defect", "Bug"]) {
    await button("New label").press("Enter");
    await page.getByLabel("Name of the new label").fill(name);
    const saved = ticketSaved();
    await button("Add label").press("Enter");
    expect((await saved).ok()).toBe(true);
  }
  const removed = ticketSaved();
  await button("Remove the label Defect").press("Enter");
  expect((await removed).ok()).toBe(true);
  await expect(button("Remove the label Bug")).toBeVisible();
  await expect(button("Remove the label Defect")).toHaveCount(0);

  // Project 6 has no open tickets and its own home channel.
  await browse();
  await channel(6).press("Enter");
  await page.getByText("Channel settings").click();
  await button("Archive channel").press("Enter");
  await button("Archive channel").press("Enter");
  await expect(button("Restore channel")).toBeVisible();
  await ways(ana, "Projects")
    .getByRole("link", { name: "All projects" })
    .click();
  await expect(rows).toHaveCount(6);
  await expect(ana.heading("In archived channels")).toBeVisible();
  await rows
    .last()
    .getByRole("link", { name: /Project 6/ })
    .press("Enter");
  await expect(main(ana)).toContainText("The home channel is archived");

  await openAgents(ana);
  await button("Show archived agents (1)").press("Enter");
  await expect(rows).toHaveCount(8);
  await link(ana, "Helper 3").press("Enter");
  await button("Archive agent").press("Enter");
  await button("Archive agent").press("Enter");
  await expect(button("Restore agent")).toBeVisible();
  await link(ana, "See all agents").press("Enter");
  await expect(link(ana, "Helper 4")).toBeFocused();
  await expect(rows.filter({ hasText: "Helper 3" })).toContainText("Archived");

  await link(ana, "Members").click();
  const cancel = page.getByRole("button", { name: /^Cancel link:/ });
  for (const count of [1, 2]) {
    await button("Create invite link").press("Enter");
    await expect(cancel).toHaveCount(count);
  }
  await cancel.first().press("Enter");
  await expect(cancel).toHaveCount(1);
  await expect(cancel).toBeFocused();
  await expect(people).toHaveCount(28);
  await page
    .getByLabel("Show", { exact: true })
    .selectOption({ label: "Owners (1)" });
  await expect(people).toHaveCount(1);
  await expect(people).toContainText("Ana");
});
