import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { main, startProject, title } from "./ticketing";

test("a lost workspace reply tells the owner to check before trying again", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  const { page } = ana;
  await page.route("**/workspaces", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    await route.fetch();
    await route.abort();
  });
  await page.getByLabel("Name").fill("Shop");
  await ana.button("Create workspace").click();
  await expect(page.getByRole("alert")).toContainText("Reload Home");
  await expect(page.getByLabel("Name")).toHaveValue("Shop");
  await page.reload();
  await expect(
    page
      .getByLabel("Workspace", { exact: true })
      .locator("option", { hasText: /^Shop$/ }),
  ).toHaveCount(1);
});

test("switching invite links clears the previous join form during lookup", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  for (const person of [bo, await open("Cem")]) {
    const { page } = person;
    await page.route("**/invitations/look-up", (route) =>
      route.fulfill({ json: { workspaceName: "Shop", invitedBy: "Ana" } }),
    );
    await page.goto("/join#one");
    await expect(person.heading("Join Shop")).toBeVisible();
    let finish = () => {};
    const wait = new Promise<void>((resolve) => {
      finish = resolve;
    });
    await page.route("**/invitations/look-up", async (route) => {
      await wait;
      await route.abort();
    });
    try {
      await page.evaluate(() => {
        window.location.hash = "two";
      });
      await expect(page.getByText("Checking invite link…")).toBeVisible();
      await expect(person.heading("Join Shop")).toHaveCount(0);
    } finally {
      finish();
    }
    await expect(
      person.heading("This link can't be checked yet"),
    ).toBeVisible();
    await expect(page.getByText("Ana invited you to Shop.")).toHaveCount(0);
  }
});

test("the ticket explains missing people until assignment works again", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Pack orders");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Pack orders")).toBeVisible();
  await bo.page.goto(ana.page.url());
  await expect(bo.heading("Pack orders")).toBeVisible();
  let answer = () => {};
  const wait = new Promise<void>((resolve) => {
    answer = resolve;
  });
  await ana.page.route("**/members", async (route) => {
    await wait;
    await route.abort();
  });
  await ana.page.reload();
  await expect(main(ana).getByText("Loading people…")).toBeVisible();
  answer();
  const problem = main(ana).getByText("The list of people couldn't be loaded.");
  await expect(problem).toBeVisible();
  await ana.page.unroute("**/members");
  await ana.page.getByLabel("Assignee").selectOption("Bo");
  await expect(problem).toHaveCount(0);
  await expect(
    bo.page.getByLabel("Assignee").locator("option:checked"),
  ).toHaveText("Bo");
  await ana.page.getByLabel("Status", { exact: true }).selectOption("Done");
  await expect(bo.page.getByLabel("Status", { exact: true })).toHaveValue(
    "done",
  );
});

test("Cem joins a busy team, asks a question and finishes a ticket", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await ana.saveAll(["<@channel> Last month's news"]);
  const invite = await ana.createInviteLink();
  await startProject(ana);
  await title(ana).fill("Pack orders");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Pack orders")).toBeVisible();
  const ticket = ana.page.url();
  const workspace = new URL(ticket).pathname.split("/")[2];
  for (let i = 1; i <= 68; i++) {
    await ana.ask("POST", `/workspaces/${workspace}/channels`, {
      name: `team-${i}`,
    });
  }
  await ana.page
    .getByRole("navigation", { name: "Channels" })
    .getByRole("link", { name: "# shop" })
    .click();
  await expect(ana.heading("# shop")).toBeVisible();
  await ana.saveAll(Array.from({ length: 56 }, (_, i) => `Dispatch note ${i}`));

  const cem = await open("Cem");
  const { page } = cem;
  await cem.joinWith(invite, "Acme");
  const inbox = page.getByRole("link", { name: /^Inbox/ });
  await expect(inbox).toHaveAccessibleName("Inbox");
  const fresh = page.getByRole("separator", { name: "New messages" });
  await expect(
    main(cem)
      .locator(".message")
      .filter({ hasText: "@channel Last month's news" }),
  ).toBeVisible();
  await expect(fresh).toHaveCount(0);
  const channels = page.getByRole("navigation", { name: "Channels" });
  await channels.getByRole("link", { name: "All channels" }).click();
  await expect(cem.heading("All channels")).toBeVisible();
  await page.getByLabel("Find a channel").fill("shop");
  await main(cem).getByRole("link", { name: "# shop" }).click();
  await expect(cem.heading("# shop")).toBeVisible();
  await cem.button("Join channel").click();
  const box = page.getByLabel("Message #shop");
  await expect(box).toBeVisible();
  await cem.button("Show earlier messages").click();
  await cem.sees("Dispatch note 0");
  await expect(fresh).toHaveCount(0);

  await page
    .getByRole("navigation", { name: "Direct messages" })
    .getByRole("link", { name: "All direct messages" })
    .click();
  await page.getByLabel("Find a person or conversation").fill("Ana");
  await cem.button("Ana").click();
  await expect(cem.heading("Ana")).toBeVisible();
  await expect(
    page.getByText("Only the people in this conversation can read this."),
  ).toBeVisible();
  const direct = page.getByLabel("Message Ana");
  await direct.fill("Is shop the right place?");
  await direct.press("Enter");
  await cem.sees("Is shop the right place?");
  await channels.getByRole("link", { name: "# shop" }).click();
  await expect(cem.heading("# shop")).toBeVisible();
  await box.focus();
  await expect(
    page.getByText("Everyone in this workspace can read this."),
  ).toBeVisible();
  await box.pressSequentially("@chan");
  const names = page.getByRole("listbox", { name: "People to mention" });
  await names.getByRole("option", { name: /^channel\b/ }).click();
  await expect(box).toHaveValue("@channel ");
  await box.press("Enter");
  await expect(page.getByRole("alert")).toHaveText(
    "Tell up to 1 person in this channel?",
  );
  await cem.button("Keep writing").click();
  await expect(box).toBeFocused();
  await box.fill("Where are the labels? @an");
  await names.getByRole("option", { name: "Ana", exact: true }).click();
  await expect(page.getByText("This tells Ana.")).toBeVisible();
  await box.press("Enter");
  const question = main(ana)
    .locator(".message")
    .filter({ hasText: "Where are the labels? @Ana" });
  await question.hover();
  await question.getByRole("link", { name: "Reply", exact: true }).click();
  const reply = ana.page.getByRole("textbox", { name: "Reply", exact: true });
  await expect(reply).toBeFocused();
  await reply.fill("In the top drawer.");
  await reply.press("Enter");
  await channels.getByRole("link", { name: /New replies/ }).click();
  const thread = page.getByRole("complementary", { name: "Thread in #shop" });
  await expect(thread.getByText("In the top drawer.")).toBeVisible();
  await expect(
    thread.getByText(/Replies here stay together, in a thread/),
  ).toBeVisible();

  await ana.page.goto(ticket);
  await expect(ana.heading("Pack orders")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Cem");
  await expect(inbox).toHaveAccessibleName(/waiting for you/);
  await inbox.click();
  await expect(cem.heading("Inbox")).toBeVisible();
  await main(cem).getByRole("link", { name: "Open ticket" }).click();
  await expect(cem.heading("Pack orders")).toBeVisible();
  await page.getByLabel("Status", { exact: true }).selectOption("Done");
  await expect(ana.page.getByLabel("Status", { exact: true })).toHaveValue(
    "done",
  );
});
