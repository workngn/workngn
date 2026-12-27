import { expect } from "@playwright/test";
import { numbered } from "./conversation";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import { openMore } from "./more";
import { threadsOf } from "./thread";
import { main, openProject, startProject, title } from "./ticketing";
import { afterPaint } from "./wait";

test("ticket announcements and channel panels fit on a phone", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await startProject(ana);
  const create = async (name: string) => {
    await title(ana).fill(name);
    await main(ana).getByText("More", { exact: true }).click();
    await main(ana)
      .locator(".ticket-more")
      .getByLabel("Assignee")
      .selectOption("Bo");
    await ana.button("Create ticket").click();
    await expect(ana.heading(name)).toBeVisible();
  };
  await create("Write the page about returns and exchanges");
  await openProject(ana);
  await create("ReturnsAndExchanges".repeat(3));
  const reply = ana.page.getByRole("textbox", { name: "Reply" });
  await reply.fill("Can you check this?");
  await reply.press("Enter");
  await ana.hasSentAll();

  const { page } = bo;
  const fits = async (width: number) => {
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBe(width);
  };
  await page.setViewportSize({ width: 320, height: 800 });
  await main(bo).getByRole("link", { name: "All channels" }).tap();
  await main(bo).getByRole("link", { name: "# shop" }).tap();
  const notices = page.locator(".channel .from-product", {
    has: page.locator(".w-ticket-link-who"),
  });
  await expect(notices).toHaveCount(2);
  for (const width of [412, 390, 320]) {
    await page.setViewportSize({ width, height: 800 });
    await fits(width);
    for (const notice of await notices.all()) {
      for (const part of ["number", "status", "who"]) {
        await expect(notice.locator(`.w-ticket-link-${part}`)).toBeInViewport({
          ratio: 1,
        });
      }
      await expect(notice.locator("time")).toBeInViewport({ ratio: 1 });
      const name = notice.locator(".w-ticket-link-title");
      await expect(name).toHaveCSS("text-overflow", "ellipsis");
      expect(await name.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(
        true,
      );
    }
  }

  for (const [link, panel] of [
    ["Show people", "People in #shop"],
    [/1 reply/, "Thread in #shop"],
  ] as const) {
    await page.getByRole("link", { name: link }).tap();
    const side = page.getByRole("complementary", { name: panel });
    const close = side.getByRole("button", { name: "Close" });
    await expect(close).toBeInViewport({ ratio: 1 });
    await fits(320);
    const overflow = await side.evaluate(
      (el) => el.scrollWidth - el.clientWidth,
    );
    expect(overflow).toBe(0);
    await close.tap();
    await expect(side).toBeHidden();
  }
});

test("Return adds a line in messages, edits and replies on a phone", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const { writeBox, page } = bo;
  await writeBox.fill("Lunch");
  await writeBox.press("Enter");
  await expect(writeBox).toHaveValue("Lunch\n");
  await expect(writeBox).toHaveAttribute("enterkeyhint", "enter");
  await writeBox.pressSequentially("today");
  await bo.button("Send").tap();
  await ana.sees("Lunch today");

  const row = bo.message("Lunch today");
  await openMore(row);
  await row.getByRole("button", { name: "Edit", exact: true }).tap();
  const edit = page.getByLabel("Edit message");
  await expect(edit).toHaveAttribute("enterkeyhint", "enter");
  await edit.fill("Lunch");
  await edit.press("Enter");
  await expect(edit).toHaveValue("Lunch\n");
  await edit.pressSequentially("tomorrow");
  await bo.button("Save changes").tap();
  await ana.sees("Lunch tomorrow");

  const edited = bo.message("Lunch tomorrow");
  await openMore(edited);
  await edited.getByRole("link", { name: "Reply" }).tap();
  const { box } = threadsOf(bo);
  await box.pressSequentially("@a");
  await expect(page.getByRole("option", { name: /Ana/ })).toBeVisible();
  await box.press("Enter");
  await expect(box).toHaveValue("@Ana ");
  await box.press("Enter");
  await expect(box).toHaveValue("@Ana \n");
});

test("Bo joins and answers on a phone", { tag: "@webkit-first" }, async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const { page } = bo;

  // More than fits on the screen.
  await ana.sayAll(numbered(ana, 1, 12));
  await bo.sees("Ana 12");
  await expect(bo.message("Ana 12")).toBeInViewport();

  await expect(bo.writeBox).toBeInViewport();
  await expect(bo.writeBox).toHaveCSS("font-size", "16px"); // an iPhone enlarges the page for less
  await bo.writeBox.tap();
  await bo.writeBox.fill("On my way");
  await bo.button("Send").tap();
  await ana.sees("On my way");
  await expect(bo.message("On my way")).toBeInViewport();

  // The menu is far above, so the channel has its own way out.
  await page
    .getByRole("main")
    .getByRole("link", { name: "All channels" })
    .tap();
  await expect(bo.heading("All channels")).toBeVisible();
  await page.getByRole("main").getByRole("link", { name: "# general" }).tap();
  await expect(bo.message("On my way")).toBeInViewport();

  const tooWide = await page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth,
  );
  expect(tooWide, "pixels that stick out at the side").toBeLessThanOrEqual(0);
});

test("nothing sticks out beside the parts that stay in place", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const { page } = bo;
  await ana.sayAll(numbered(ana, 1, 20));
  await bo.sees("Ana 20");
  await ana.hasSentAll();
  // The ring of the keyboard is what reaches furthest to the side.
  await openMore(bo.message("Ana 10"));
  const react = bo.message("Ana 10").getByRole("button", { name: "React" });
  const header = page.locator(".channel > header");
  const box = page.locator(".channel .below");
  for (const part of [header, box]) {
    const place = await part.boundingBox();
    if (!place) throw new Error("It isn't there");
    const { x, y, width, height } = place;
    const middle = y + height / 2;
    const under = async (focus: boolean) => {
      await react.evaluate(
        (button, [to, on]) => {
          scrollBy(0, button.getBoundingClientRect().top - Number(to));
          if (on) button.focus({ preventScroll: true });
          else button.blur();
        },
        [middle, focus] as const,
      );
      await afterPaint(page);
      await react.evaluate((button) =>
        Promise.all(button.getAnimations().map((one) => one.finished)),
      );
      const strip = { y, width: 7, height };
      const picture = async (x: number) =>
        (await page.screenshot({ clip: { ...strip, x } })).toString("base64");
      return [await picture(x - 7), await picture(x + width)];
    };
    await page.keyboard.press("Tab"); // so that rings show
    const covered = await under(true);
    expect(covered).toEqual(await under(false));
  }
});

test("Back closes what lies over the page on a phone, and then leaves the page", {
  tag: "@webkit",
}, async ({ open }) => {
  const { bo } = await startTeam(open, { phone: true });
  const { page, heading } = bo;
  await page.setViewportSize({ width: 360, height: 640 });
  const menu = page.getByRole("button", { name: /^Menu/ });
  const jumpTo = page.getByRole("button", { name: /^Jump to/ });
  const link = (name: string) =>
    page.locator(".sidebar").getByRole("link", { name });
  const isClosed = () => expect(menu).toHaveAttribute("aria-expanded", "false");
  const steps = () => page.evaluate(() => history.length);
  await openMenu(page);
  await link("Inbox").tap();
  await expect(heading("Inbox")).toBeVisible();
  await isClosed();

  await openMenu(page);
  await page.goBack();
  await isClosed();
  await expect(menu).toBeFocused();
  await expect(heading("Inbox")).toBeVisible();
  await page.goBack();
  await expect(heading("# general")).toBeVisible();
  await page.goForward();
  await expect(heading("Inbox")).toBeVisible();

  // A tap beside it and the link to the open page leave nothing behind.
  await openMenu(page);
  await page.touchscreen.tap(345, 400);
  await isClosed();
  await openMenu(page);
  await link("Inbox").tap();
  await isClosed();
  await page.goBack();
  await expect(heading("# general")).toBeVisible();

  // Neither does a page that was chosen there, nor "Jump to", which lies over the menu.
  await openMenu(page);
  await link("My work").tap();
  await expect(heading("My work")).toBeVisible();
  const before = await steps();
  await openMenu(page);
  await jumpTo.tap();
  const jump = page.getByRole("dialog", { name: "Jump to" });
  await jump.getByRole("combobox").fill("Inbox");
  await page.goBack();
  await expect(jump).toHaveCount(0);
  await expect(menu).toHaveAttribute("aria-expanded", "true");
  await expect(jumpTo).toBeFocused();
  await page.goBack();
  await isClosed();
  await expect(heading("My work")).toBeVisible();
  await openMenu(page);
  await jumpTo.tap();
  await jump.getByRole("combobox").fill("general");
  await jump.getByRole("option", { name: /general/ }).tap();
  await expect(heading("# general")).toBeVisible();
  await isClosed();
  expect(await steps()).toBe(before + 1);
  await page.goBack();
  await expect(heading("My work")).toBeVisible();

  await openMenu(page);
  await page.reload();
  await expect(heading("My work")).toBeVisible();
  await isClosed();
  await page.goBack();
  await expect(heading("# general")).toBeVisible();
});
