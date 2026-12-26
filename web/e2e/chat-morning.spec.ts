import { expect, type Locator } from "@playwright/test";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";

test("a morning in chat with only the keyboard", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const { page, button } = ana;
  const { keyboard } = page;
  const workspace = `/workspaces/${page.url().split("/w/")[1]?.split("/")[0]}`;
  const invite = await ana.ask("POST", `${workspace}/invitations`);
  const cy = await open("Cy");
  await cy.createAccount({ invitation: invite.code });
  const plans = await ana.ask("POST", `${workspace}/channels`, {
    name: "plans",
    private: false,
  });
  const channel = `${workspace}/channels/${plans.id}`;
  await bo.ask("PUT", `${channel}/membership`);
  const first = await bo.ask("POST", `${channel}/messages`, {
    id: crypto.randomUUID(),
    text: "Lunch?",
  });

  const tab = tabKey(page);
  const back = `Shift+${tab}`;
  const enter = () => keyboard.press("Enter");
  async function reach(target: Locator, key = tab) {
    await expect(target).toBeVisible();
    for (let i = 0; i < 50; i++) {
      if (await target.evaluate((it) => it === document.activeElement)) return;
      await keyboard.press(key);
    }
    throw new Error(`${key} never reaches ${target}`);
  }

  const menu = page.getByRole("navigation", { name: "Channels" });
  const link = menu.getByRole("link", { name: /^# plans/ });
  await expect(link).toHaveAccessibleName("# plans New");
  await reach(ana.writeBox);
  await keyboard.press("Alt+Shift+ArrowDown");
  const writer = page.getByRole("textbox", { name: "Message #plans" });
  await expect(writer).toBeFocused();
  const line = page.locator(".channel .new-line");
  await reach(line, back);
  await expect(line.getByRole("separator")).toHaveAccessibleName(
    "New messages",
  );
  const question = ana.message("Lunch?");
  const questionTop = () =>
    question.evaluate((row) => row.getBoundingClientRect().top);
  const start = await questionTop();
  await bo.ask("POST", `${channel}/messages`, {
    id: crypto.randomUUID(),
    text: "Any ideas?",
  });
  const logs = page.getByRole("log", { name: "Just arrived" });
  await expect(logs.locator("p")).toHaveText(["Bo: Any ideas?"]);
  await expect(line).toBeFocused();
  expect(Math.abs((await questionTop()) - start)).toBeLessThan(2);
  const reply = question.getByRole("link", { name: "Reply", exact: true });
  await keyboard.press(tab);
  await expect(reply).toBeFocused();
  await expect(question.getByRole("toolbar")).toHaveAccessibleName(
    "Bo's message",
  );
  await enter();

  const thread = page.getByRole("complementary", { name: "Thread in #plans" });
  const box = thread.getByRole("textbox", { name: "Reply" });
  await expect(box).toBeFocused();
  await keyboard.type("Thanks @bo");
  await expect(thread.getByRole("option")).toHaveText(/Bo/);
  await keyboard.press(tab);
  await expect(box).toHaveValue("Thanks @Bo ");
  await expect(thread.getByText("This tells Bo.")).toBeVisible();
  await keyboard.type("🎉");
  await enter();
  await expect(box).toBeFocused();
  const actions = page.getByRole("log", { name: "Your actions" });
  await expect(actions.locator("p")).toHaveText(["Message sent."]);
  const answer = thread.locator(".message").filter({ hasText: "Thanks" });
  const edit = answer.getByRole("button", { name: "Edit", exact: true });
  await reach(answer.getByRole("button", { name: "React" }), back);
  await reach(edit, "ArrowRight");

  // Bo writes enough to push the answer off the screen if the thread follows.
  const top = () => answer.evaluate((row) => row.getBoundingClientRect().top);
  const before = await top();
  const news = `See you there${"\nMore".repeat(40)}`;
  await bo.ask("POST", `${channel}/messages/${first.id}/replies`, {
    id: crypto.randomUUID(),
    text: news,
  });
  await expect(
    logs.locator("p").filter({ hasText: "See you there" }),
  ).toHaveText(["Bo: See you there More More More More More…"]);
  await expect(edit).toBeFocused();
  expect(Math.abs((await top()) - before)).toBeLessThan(2);

  await enter();
  await expect(thread.getByLabel("Edit message")).toBeFocused();
  await keyboard.type(" at noon");
  await enter();
  await expect(edit).toBeFocused();
  await expect(answer).toContainText("🎉 at noon");
  await keyboard.press("End");
  await expect(
    answer.getByRole("button", { name: "Delete", exact: true }),
  ).toBeFocused();
  await enter();
  await expect(button("Keep message")).toBeFocused();
  await reach(button("Delete message"), back);
  await enter();
  await expect(answer).toHaveCount(0);
  await expect(
    thread.locator(".message").filter({ hasText: "See you there" }),
  ).toBeFocused();
  await keyboard.press("Escape");
  await expect(reply).toBeFocused();

  await keyboard.press("ArrowRight");
  const react = question.getByRole("button", { name: "React" });
  await expect(react).toBeFocused();
  await enter();
  await expect(button("👍")).toBeFocused();
  await enter();
  await expect(react).toBeFocused();
  await expect(actions.getByText("Reaction added.")).toHaveCount(1);
  await expect(button("👍 You")).toHaveAttribute("aria-pressed", "true");

  await reach(button("Add files"));
  const chooser = page.waitForEvent("filechooser");
  await enter();
  // Only the operating system's file chooser is outside the page.
  await (await chooser).setFiles({
    name: "plan.png",
    mimeType: "image/png",
    buffer: await page.screenshot(),
  });
  await expect(writer).toBeFocused();
  await expect(
    page.getByRole("status").filter({ hasText: "plan.png" }),
  ).toHaveText("plan.png is ready to send.");
  await enter();
  await expect(writer).toBeFocused();
  await ana.hasSentAll();
  const picture = page.getByRole("link", { name: "plan.png" });
  await reach(picture, back);
  await enter();
  const dialog = page.getByRole("dialog", { name: "plan.png" });
  await expect(dialog.getByRole("button", { name: "Close" })).toBeFocused();
  await keyboard.press("Escape");
  await expect(picture).toBeFocused();

  await reach(
    page.getByRole("link", { name: "New message", exact: true }),
    back,
  );
  await enter();
  const field = page.getByRole("combobox", { name: "Write to" });
  for (const name of ["Bo", "Cy"]) {
    await expect(field).toBeFocused();
    await keyboard.type(name);
    await enter();
    await expect(button(`Remove ${name}`)).toBeVisible();
  }
  await reach(button("Start conversation"));
  await enter();
  await expect(
    page.getByRole("textbox", { name: "Message Bo, Cy" }),
  ).toBeFocused();

  await reach(link, back);
  await enter();
  await reach(page.getByText("Channel settings", { exact: true }));
  await enter();
  const notifications = page.getByLabel("Notifications", { exact: true });
  await reach(notifications);
  await keyboard.type("mu");
  await expect(link).toHaveAccessibleName(/Muted/);
  await expect(notifications).toHaveValue("muted");
  await expect(notifications).toBeFocused();
  await reach(button("Leave channel"));
  await enter();
  await expect(ana.heading("# plans")).toBeFocused();
  await expect(button("Join channel")).toBeVisible();
});

test("after a click on a reaction, the channel still follows new messages", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await bo.saveAll([...Array.from({ length: 30 }, (_, i) => `${i}`), "Lunch?"]);
  const lunch = ana.message("Lunch?");
  await expect(lunch).toBeInViewport();
  await lunch.hover();
  await lunch.getByRole("button", { name: "React" }).click();
  await ana.button("👍").click();
  await expect(ana.button("👍 You")).toBeVisible();
  await bo.saveAll(["See you there", "At noon", "The end"]);
  await expect(ana.message("The end")).toBeInViewport({ ratio: 0.9 });
});

test("while someone changes a message, the channel still follows new messages", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await bo.saveAll(Array.from({ length: 30 }, (_, i) => `${i}`));
  await ana.say("Lunch?");
  const lunch = ana.message("Lunch?");
  await lunch.hover();
  await lunch.getByRole("button", { name: "Edit", exact: true }).click();
  await expect(ana.page.getByLabel("Edit message")).toBeFocused();
  await bo.saveAll(["See you there", "At noon", "The end"]);
  await expect(ana.message("The end")).toBeInViewport({ ratio: 0.9 });
});
