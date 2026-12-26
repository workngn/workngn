import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";
import { threadsOf } from "./thread";
import { main, startProject, title } from "./ticketing";

// The chat for people who use only the keyboard, or hear what a screen reader says.

test("a screen reader hears what others write, and nothing twice", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Before");
  await bo.sees("Before");
  await bo.page.reload();
  await bo.sees("Before");
  const news = bo.page.getByRole("log", { name: "Just arrived" });
  await expect(news).toHaveText("");
  await bo.say("My own");
  await ana.sees("My own");
  await ana.say("Can you **look**?");
  await expect(news).toHaveText("Ana: Can you **look**?");

  // A reply that is also in the channel is in both lists, but only the open thread says it.
  await bo.message("My own").getByRole("link", { name: "Reply" }).click();
  await expect(news).toHaveCount(2);
  const { panel } = threadsOf(ana);
  await ana.message("My own").getByRole("link", { name: "Reply" }).click();
  await panel.getByLabel(/^Also send to/).check();
  await panel.getByLabel("Reply", { exact: true }).fill("Here I am");
  await panel.getByRole("button", { name: "Send" }).click();
  await expect(news.getByText("Ana: Here I am")).toHaveCount(1);
  await expect(bo.page.getByText("Here I am", { exact: true })).toHaveCount(2);
  await expect(news.getByText("Ana: Here I am")).toHaveCount(1);
});

test("the keyboard keeps its place when a message is deleted or edited", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { keyboard } = ana.page;
  await ana.sayAll(["First", "Second"]);
  await ana.hasSentAll();
  const row = ana.page.locator(".message").last(); // its text changes
  const button = (name: string) => row.getByRole("button", { name });

  // Escape and "Keep message" both lead back, and the question has a name.
  await button("Delete").focus();
  for (const answer of ["Escape", "Enter"]) {
    await keyboard.press("Enter");
    const question = ana.page.getByRole("group", {
      name: "Delete this message, its files and reactions for everyone? Replies stay. You can't undo this.",
      exact: true,
    });
    await expect(
      question.getByRole("button", { name: "Keep message" }),
    ).toBeFocused();
    await keyboard.press(answer);
    await expect(question).toHaveCount(0);
    await expect(button("Delete")).toBeFocused();
  }

  await button("Edit").focus();
  await keyboard.press("Enter");
  await expect(ana.page.getByLabel("Edit message")).toBeFocused();
  await keyboard.press("Escape");
  await expect(button("Edit")).toBeFocused();
  await keyboard.press("Enter");
  await keyboard.type(", edited");
  await keyboard.press("Enter");
  await expect(row).toContainText("Second, edited");
  await expect(button("Edit")).toBeFocused();

  await button("Delete").focus();
  await keyboard.press("Enter");
  await ana.button("Delete message").focus();
  await keyboard.press("Enter");
  await expect(ana.page.getByText("Second, edited")).toHaveCount(0);
  await expect(ana.page.locator(".message:focus")).toHaveCount(1);
});

test("each message is one stop for Tab, with the arrows inside", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await ana.sayAll(["First", "Second", "Third"]);
  await ana.hasSentAll();
  const inRow = (text: string, name: string) =>
    ana.message(text).getByRole("button", { name, exact: true });
  await expect(
    ana.message("First").getByRole("toolbar", { name: "Ana's message" }),
  ).toBeVisible();
  const reply = (text: string) =>
    ana.message(text).getByRole("link", { name: "Reply" });
  await reply("First").focus();
  await page.keyboard.press(tabKey(page));
  await expect(reply("Second")).toBeFocused();
  await page.keyboard.press("ArrowRight");
  await expect(inRow("Second", "React")).toBeFocused();
  await page.keyboard.press("End");
  await expect(inRow("Second", "Delete")).toBeFocused();
  await page.keyboard.press("ArrowRight");
  await expect(reply("Second")).toBeFocused();
  await page.keyboard.press(tabKey(page));
  await expect(reply("Third")).toBeFocused();
});

test("Escape on the question about a reply doesn't close the thread", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const threads = threadsOf(ana);
  await ana.say("Question");
  await ana.message("Question").hover();
  await ana.message("Question").getByRole("link", { name: "Reply" }).click();
  await threads.reply("Answer");
  const reply = threads.inThread("Answer");
  await reply.getByRole("button", { name: "Delete" }).focus();
  await ana.page.keyboard.press("Enter");
  await expect(ana.button("Keep message")).toBeFocused();
  await ana.page.keyboard.press("Escape");
  await expect(ana.button("Keep message")).toHaveCount(0);
  await expect(threads.panel).toBeVisible();
});

test("a screen reader hears when someone else changes the ticket", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await bo.page.goto(ana.page.url());
  const fieldOf = (person: typeof ana, name: string) =>
    main(person).getByLabel(name, { exact: true });
  const status = fieldOf(bo, "Status");
  await status.focus();
  const heard = (text: string) =>
    main(bo).getByRole("status").getByText(text, { exact: true });

  await fieldOf(ana, "Status").selectOption("In review");
  await expect(heard("Status is now In review")).toHaveCount(1);
  await expect(status).toBeFocused();
  await expect(main(ana)).not.toContainText("Status is now");

  // Bo's own choice says itself. The same change by Ana is news again.
  await status.selectOption("Todo");
  await expect(fieldOf(ana, "Status")).toHaveValue("todo");
  await expect(main(bo)).not.toContainText("Status is now");
  await fieldOf(ana, "Status").selectOption("In review");
  await expect(heard("Status is now In review")).toHaveCount(1);
  await fieldOf(ana, "Assignee").selectOption("Bo");
  await expect(heard("Assignee is now Bo")).toHaveCount(1);
});

test("sending a message and adding a reaction each give one quiet confirmation", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const log = ana.page.getByRole("log", { name: "Your actions" });
  await ana.say("Lunch?");
  await ana.hasSentAll();
  await expect(log.locator("p")).toHaveText(["Message sent."]);
  const row = ana.message("Lunch?");
  await row.hover();
  await row.getByRole("button", { name: "React" }).click();
  await row.getByRole("button", { name: "👍", exact: true }).click();
  await expect(log.locator("p")).toHaveText([
    "Message sent.",
    "Reaction added.",
  ]);
  await row.getByRole("button", { name: "👍 You" }).click();
  await expect(row.getByRole("button", { name: "👍 You" })).toHaveCount(0);
  await expect(log.locator("p")).toHaveText([
    "Message sent.",
    "Reaction added.",
  ]);
});
