import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { threadsOf } from "./thread";
import { main, startProject, ways } from "./ticketing";

test("the thread catches up after reconnecting and the ticket leads back to the first message", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  await startProject(ana);
  const his = threadsOf(bo);
  await bo.say("Cards fail");
  await his.open("Cards fail");
  const [channel, first] = new URL(bo.page.url()).pathname.split("/t/");
  await bo.saveAll(["One", "Two", "Three", "Four", "Five"]);
  await ways(ana, "Channels").getByRole("link", { name: "# general" }).click();
  const hers = threadsOf(ana);
  await hers.channel.getByRole("link", { name: /5 replies/ }).click();
  await ana.button("Create ticket").click();
  await hers.panel.getByLabel("Title").fill("Fix checkout");
  await ana.button("Create ticket").click();
  const link = { name: /PAY-1 Fix checkout/ };
  await hers.panel.getByRole("link", link).click();
  const card = his.panel.getByRole("paragraph").filter({ hasText: "Ticket:" });
  await expect(card).toContainText("Todo");
  const status = ana.page.getByLabel("Status", { exact: true });
  await status.selectOption("Done");
  await expect(card).toContainText("Done");
  await bo.loseConnection("now", true);
  await status.selectOption("Todo");
  await expect(status).toHaveValue("todo");
  await bo.getConnectionBack();
  await expect(card).toContainText("Todo");
  await status.selectOption("Done");
  await expect(card).toContainText("Done");
  await card.getByRole("link", link).press("Enter");
  const back = main(bo).getByRole("link", { name: "Thread in #general" });
  await expect(back).toHaveAttribute("href", `${channel}?message=${first}`);
  await back.press("Enter");
  await expect(his.inChannel("Cards fail")).toBeInViewport();
});

test("Bo turns a thread into a ticket with the keyboard", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana); // at home in #shop, and Bo isn't in it
  const [hers, his] = [threadsOf(ana), threadsOf(bo)];
  await bo.say("**Paying fails**\nSince this morning");
  await his.channel
    .getByRole("listitem")
    .filter({ hasText: "Since this morning" })
    .getByRole("link", { name: "Reply", exact: true })
    .press("Enter");
  await his.reply("Only old cards");

  const { page } = bo;
  await his.panel.getByRole("button", { name: "Create ticket" }).press("Enter");
  const title = his.panel.getByLabel("Title");
  await expect(title).toBeFocused();
  await expect(title).toHaveValue("Paying fails");
  await expect(his.panel.getByLabel("Project")).toHaveText(/Checkout \(PAY\)/);

  // Escape closes only the form, and what was typed is still there afterwards.
  await page.keyboard.type("Old cards fail");
  await page.keyboard.press("Escape");
  await expect(
    his.panel.getByRole("button", { name: "Create ticket" }),
  ).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(title).toHaveValue("Old cards fail");
  await page.keyboard.press("Enter");
  const link = his.panel.getByRole("link", { name: "PAY-1 Old cards fail" });
  await expect(link).toBeFocused();
  await expect(his.panel).toContainText("Bo created PAY-1");

  // The ticket has the thread that was already there.
  await page.keyboard.press("Enter");
  await expect(bo.heading("Old cards fail")).toBeVisible();
  await expect(main(bo)).toContainText("Since this morning");
  await expect(main(bo)).toContainText("Only old cards");

  await ways(ana, "Channels").getByRole("link", { name: "# general" }).click();
  await hers.channel.getByRole("link", { name: /2 replies/ }).click();
  await expect(
    hers.panel.getByRole("link", { name: "PAY-1 Old cards fail" }),
  ).toBeVisible();
});

test("a thread says only that it has a ticket to people who can't see it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await bo.say("Paying fails");
  await threadsOf(bo).open("Paying fails");
  await ways(ana, "Channels").getByRole("link", { name: "# general" }).click();
  const [hers, his] = [threadsOf(ana), threadsOf(bo)];
  await hers.open("Paying fails");
  await ana.button("Create ticket").click();
  await hers.panel.getByLabel("Title").fill("Costs of the old cards");
  await ana.button("Create ticket").click();
  const link = { name: "PAY-1 Costs of the old cards" };
  await expect(hers.panel.getByRole("link", link)).toBeVisible();
  await expect(his.panel.getByRole("link", link)).toBeVisible(); // without reloading

  // Bo isn't in #shop. When it becomes private, the ticket is gone for Bo, but not its thread.
  await ways(ana, "Channels").getByRole("link", { name: "# shop" }).click();
  await ana.page.getByRole("link", { name: "Show people" }).click();
  await ana.button("Make channel private").click();
  await ana.button("Make channel private").click(); // the question
  await expect(ana.heading("# shop Private")).toBeVisible();
  await expect(his.panel).toContainText("This thread already has a ticket.");
  await expect(his.panel).not.toContainText("Costs of the old cards");
  await expect(bo.button("Create ticket")).toHaveCount(0);
  await bo.page.reload();
  await expect(his.panel).toContainText("This thread already has a ticket.");
  await expect(his.panel).not.toContainText("Costs of the old cards");
});

test("a suggested title keeps the spelling of a mentioned name", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await bo.say("Ask about checkout");
  await bo.hasSentAll();
  await bo.page.route("**/replies", async (route) => {
    const response = await route.fetch();
    const thread = await response.json();
    const id = thread.first.author.id;
    thread.first.text = `**Ask** <@person:${id}> about checkout`;
    thread.first.mentions = [{ id, name: "**Bo  Cy**" }];
    await route.fulfill({ response, json: thread });
  });
  const thread = threadsOf(bo);
  await thread.open("Ask about checkout");
  await thread.panel.getByRole("button", { name: "Create ticket" }).click();
  await expect(thread.panel.getByLabel("Title")).toHaveValue(
    "Ask @**Bo  Cy** about checkout",
  );
});
