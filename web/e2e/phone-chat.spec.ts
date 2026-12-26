import { expect, type Locator } from "@playwright/test";
import { choose } from "./choosing";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import { moreOf } from "./more";
import { threadsOf } from "./thread";

const phone = { width: 360, height: 640 };

async function target(control: Locator) {
  // A trial tap also checks that nothing covers the point a finger would hit.
  await control.tap({ trial: true });
  await expect(control).toBeInViewport({ ratio: 1 });
  const box = await control.boundingBox();
  expect(box?.width, control.toString()).toBeGreaterThanOrEqual(44);
  expect(box?.height, control.toString()).toBeGreaterThanOrEqual(44);
}

async function tap(control: Locator) {
  await target(control);
  await control.tap();
}

test("from a channel notification to a direct message on a phone", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const { page, button } = bo;
  await page.setViewportSize(phone);
  const link = (name: string | RegExp) => page.getByRole("link", { name });

  async function fits(step: string) {
    const overflow = await page.evaluate(() => {
      const root = document.documentElement;
      const before = root.style.fontSize;
      const surfaces = document.querySelectorAll(
        "main, .channel > header, .w-panel-body, .w-panel-head, .w-picture-view[open], .w-phone-menu-open .menu-scroll",
      );
      const measure = () =>
        [root, ...surfaces].map((el) => el.scrollWidth - el.clientWidth);
      const normal = measure();
      root.style.fontSize = "200%";
      const large = measure();
      root.style.fontSize = before;
      return Math.max(...normal, ...large);
    });
    expect(overflow, step).toBe(0);
  }

  // Bo has another channel with a picture, and wants every message in general.
  const general = page.url();
  const workspace = general.split("/")[4];
  const name = "shop".repeat(15);
  const shop = await bo.ask("POST", `/workspaces/${workspace}/channels`, {
    name,
  });
  await page.goto(`/w/${workspace}/c/${shop.id}`);
  const buffer = await page.screenshot({
    clip: { x: 0, y: 0, width: 160, height: 90 },
  });
  await choose(bo, [{ name: "map.png", mimeType: "image/png", buffer }]);
  await expect(page.getByText("map.png is ready to send.")).toBeAttached();
  await page.getByLabel(`Message #${name}`).fill("Pickup entrance");
  await button("Send").tap();
  await bo.hasSentAll();
  await page.goto(general);
  await tap(page.getByText("Channel settings"));
  const notifications = page.getByLabel("Notifications");
  await target(notifications);
  // The open settings are whole, and not cut off by the header's own height.
  await expect(page.getByText("Only you see this choice.")).toBeInViewport({
    ratio: 1,
  });
  await notifications.selectOption("All messages");
  await expect(page.getByText("Saved.")).toBeVisible();
  await openMenu(page);
  await tap(link(/^Inbox/));
  await expect(bo.heading("Inbox")).toBeVisible();
  await ana.say("Where do we meet?");
  await ana.hasSentAll();
  const notice = link("Open channel from Ana");
  await expect(notice).toBeVisible();
  await fits("notification");
  await tap(notice);
  const row = bo.message("Where do we meet?");
  await expect(row).toBeInViewport();
  await fits("message");
  await tap(moreOf(row));
  await tap(row.getByRole("link", { name: "Reply" }));
  const thread = threadsOf(bo);
  await expect(thread.panel).toContainText("Where do we meet?");
  await thread.standsStill();
  await fits("thread");
  await tap(thread.box);
  await page.setViewportSize({ ...phone, height: 360 });
  await thread.box.fill("At the door");
  await fits("typing a reply");
  await tap(button("Send"));
  await page.setViewportSize(phone);
  await expect(thread.inThread("At the door")).toBeVisible();
  await bo.hasSentAll();
  await page.reload();
  await expect(thread.inThread("At the door")).toBeVisible();
  await page.goBack();
  await expect(row).toContainText("1 reply");
  await fits("back in general");

  await openMenu(page);
  await fits("channel menu");
  await tap(link(/^# shop/));
  await expect(bo.heading(`# ${name}`)).toBeVisible();
  const word = "abcdefgh".repeat(18);
  const code = `\`\`\`\n${word}\n\`\`\``;
  const table = `| A | B |\n| --- | --- |\n| ${word} | B |`;
  await bo.saveAll([[word, code, table].join("\n\n")]);
  await expect(page.locator(".channel pre")).toContainText(word);
  await fits("long text, code and table");
  await openMenu(page);
  const search = page.getByRole("searchbox", { name: "Search" });
  await tap(search);
  await page.setViewportSize({ ...phone, height: 360 });
  await search.fill("pickup");
  await fits("typing a search");
  await search.press("Enter");
  await page.setViewportSize(phone);
  const result = link(/^Open message/);
  await expect(result).toBeVisible();
  await fits("search results");
  await tap(result);
  const panel = page.getByRole("complementary", { name: "Thread in #shop" });
  await expect(panel).toContainText("Pickup entrance");
  await panel.evaluate((el) =>
    Promise.all(el.getAnimations().map((animation) => animation.finished)),
  );
  await fits("search hit");
  await page.goBack();
  await expect(result).toBeInViewport();
  await page.reload();
  await expect(page.getByRole("searchbox", { name: "Words" })).toHaveValue(
    "pickup",
  );
  await expect(result).toBeInViewport();
  await fits("back at results");
  await tap(result);
  await tap(panel.getByRole("link", { name: "map.png" }));
  const picture = page.getByRole("dialog", { name: "map.png" });
  await expect(picture.getByRole("img")).toBeVisible();
  await fits("picture");
  await tap(picture.getByRole("button", { name: "Close" }));
  await expect(picture).toBeHidden();
  await fits("back in thread");
  await tap(panel.getByRole("button", { name: "Close" }));
  await tap(link("Show people"));
  const add = page.getByLabel("Add someone from the workspace");
  await target(add);
  await fits("people");
  await add.selectOption("Ana");
  await tap(button("Add person"));
  await expect(page.getByText("You added Ana.")).toBeVisible();
  await fits("new member");
  await tap(button("Message Ana"));
  await expect(bo.heading("Ana")).toBeVisible();
  const direct = page.getByRole("textbox", { name: "Message Ana" });
  await tap(direct);
  await direct.fill("Meet you there");
  await fits("direct message");
  await tap(button("Send"));
  await bo.hasSentAll();
  await page.goBack();
  await expect(button("Message Ana")).toBeVisible();
  await page.goBack();
  await expect(bo.heading(`# ${name}`)).toBeVisible();
});
