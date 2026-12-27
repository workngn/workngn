import { expect, type Locator } from "@playwright/test";
import { fits, main } from "./agentPages";
import { choose } from "./choosing";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";
import { openMenu } from "./menu";
import { moreOf } from "./more";
import { threadsOf } from "./thread";
import { description, startProject, title } from "./ticketing";
import { checkLayout } from "./writeLayout";

// Check the scroll box too. The page can fit while a button inside it is out of reach.
async function fitsInside(area: Locator) {
  await expect(area).toBeVisible();
  await expect
    .poll(() => area.evaluate((box) => box.scrollWidth - box.clientWidth))
    .toBe(0);
}

async function uncovered(control: Locator) {
  await expect(control).toBeInViewport({ ratio: 1 });
  await expect
    .poll(() =>
      control.evaluate((node) => {
        const { left, top, width, height } = node.getBoundingClientRect();
        const x = left + width / 2;
        const hit = document.elementFromPoint(x, top + height / 2);
        return node.contains(hit);
      }),
    )
    .toBe(true);
}

async function send(box: Locator, text: string, stacked: boolean) {
  await box.fill(text);
  await checkLayout(box, stacked);
  const form = box.locator("xpath=ancestor::form");
  await fitsInside(form);
  const button = form.getByRole("button", { name: "Send", exact: true });
  await uncovered(button);
  await button.press("Enter");
}

for (const width of [360, 240, 180]) {
  const size = { width, height: Math.round((width * 480) / 360) };
  const stacked = width < 360;
  const label = `${width}px @webkit`;

  test(`Send and reply at ${label}`, async ({ open }) => {
    const { ana } = await startTeam(open);
    const { page, writeBox } = ana;
    await page.setViewportSize(size);
    const thread = threadsOf(ana);
    await send(writeBox, "Which bank?", stacked);
    const row = thread.inChannel("Which bank?");
    const words = row.getByText("Which bank?", { exact: true });
    await expect(moreOf(row)).toBeAttached(); // it's saved, so the row stays the same one
    await words.scrollIntoViewIfNeeded();
    await uncovered(words);
    if (stacked) {
      const body = await words.boundingBox();
      const line = await row.boundingBox();
      expect(body?.width).toBe(line?.width);
    }
    await moreOf(row).click();
    await fitsInside(row);
    await row.getByRole("link", { name: "Reply" }).click();
    await expect(thread.box).toBeVisible();
    await thread.standsStill();
    await send(thread.box, "Any bank", stacked);
    await expect(thread.inThread("Any bank")).toBeVisible();
    await fitsInside(thread.body);
    const close = thread.panel.getByRole("button", { name: "Close" });
    await close.scrollIntoViewIfNeeded();
    await uncovered(close);
    await close.click();
    await expect(thread.panel).toBeHidden();
    await expect(writeBox).toBeVisible();
    await fits(ana);
    await page.setViewportSize({ width: 1280, height: 900 });
    await checkLayout(writeBox, false);
    await expect(page.locator(".sidebar")).toBeVisible();
    await fits(ana);
  });

  test(`Scroll a picture dialog at ${label}`, async ({ open }) => {
    const { ana } = await startTeam(open);
    const { page } = ana;
    await page.setViewportSize(size);
    const buffer = await page.screenshot();
    await choose(
      ana,
      ["first.png", "second.png"].map((name) => ({
        name,
        mimeType: "image/png",
        buffer,
      })),
    );
    await expect(page.getByText("2 files are ready to send.")).toBeAttached();
    await ana.button("Send").click();
    const first = page
      .locator(".messages")
      .getByRole("link", { name: "first.png" });
    await expect(first).toBeVisible();
    await fits(ana);
    await first.click();
    const dialog = page.getByRole("dialog", { name: "first.png" });
    await fitsInside(dialog);
    const next = dialog.getByRole("button", { name: "Next" });
    await dialog.getByRole("button", { name: "Close" }).focus();
    await page.keyboard.press(tabKey(page));
    await page.keyboard.press(tabKey(page));
    await expect(next).toBeFocused();
    await uncovered(next);
    if (stacked) {
      const top = await dialog.evaluate((box) => box.scrollTop);
      expect(top).toBeGreaterThan(0);
    }
    await next.press("Enter");
    const second = page.getByRole("dialog", { name: "second.png" });
    await expect(second).toBeVisible();
    await second.getByRole("button", { name: "Close" }).click();
    await expect(second).toBeHidden();
  });

  test(`Open a ticket from the menu at ${label}`, async ({ open }) => {
    const { ana } = await startTeam(open);
    const { page } = ana;
    await startProject(ana);
    await title(ana).fill("Paying fails");
    await description(ana).fill(["```", "card".repeat(50), "```"].join("\n"));
    await ana.button("Create ticket").click();
    await expect(ana.heading("Paying fails")).toBeVisible();
    await page.setViewportSize(size);

    async function visit(name: string | RegExp, heading: string) {
      const menu = page.getByRole("button", { name: /^Menu/ });
      await menu.scrollIntoViewIfNeeded();
      await uncovered(menu);
      await openMenu(page);
      const list = page.locator(".menu-scroll");
      await fitsInside(list);
      await list.getByRole("link", { name, exact: true }).click();
      await expect(ana.heading(heading)).toBeVisible();
      await fits(ana);
    }
    await visit("PAY Checkout", "Checkout");
    await main(ana).getByRole("link", { name: "PAY-1 Paying fails" }).click();
    await expect(ana.heading("Paying fails")).toBeVisible();
    await expect(main(ana).locator("pre").first()).toBeVisible();
    const thread = main(ana).getByRole("region", { name: /^Thread of/ });
    const reply = thread.getByRole("textbox", { name: "Reply" });
    await send(reply, "Check again", stacked);
    const answer = thread.getByText("Check again", { exact: true });
    await expect(answer).toBeVisible();
    await fitsInside(thread.locator(".w-panel-body"));
    await fits(ana);
    await visit(/^Inbox/, "Inbox");
    for (const name of [
      "My work",
      "All channels",
      "All projects",
      "Agents",
      "Skills",
    ])
      await visit(name, name);
  });
}
