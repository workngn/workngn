import { expect, type Locator } from "@playwright/test";
import { link } from "./agentPages";
import { agentTeam, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import { main, openProject, title, ways } from "./ticketing";

async function selected(one: Locator, other: Locator) {
  await expect(one).toHaveCSS("border-inline-start-width", "4px");
  await expect(other).not.toHaveCSS("border-inline-start-width", "4px");
}

// A word and a distinct drawing survive even if two states get the same ink.
async function sign(label: Locator, word: string) {
  await expect(label).toHaveText(word, { timeout: 30_000 });
  await expect(label).toHaveCSS("border-top-style", "solid");
  const icon = label.locator("svg");
  await expect(icon).toBeVisible();
  return icon.innerHTML();
}

test("the channel, unread marks and mentions survive system colors", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  const channels = ways(ana, "Channels");
  const general = channels.getByRole("link", { name: /general/ });
  const all = channels.getByRole("link", { name: "All channels" });
  for (const colorScheme of ["light", "dark"] as const) {
    await page.emulateMedia({ forcedColors: "active", colorScheme });
    await selected(general, all);
    const logo = page.locator(".sidebar .w-wordmark svg");
    await expect(logo.locator("rect")).toHaveCSS("fill", "none");
    await expect(logo.locator("path")).not.toHaveCSS("stroke", "none");
  }
  await all.click();
  await expect(ana.heading("All channels")).toBeVisible();
  await selected(all, general);
  await bo.say("One");
  await expect(general.locator(".w-row-new")).toHaveCSS(
    "border-top-style",
    "solid",
  );
  await bo.say("<@channel> Two");
  await expect(general.locator(".w-row-mention")).toHaveCSS(
    "border-top-style",
    "solid",
  );
  await expect(page.locator(".sidebar .w-needs-count")).toContainText("1");
  await expect(page.locator(".sidebar .w-needs-count")).toHaveCSS(
    "border-top-style",
    "solid",
  );
  await general.click();
  await expect(ana.heading("# general")).toBeVisible();
  await expect(main(ana).locator(".w-mention-everyone")).toHaveCSS(
    "border-top-style",
    "double",
  );
  await expect(general.locator(".w-row-mention")).toHaveCount(0);
  const message = bo.message("One");
  await message.hover();
  await message.getByRole("button", { name: "React" }).click();
  await message.getByRole("button", { name: "👍", exact: true }).click();
  const reaction = ana.message("One").locator(".reaction");
  await expect(reaction).toHaveCSS("border-inline-start-width", "1px");
  await reaction.click();
  await expect(reaction).toHaveCSS("border-inline-start-width", "4px");
  await reaction.click();
  await expect(reaction).toHaveCSS("border-inline-start-width", "1px");

  await page.setViewportSize({ width: 360, height: 640 });
  await openMenu(page);
  await expect(page.locator(".sidebar")).toHaveCSS("border-right-width", "2px");
  await selected(general, all);
});

test("selection and focus move independently from Jump to through a ticket and its changes", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  const { page } = ana;
  await page.emulateMedia({ forcedColors: "active" });
  await title(ana).fill("Retry payment");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Retry payment")).toBeVisible();

  await page.keyboard.press("ControlOrMeta+k");
  const jump = page.getByRole("dialog", { name: "Jump to" });
  const field = jump.getByRole("combobox");
  await expect(field).toBeFocused();
  await expect(field).toHaveCSS("outline-style", "solid");
  await expect(jump).toHaveCSS("border-top-width", "2px");
  const options = jump.getByRole("option");
  await expect(options.nth(1)).toBeVisible();
  await selected(options.first(), options.nth(1));
  await field.press("ArrowDown");
  await selected(options.nth(1), options.first());
  await field.press("Escape");
  await expect(jump).toBeHidden();

  await link(ana, "Computers").click();
  await expect(ana.heading("Computers")).toBeVisible();
  const computer = main(ana).locator(".members .w-label");
  const offline = await sign(computer, "Offline");
  await laptop.showChanges("PAY");
  await laptop.run();
  expect(await sign(computer, "Online")).not.toBe(offline);

  await openProject(ana);
  const ticket = main(ana).locator(".w-row", { hasText: "Retry payment" });
  const todo = await sign(ticket.locator(".w-label"), "Todo");
  const board = ways(ana, "View").getByRole("link", { name: "Board" });
  const list = ways(ana, "View").getByRole("link", { name: "List" });
  await expect(list).toHaveCSS("border-bottom-width", "3px");
  await board.click();
  const card = page.locator("[data-ticket]", { hasText: "Retry payment" });
  await expect(card).toBeVisible();
  await expect(board).toHaveCSS("border-bottom-width", "3px");
  await expect(list).toHaveCSS("border-bottom-width", "0px");
  await card.press("Space");
  await expect(card).toHaveCSS("border-top-style", "double");
  await card.press("Escape");
  await expect(card).toHaveCSS("border-top-style", "solid");
  await list.click();
  await expect(ticket).toBeVisible();
  await ticket.click();
  await expect(ana.heading("Retry payment")).toBeVisible();
  await page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  const run = work(ana).locator(".w-run-state .w-label");
  const working = await sign(run, "Working");
  await expect(
    work(ana).locator(".w-run-who .w-sign-agent path"),
  ).not.toHaveCSS("stroke", "none");
  await expect(work(ana).locator(".w-run-who .w-agent-word")).toHaveCSS(
    "border-top-style",
    "dashed",
  );
  laptop.letAgentFinish();
  expect(await sign(run, "Finished")).not.toBe(working);
  await expect(page.getByLabel("Status")).toHaveValue("in_review");

  // The pretend agent normally only adds a line. Show a replacement as well.
  const file = {
    number: 1,
    name: "retry.txt",
    kind: "changed",
    added: 1,
    removed: 1,
    hidden: 0,
    executable: false,
  };
  await page.route(/\/runs\/[^/]+\/changes(\/1)?$/, (route) =>
    route.fulfill({
      json: route.request().url().endsWith("/1")
        ? {
            file,
            parts: [
              {
                oldStart: 1,
                newStart: 1,
                lines: ["-Stop", "+Retry"],
                hidden: [],
              },
            ],
          }
        : { state: "here", files: [file], more: 0 },
    }),
  );
  await work(ana).getByRole("link", { name: "Read the changes" }).click();
  await expect(ana.heading("What Claude changed")).toBeVisible();
  const inline = ana.button("Inline");
  const beside = ana.button("Side by side");
  for (const view of [inline, beside]) {
    if (view === beside) await beside.click();
    await expect(view).toHaveCSS("border-bottom-width", "3px");
    await expect(view === beside ? inline : beside).toHaveCSS(
      "border-bottom-width",
      "0px",
    );
    const added = main(ana).locator(".changes-text.changes-added");
    const removed = main(ana).locator(".changes-text.changes-removed");
    await expect(added).toHaveCSS("border-inline-start-style", "solid");
    await expect(removed).toHaveCSS("border-inline-start-style", "dashed");
    await expect(added.locator(".changes-plus")).toHaveText("+");
    await expect(removed.locator(".changes-plus")).toHaveText("−");
  }

  await openProject(ana);
  expect(
    await sign(
      ticket.locator(".w-label", { hasText: "In review" }),
      "In review",
    ),
  ).not.toBe(todo);
  const settings = main(ana).getByRole("link", { name: "Project settings" });
  await settings.click();
  await expect(ana.button("New label")).toBeVisible();
  await selected(settings, list);
  await ana.button("New label").click();
  const pink = ana.button("Pink");
  const blue = ana.button("Blue");
  await selected(blue, pink);
  await pink.click();
  await selected(pink, blue);
  await expect(pink.locator(".w-tag-dot")).toHaveCSS(
    "border-top-style",
    "solid",
  );
  const name = page.getByLabel("Name of the new label");
  const add = ana.button("Add label");
  await name.fill("x".repeat(31));
  await expect(add).toBeDisabled();
  await expect(add).toHaveCSS("border-top-style", "dashed");
  await expect(name).toHaveCSS("border-top-style", "double");
  await name.fill("Bug");
  await expect(add).toBeEnabled();
  await expect(add).toHaveCSS("border-top-style", "solid");
});

test("more contrast strengthens quiet text and soft lines in both looks", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  for (const colorScheme of ["light", "dark"] as const) {
    await page.emulateMedia({ colorScheme, contrast: "more" });
    const colors = await page.evaluate(() => {
      const root = getComputedStyle(document.documentElement);
      return ["quiet", "text", "border", "control-border"].map((name) =>
        root.getPropertyValue(`--w-${name}`).trim(),
      );
    });
    expect(colors[0]).toBeTruthy();
    expect(colors[0]).toBe(colors[1]);
    expect(colors[2]).toBeTruthy();
    expect(colors[2]).toBe(colors[3]);
  }
});
