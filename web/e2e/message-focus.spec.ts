import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { threadsOf } from "./thread";

test("retry and discard return to the box where Ana wrote", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  await ana.say("Lunch?");
  await ana.hasSentAll();
  await ana.page.route(/\/(messages|replies)$/, (route) =>
    route.request().method() === "POST" ? route.abort() : route.continue(),
  );
  const thread = threadsOf(ana);
  for (const box of [ana.writeBox, thread.box]) {
    if (box === thread.box) await thread.open("Lunch?");
    await box.fill("At noon");
    await box.press("Enter");
    for (const name of ["Try again", "Discard"]) {
      await ana.button(name).press("Enter");
      if (name === "Discard") {
        await expect(ana.button("Keep message")).toBeFocused();
        await ana.button("Keep message").press("Escape");
        await expect(ana.button("Discard")).toBeFocused();
        await ana.button("Discard").press("Enter");
        await ana.button("Discard message").press("Enter");
      }
      await expect(box).toBeFocused();
    }
  }
});

test("Bo can write as soon as he joins", { tag: "@webkit" }, async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.page.getByRole("link", { name: "All channels" }).first().click();
  await ana.button("Create channel").click();
  await ana.page.getByLabel("Name").fill("plans");
  await ana.button("Create channel").click();
  await expect(ana.heading("# plans")).toBeVisible();
  await bo.page.goto(ana.page.url());
  await bo.button("Join channel").press("Enter");
  await expect(
    bo.page.getByRole("textbox", { name: "Message #plans" }),
  ).toBeFocused();
});

test("the first earlier message or reply takes the button's place", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const thread = threadsOf(ana);
  for (const kind of ["messages", "replies"]) {
    if (kind === "replies") await thread.open("messages 0");
    await ana.saveAll(Array.from({ length: 55 }, (_, i) => `${kind} ${i}`));
    await ana.page.reload();
    const earlier = ana.button(`Show earlier ${kind}`);
    await earlier.press("Enter");
    await expect(earlier).toHaveCount(0);
    const first =
      kind === "messages"
        ? thread.channel.getByRole("listitem").filter({ hasText: "Bo joined" })
        : thread.inThread("replies 0");
    await expect(first).toBeFocused();
  }
});

test("the only message leaves the keyboard at the writer or the read-only list", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.page.getByRole("link", { name: "All channels" }).first().click();
  await ana.button("Create channel").click();
  await ana.page.getByLabel("Name").fill("plans");
  await ana.button("Create channel").click();
  const writer = ana.page.getByRole("textbox", { name: "Message #plans" });
  await writer.fill("Lunch?");
  await writer.press("Enter");
  const row = ana.message("Lunch?");
  await row.getByRole("button", { name: "React" }).press("Enter");
  await row.getByRole("button", { name: "👍", exact: true }).press("Enter");
  await bo.page.goto(ana.page.url());
  const reading = bo.message("Lunch?");
  const reaction = reading.getByRole("button", { name: "👍 Ana" });
  await reaction.focus();
  await row.getByRole("button", { name: "👍 You" }).press("Enter");
  await expect(reading).toBeFocused();

  await row.getByRole("button", { name: "Delete", exact: true }).press("Enter");
  await ana.button("Delete message").press("Enter");
  await expect(writer).toBeFocused();
  await expect(bo.page.locator(".channel .messages")).toBeFocused();
});

test("after leaving or archiving a channel, the keyboard is on its name", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page, button } = ana;
  for (const [name, action] of [
    ["plans", "Leave channel"],
    ["ideas", "Archive channel"],
  ] as const) {
    await page.getByRole("link", { name: "All channels" }).first().click();
    await button("Create channel").click();
    await page.getByLabel("Name").fill(name);
    await button("Create channel").click();
    await page.getByText("Channel settings").click();
    await button(action).press("Enter");
    if (action === "Archive channel") {
      await expect(button("Keep channel open")).toBeFocused();
      await button(action).press("Enter");
    }
    await expect(
      page.getByRole("heading", { name: `# ${name}` }),
    ).toBeFocused();
  }
});
