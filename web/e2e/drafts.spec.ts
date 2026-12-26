import { expect } from "@playwright/test";
import { request, test, turnOn } from "./aiHelp";
import { startTeam } from "./journey";
import { threadsOf } from "./thread";
import { main, startProject, ways } from "./ticketing";

const answer = JSON.stringify({
  title: "Old cards fail",
  description: "Paying fails since this morning.\n\n- Only old cards",
  priority: "high",
  labels: [1],
});

test("Bo changes a draft and creates the ticket", async ({ open, fake }) => {
  fake.say(answer);
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  const { projects } = await request(ana.page, "GET", "projects");
  for (const [name, color] of [
    ["Bug", "teal"],
    ["Payments", "blue"],
  ])
    await request(ana.page, "POST", `projects/${projects[0].id}/labels`, {
      id: crypto.randomUUID(),
      name,
      color,
    });
  await bo.say("Paying fails");
  const { open: openThread, reply, panel, box } = threadsOf(bo);
  await openThread("Paying fails");
  const button = (name: string) => panel.getByRole("button", { name });
  const offer = button("Draft with AI");
  await expect(button("Create ticket")).toBeVisible();
  await expect(offer).toHaveCount(0); // drafts are off
  await turnOn(ana, fake, "drafts");
  await reply("Only old cards");

  // The question starts on the safe answer. Escape closes it, and not the thread.
  await offer.click();
  await expect(panel.getByRole("group")).toContainText(
    "It gets the text of 2 messages, the names of their writers and of attached files, and the names of the project's labels.",
  );
  await expect(button("Cancel")).toBeFocused();
  await bo.page.keyboard.press("Escape");
  await expect(offer).toBeFocused();
  expect(fake.asked).toHaveLength(0);

  // Bo closes the thread while the AI writes. The draft is paid, so it's there afterwards.
  const goOn = fake.hold();
  await offer.click();
  await button("Send thread").click();
  await expect(panel.getByText("is reading 2 messages.")).toBeVisible();
  await expect(button("Drafting…")).toBeFocused();
  await bo.page.keyboard.press("Escape");
  await expect(panel).toHaveCount(0);
  goOn();
  await openThread("Paying fails");
  const title = panel.getByLabel("Title");
  await expect(title).toHaveValue("Old cards fail");
  await expect(box).toBeFocused(); // it takes the focus from nobody
  await expect(panel).toContainText("It can be wrong, so check it first.");
  await expect(panel.getByLabel("Description")).toHaveValue(/- Only old cards/);
  const more = panel.locator("form summary").filter({ hasText: /^More/ });
  await expect(more).toContainText("High, Bug");
  await more.press("Enter");
  await expect(panel.getByLabel("Assignee")).toHaveValue("");
  await expect(panel.getByLabel("Priority")).toHaveValue("high");
  await expect(button("Remove the label Bug")).toBeVisible();
  await expect(button("Create ticket")).toBeInViewport(); // without scrolling
  await expect(panel).not.toContainText("Bo created");

  // What Bo changes stays when somebody changes the thread, and when the form is closed.
  await title.fill("Old cards fail at the checkout");
  await expect(panel).not.toContainText("The thread has changed");
  await ana.page.getByRole("link", { name: "# general" }).first().click();
  const thread = threadsOf(ana);
  await thread.open("Paying fails");
  await thread.reply("New cards too");
  await expect(
    panel.getByText(
      "The thread has changed since this draft. Check it before you create the ticket.",
    ),
  ).toBeVisible();
  await expect(title).toHaveValue("Old cards fail at the checkout");
  await panel.locator("summary", { hasText: "Labels" }).click();
  await panel.getByLabel("Payments").check();
  await bo.page.keyboard.press("Escape"); // closes only the list
  await panel.getByLabel("Priority").selectOption("urgent");
  await title.press("Escape");
  await expect(offer).toHaveCount(0);
  await button("Open ticket draft").click();
  await expect(title).toHaveValue("Old cards fail at the checkout");
  await button("Create ticket").click();
  await panel
    .getByRole("link", { name: "PAY-1 Old cards fail at the checkout" })
    .click();
  await expect(bo.heading("Old cards fail at the checkout")).toBeVisible();
  await expect(main(bo).getByLabel("Priority")).toHaveValue("urgent");
  await expect(main(bo)).toContainText("Bug");
  await expect(main(bo)).toContainText("Payments");
  await expect(main(bo)).toContainText("Paying fails since this morning.");
  expect(fake.asked).toHaveLength(1);
});

test("a draft that fails says why, and one that nobody wants goes away", async ({
  open,
  fake,
}) => {
  fake.say(answer);
  const { ana } = await startTeam(open);
  await startProject(ana);
  await turnOn(ana, fake, "drafts");
  await ways(ana, "Channels").getByRole("link", { name: "# general" }).click();
  await ana.say("Paying fails");
  const { open: openThread, panel } = threadsOf(ana);
  await openThread("Paying fails");
  const button = (name: string) => panel.getByRole("button", { name });
  fake.refuse(429);
  await button("Draft with AI").click();
  await button("Send thread").click();
  await expect(panel.getByRole("alert")).toContainText(
    "is overloaded. There is no draft.",
  );
  fake.refuse(0);
  await button("Draft with AI").click(); // the yes still counts
  await expect(panel.getByLabel("Title")).toHaveValue("Old cards fail");
  // One wrong click doesn't lose what is paid and changed. Escape closes only the question.
  await panel.getByLabel("Description").fill("I changed this");
  await button("Discard draft").click();
  await expect(button("Keep draft")).toBeFocused();
  await ana.page.keyboard.press("Escape");
  await expect(button("Discard draft")).toBeFocused();
  await expect(panel.getByLabel("Description")).toHaveValue("I changed this");
  await ana.page.reload();
  await button("Open ticket draft").click();
  await expect(panel).toContainText("This page was loaded again");
  await expect(panel.getByLabel("Description")).toHaveValue("I changed this");
  await button("Discard draft").click();
  await button("Discard draft").click();
  await expect(panel.getByLabel("Title")).toHaveCount(0);
  await expect(button("Draft with AI")).toBeVisible();
  await button("Create ticket").click();
  await expect(panel.getByLabel("Title")).toHaveValue("Paying fails");
  await expect(panel.getByLabel("Description")).toHaveCount(0);

  // What she chooses herself stays, also when the AI suggests something else.
  const more = panel.locator("form summary").filter({ hasText: /^More/ });
  await more.click();
  await panel.getByLabel("Assignee").selectOption({ label: "Bo" });
  await panel.getByLabel("Priority").selectOption("urgent");
  await button("Cancel").click();
  await button("Draft with AI").click();
  await button("Send thread").click();
  await expect(panel.getByLabel("Title")).toHaveValue("Old cards fail");
  await expect(more).toContainText("Bo, Urgent");
});

test("agreeing to a summary still leaves project labels unsent until a separate yes", async ({
  open,
  fake,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  const { projects } = await request(ana.page, "GET", "projects");
  await request(ana.page, "POST", `projects/${projects[0].id}/labels`, {
    id: crypto.randomUUID(),
    name: "Billing",
    color: "teal",
  });
  const serviceId = await turnOn(ana, fake, "summaries");
  await request(ana.page, "PUT", "ai/drafts", { serviceId, model: "small" });
  fake.say(
    JSON.stringify({
      about: [{ text: "Old cards fail", messages: [1] }],
      decided: [],
      open: [],
    }),
  );
  await bo.say("Payment problem");
  const thread = threadsOf(bo);
  await thread.open("Payment problem");
  await thread.reply("New cards work");
  const button = (name: RegExp) => thread.panel.getByRole("button", { name });
  await button(/^Summarize with/).click();
  await button(/^Send thread$/).click();
  await expect(
    thread.panel.getByRole("region", { name: "Summary" }),
  ).toBeVisible();
  await button(/^Draft with AI$/).click();
  await expect(thread.panel.getByRole("group")).toContainText(
    "project's labels",
  );
  expect(fake.asked).toHaveLength(1);
  expect(fake.asked[0]).not.toContain("Billing");
  fake.say(answer);
  await button(/^Send thread$/).click();
  await expect(thread.panel.getByLabel("Title")).toHaveValue("Old cards fail");
  expect(fake.asked).toHaveLength(2);
  expect(fake.asked[1]).toContain("Billing");
});
