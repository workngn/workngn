import { expect } from "@playwright/test";
import { link, main } from "./agentPages";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import { moreOf } from "./more";
import { description, openForm, startProject, title } from "./ticketing";

// As if somebody chose very large text in the browser's settings.
test.use({
  launchOptions: { args: ["--blink-settings=defaultFontSize=32"] },
});
test.skip(
  ({ browserName }) => browserName !== "chromium",
  "only Chromium has this setting",
);

test("names and a picture fit into a low window with large text", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page, writeBox } = ana;
  await page.setViewportSize({ width: 640, height: 360 });
  // More people than fit into the window.
  await page.route(/\/workspaces\/[^/]+\/members$/, async (route) => {
    const response = await route.fetch();
    const all = await response.json();
    const bo = all.members.find(({ name }: { name: string }) => name === "Bo");
    for (const name of ["Cem", "Dana", "Eli", "Fay", "Gus", "Hana"])
      all.members.push({
        ...bo,
        id: `${bo.id.slice(0, -4)}${name.length}${name.charCodeAt(0)}`,
        name,
      });
    await route.fulfill({ response, json: all });
  });
  await page.reload();
  await writeBox.pressSequentially("@");
  const list = page.getByRole("listbox", { name: "People to mention" });
  const names = list.getByRole("option");
  await expect(names).toHaveCount(8);
  await expect(names.first()).toBeInViewport({ ratio: 1 });
  // A click arrives only if nothing lies over the name, such as the head of the channel.
  await names.first().click({ trial: true });
  await writeBox.press("ArrowUp"); // from the first to the last
  await expect(names.last()).toHaveAttribute("aria-selected", "true");
  await expect(names.last()).toBeInViewport({ ratio: 0.9 });
  await writeBox.press("Escape");
  await writeBox.fill("");

  const buffer = await page.screenshot();
  const chooser = page.waitForEvent("filechooser");
  await ana.button("Add files").click();
  await (await chooser).setFiles(
    ["first.png", "second.png"].map((name) => ({
      name,
      mimeType: "image/png",
      buffer,
    })),
  );
  await expect(page.getByText("2 files are ready to send.")).toBeAttached();
  await writeBox.press("Enter");
  const first = page
    .locator(".messages")
    .getByRole("link", { name: "first.png" });
  await first.focus();
  await page.keyboard.press("Enter");
  const view = page.getByRole("dialog", { name: "first.png" });
  const picture = view.getByRole("img");
  await expect(picture).toBeVisible();
  expect((await picture.boundingBox())?.height).toBeGreaterThan(150);
  await view.getByRole("button", { name: "Next" }).click();
  await expect(page.getByRole("dialog", { name: "second.png" })).toBeVisible();
});

test("messages and replies stay readable in a low window with large text", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.setViewportSize({ width: 640, height: 360 });
  await ana.sayAll(["First", "Second", "Third"]);

  async function read(area: string, text: string) {
    // The row is drawn anew once the server has the message, and scrolling to the old one does nothing.
    await ana.hasSentAll();
    const words = page.locator(area).getByText(text, { exact: true });
    await words.evaluate((node) => node.scrollIntoView({ block: "center" }));
    await expect(page.locator(`${area} header`).first()).not.toBeInViewport();
    await expect(words).toBeInViewport({ ratio: 1 });
    await words.click({ trial: true });
  }

  await read(".channel", "Third");
  const message = ana.message("Third");
  await moreOf(message).click();
  await message.getByRole("link", { name: "Reply" }).click();
  // A thread goes to its place once its messages are there, also away from the box.
  await expect(
    page.locator(".thread").getByText("Third", { exact: true }),
  ).toBeInViewport();
  const reply = page.getByRole("textbox", { name: "Reply" });
  await reply.fill("Answer");
  await expect(reply).toBeInViewport({ ratio: 1 });
  await reply.press("Enter");
  await read(".thread", "Answer");
});

test("long lines wrap, and a notice scrolls away with large text", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const code = "npm install --save-dev --save-exact typescript vitest";
  await page.setViewportSize({ width: 2400, height: 1200 }); // with the menu beside the page
  await startProject(ana);
  await openForm(ana);
  await title(ana).fill("Install the tools");
  await description(ana).fill(`\`\`\`\n${code}\n\`\`\``);
  await ana.button("Create ticket").click();
  await expect(ana.heading("Install the tools")).toBeVisible();
  await page.setViewportSize({ width: 640, height: 360 });
  const block = main(ana).locator("pre", { hasText: code }).first();
  const cutOff = () =>
    block.evaluate((box) => box.scrollWidth - box.clientWidth);
  await expect(block).toBeVisible();
  await expect.poll(cutOff, "in a ticket").toBe(0);

  // The name of the ticket's thread and the box to write in leave room for the messages.
  const thread = main(ana).getByRole("region", { name: /^Thread of/ });
  const reply = thread.getByRole("textbox", { name: "Reply" });
  for (const text of ["First", "Second", "Third"]) {
    await reply.fill(text);
    await reply.press("Enter");
    await expect(thread.getByText(text, { exact: true })).toBeVisible();
  }
  await ana.hasSentAll();
  const second = thread.getByText("Second", { exact: true });
  await second.evaluate((node) => node.scrollIntoView({ block: "center" }));
  await second.click({ trial: true });
  const room = await thread
    .locator(".w-panel-body")
    .evaluate((box) => box.clientHeight);
  expect(room).toBeGreaterThan(300);
  await reply.scrollIntoViewIfNeeded();
  await expect(reply).toBeInViewport({ ratio: 1 });

  await openMenu(page);
  await link(ana, "Skills").click();
  await link(ana, "Write a skill").click();
  await page.getByLabel("Name").fill("install");
  await page.getByLabel("When to use it").fill("Always.");
  await page.getByLabel("Instructions").fill("Install the tools.");
  await ana.button("Add a file").click();
  await page.getByLabel("File name").fill("install.sh");
  await page.getByLabel("Text").fill(code);
  await ana.button("Save skill").click();
  await main(ana).getByText("install.sh").click();
  await expect(block).toBeVisible();
  await expect.poll(cutOff, "in a skill").toBe(0);

  await page.route("**/ai/notice", (route) =>
    route.fulfill({
      json: { show: true, month: "2026-12", used: 4e9, limit: 5e9 },
    }),
  );
  await openMenu(page);
  await link(ana, "# general").click();
  for (const text of ["One", "Two", "Three"]) await ana.say(text);
  await ana.say(`\`\`\`\n${code}\n\`\`\``);
  await expect(block).toBeVisible();
  await expect.poll(cutOff, "in a message").toBe(0);
  await page.reload();
  // A channel opens at its newest message. The notice stays above it, at the top of the page.
  await expect(block).toBeInViewport();
  const notice = page.getByText("AI help has used about");
  await expect(notice).toBeAttached();
  await expect(notice).not.toBeInViewport();
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect(notice).toBeInViewport();
});
