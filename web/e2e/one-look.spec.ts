import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";

test("one button opens a form, and closing it keeps what was typed", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  for (const [place, button, label] of [
    ["All channels", "Create channel", "Name"],
    ["All projects", "Create project", "Name"],
    ["All direct messages", "New message", "Write to"],
  ] as const) {
    await page.getByRole("link", { name: place }).click();
    const field = page.getByRole("main").getByLabel(label);
    await expect(ana.button(button)).toBeVisible();
    await expect(field).toHaveCount(0);
    await ana.button(button).click();
    await expect(field).toBeFocused();
    await field.fill("half");
    await ana.button("Cancel").click();
    await expect(field).toBeHidden();
    await expect(ana.button(button)).toBeFocused();
    await ana.button(button).click();
    await expect(field).toHaveValue("half");
  }

  // Nobody has written to anyone yet, and the plus in the menu opens the form at once.
  await expect(ana.heading("No conversations yet")).toBeVisible();
  await ana.button("Cancel").click();
  await page.getByRole("link", { name: "New message" }).click();
  await expect(page.getByLabel("Write to")).toBeFocused();
});

test("on a phone the bar names every page", async ({ open }) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  await page.setViewportSize({ width: 360, height: 740 });
  const bar = page.locator(".w-phone-bar");
  await expect(bar).toContainText("general");
  const workspace = page.url().replace(/\/c\/.*$/, "");
  for (const [address, name] of [
    ["search", "Search"],
    ["notifications", "Notifications"],
    ["nowhere", "Page not found"],
    ["members", "Members"],
  ]) {
    await page.goto(`${workspace}/${address}`);
    await expect(bar).toContainText(name ?? "");
  }
});

test("a thread's buttons stand in its head, and the channel's top is one line", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.setViewportSize({ width: 1440, height: 900 });
  const middle = async (what: ReturnType<typeof ana.button>) => {
    const box = await what.boundingBox();
    return Math.round((box?.y ?? 0) + (box?.height ?? 0) / 2);
  };
  const top = await middle(ana.heading("# general"));
  const people = await middle(page.getByRole("link", { name: "Show people" }));
  const settings = await middle(page.getByText("Channel settings"));
  expect(Math.abs(people - top)).toBeLessThan(6);
  expect(Math.abs(settings - top)).toBeLessThan(6);

  await ana.say("Lunch?");
  await ana.message("Lunch?").hover();
  await ana.message("Lunch?").getByRole("link", { name: "Reply" }).click();
  const head = page.locator(".thread > .w-panel-head");
  await expect(
    head.getByRole("button", { name: "Follow thread" }),
  ).toBeVisible();
  await head.getByRole("button", { name: "Follow thread" }).click();
  await expect(
    head.getByRole("button", { name: "Stop following" }),
  ).toBeVisible();
});

test("invite links are on Members, and the settings lead there", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await openMenu(page);
  await page.getByRole("link", { name: "Workspace settings" }).click();
  await expect(ana.heading("Workspace settings")).toBeVisible();
  await expect(ana.button("Create invite link")).toHaveCount(0);
  await page.getByRole("main").getByRole("link", { name: "Members" }).click();
  await expect(ana.heading("Members")).toBeVisible();
  await expect(ana.button("Create invite link")).toBeVisible();
});
