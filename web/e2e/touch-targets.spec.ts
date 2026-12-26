import { expect, type Locator } from "@playwright/test";
import { choose, text } from "./choosing";
import { startTeam, test } from "./journey";
import { leaveOut } from "./keys";
import { openMenu } from "./menu";
import { openMore } from "./more";
import { refuse } from "./refusal";
import { startProject, title } from "./ticketing";

const screen = { width: 375, height: 812 };

async function target(control: Locator) {
  await expect(control).toBeVisible();
  const { height, width, bottom } = await control.evaluate((node) => {
    const { height, width, bottom } = node.getBoundingClientRect();
    return { height, width, bottom };
  });
  expect(height, control.toString()).toBeGreaterThanOrEqual(44);
  expect(width, control.toString()).toBeGreaterThanOrEqual(44);
  return bottom;
}

test("a finger can reach both answers, files, channels and inbox actions", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const { page, button } = bo;
  await page.setViewportSize(screen);
  const clip = await target(button("Add files"));
  expect(await target(button("Send"))).toBe(clip);
  expect((await bo.writeBox.boundingBox())?.x).toBeGreaterThanOrEqual(44);

  await bo.say("Lunch?");
  await bo.hasSentAll();
  await openMore(bo.message("Lunch?"));
  await button("Delete").tap();
  await target(button("Delete message"));
  await target(button("Keep message"));
  await button("Keep message").tap();

  await page.route("**/api/v1/workspaces/*/files", refuse);
  await choose(bo, [text("a.txt")]);
  await target(button("Try again with a.txt"));

  await ana.say("<@channel> At noon");
  await ana.hasSentAll();
  await openMenu(page);
  const channels = page.getByRole("navigation", { name: "Channels" });
  await target(channels.getByRole("link", { name: /^# general/ }));
  await page.getByRole("link", { name: /^Inbox/ }).tap();
  const item = page.getByRole("listitem").filter({ hasText: "At noon" });
  const link = await target(item.getByRole("link", { name: /^Open message/ }));
  expect(await target(item.getByRole("button", { name: "Mark as done" }))).toBe(
    link,
  );
});

test("the new invite link and Copy link fit side by side for a finger", {
  tag: "@webkit",
}, async ({ open }) => {
  leaveOut("firefox", "Playwright can't make this window");
  const ana = await open("Ana", { phone: true });
  await ana.page.setViewportSize(screen);
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await openMenu(ana.page);
  await ana.page.getByRole("link", { name: "Members" }).tap();
  await ana.button("Create invite link").tap();
  const link = await target(ana.page.getByLabel("New invite link"));
  expect(await target(ana.button("Copy link"))).toBe(link);
});

test("a finger can remove a ticket label", { tag: "@webkit-first" }, async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await startProject(ana);
  await title(ana).fill("Login fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Login fails")).toBeVisible();
  await bo.page.setViewportSize(screen);
  await bo.page.goto(ana.page.url());
  await bo.button("New label").tap();
  await bo.page.getByLabel("Name of the new label").fill("Bug");
  await bo.button("Purple").tap();
  await bo.button("Add label").tap();
  await target(bo.button("Remove the label Bug"));
});
