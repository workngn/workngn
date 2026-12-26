import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { threadsOf } from "./thread";
import { startProject, title } from "./ticketing";

async function leave(person: Person) {
  await person.page.getByRole("link", { name: "Members" }).click();
  await person.button("Leave workspace").click();
  await expect(person.button("Stay in Acme")).toBeFocused();
  await person.button("Leave workspace").click();
}

test("a new name reaches an open thread and the list after @", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await bo.say("Lunch today?");
  await ana.sees("Lunch today?");
  const thread = threadsOf(ana);
  await thread.open("Lunch today?");
  const row = thread.inThread("Lunch today?");
  await expect(row).toContainText("Bo");
  await thread.box.pressSequentially("Hi @b");
  const list = thread.panel.getByRole("listbox", { name: "People to mention" });
  await expect(list).toContainText("Bo");
  await bo.ask("PUT", "/me/name", { name: "Beau" });
  await expect(row).toContainText("Beau");
  await expect(list).toContainText("Beau");
  await expect(thread.box).toHaveValue("Hi @b");
  await thread.box.press("Enter");
  await expect(thread.box).toHaveValue("Hi @Beau ");
  await ana.page.reload();
  await expect(row).toContainText("Beau");
});

test("old mentions, reactions and search results follow the writer", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.writeBox.pressSequentially("Hello @b");
  await ana.page.getByRole("option", { name: "Bo" }).click();
  await ana.writeBox.press("Enter");
  const mention = ana.page.locator(".messages .w-mention");
  await expect(mention).toHaveText("@Bo");
  await bo.say("Ready now");
  const message = bo.message("Ready now");
  await message.hover();
  await message.getByRole("button", { name: "React" }).click();
  await bo.button("👍").click();
  const reaction = ana
    .message("Ready now")
    .getByRole("button", { name: /^👍/ });
  await expect(reaction).toHaveAccessibleName("👍 Bo");
  await bo.ask("PUT", "/me/name", { name: "Beau" });
  await expect(mention).toHaveText("@Beau");
  await expect(reaction).toHaveAccessibleName("👍 Beau");

  const search = ana.page.getByRole("banner").getByRole("searchbox");
  await search.fill("Ready");
  await search.press("Enter");
  const results = ana.page.getByRole("list", { name: "Messages", exact: true });
  await expect(results).toContainText("Beau wrote in #general");
  await bo.ask("PUT", "/me/name", { name: "Ben" });
  await expect(results).toContainText("Ben wrote in #general");
  await ana.page.reload();
  await expect(results).toContainText("Ben wrote in #general");
});

test("a recipient changes name and leaves before the group starts", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const cy = await open("Cy");
  await cy.joinWith(await ana.createInviteLink(), "Acme");
  await ana.page.getByRole("link", { name: "All direct messages" }).click();
  await ana.button("New message").click();
  const field = ana.page.getByRole("combobox", { name: "Write to" });
  await field.fill("Bo");
  await field.press("Enter");
  await bo.ask("PUT", "/me/name", { name: "Cy" });
  const chosen = ana.page.getByRole("list", { name: "Write to: chosen" });
  await expect(chosen).toContainText("Cy");
  await expect(chosen).toContainText("joined");
  await field.fill("Cy");
  await expect(
    ana.page.getByRole("option", { name: /Cy.*joined/ }),
  ).toBeVisible();
  await field.press("Enter");
  await leave(bo);
  await expect(chosen).toContainText("Cy (left)");
  await expect(ana.button("Start conversation")).toBeDisabled();
  await ana.button("Remove Cy (left)").click();
  await ana.button("Start conversation").click();
  await expect(ana.heading("Cy")).toBeVisible();
});

test("an old ticket link marks a departure without a ticket edit", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Call back");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Bo");
  await ana.page.getByRole("link", { name: "# general" }).click();
  await ana.say("See PAY-1");
  await ana.hasSentAll();
  const who = ana.page.locator(".messages .w-ticket-link-who");
  await expect(who).toHaveAttribute("title", "Bo");
  await leave(bo);
  await expect(who).toHaveAttribute("title", "Bo (left)");
  await ana.page.reload();
  await expect(who).toHaveAttribute("title", "Bo (left)");
  const workspace = /\/w\/([^/]+)/.exec(ana.page.url())?.[1];
  const invite = await ana.ask("POST", `/workspaces/${workspace}/invitations`);
  await bo.page.goto(`/join#${invite.code}`);
  await bo.page.getByRole("button", { name: /^Join/ }).click();
  await expect(bo.heading("# general")).toBeVisible();
  await expect(who).toHaveAttribute("title", "Bo");
  await ana.page.reload();
  await expect(who).toHaveAttribute("title", "Bo");
});

test("the open @ list follows private channel membership", async ({ open }) => {
  const { ana } = await startTeam(open);
  const workspace = /\/w\/([^/]+)/.exec(ana.page.url())?.[1];
  const base = `/workspaces/${workspace}`;
  const { members } = await ana.ask("GET", `${base}/members`);
  const bo = members.find((one: { name: string }) => one.name === "Bo");
  const plans = await ana.ask("POST", `${base}/channels`, {
    name: "plans",
    private: true,
  });
  const membership = `${base}/channels/${plans.id}/members/${bo.id}`;
  await ana.page.getByRole("link", { name: /^# plans/ }).click();
  const box = ana.page.getByRole("textbox", { name: "Message #plans" });
  await box.pressSequentially("Hi @");
  const list = ana.page.getByRole("listbox", { name: "People to mention" });
  await expect(list).toContainText("channel");
  await expect(list).not.toContainText("Bo");
  await ana.ask("PUT", membership);
  await expect(list).toContainText("Bo");
  await ana.ask("DELETE", membership);
  await expect(list).not.toContainText("Bo");
  await expect(box).toHaveValue("Hi @");
  await ana.page.reload();
  await expect(box).toHaveValue("Hi @");
  await box.press("End");
  await box.press("Backspace");
  await box.press("@");
  await expect(list).toContainText("channel");
  await expect(list).not.toContainText("Bo");
});
