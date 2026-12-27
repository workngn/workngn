import { execFileSync } from "node:child_process";
import { expect } from "@playwright/test";
import { type Open, test } from "./journey";
import { tabKey } from "./keys";
import { openAccount } from "./menu";

const name = "Example: small shop";
const accepted = "You accepted the example";
const sentBack = "You sent the example back";
const endpoint = "**/api/v1/workspaces/*/example";

async function start(open: Open, width = 1280) {
  const ana = await open("Ana");
  await ana.page.setViewportSize({ width, height: 800 });
  await ana.signUp();
  await ana.page.getByLabel("Name").fill("Acme");
  await ana.button("Create workspace").click();
  await expect(ana.heading(name)).toBeVisible();
  return ana;
}

test.describe("First minutes", { tag: "@webkit" }, () => {
  for (const width of [1280, 320]) {
    for (const input of ["mouse", "keyboard"]) {
      test(`change a decision by ${input} at ${width}px`, async ({ open }) => {
        const { page, button, heading } = await start(open, width);
        async function choose(label: string) {
          const target = button(label);
          if (input === "mouse") return target.click();
          for (let i = 0; i < 60; i++) {
            if (await target.evaluate((el) => el === document.activeElement))
              return page.keyboard.press("Enter");
            await page.keyboard.press(tabKey(page));
          }
          throw new Error(`Tab never reached ${label}`);
        }
        const status = page.locator(".example").getByRole("status").filter({
          hasText: "Status:",
        });
        async function check(state: string) {
          await expect(status).toHaveText(`Status: ${state}`);
          expect(
            await page.evaluate(
              () => document.documentElement.scrollWidth <= innerWidth,
            ),
          ).toBe(true);
        }
        await check("In review");
        await choose("Accept result");
        await expect(heading(accepted)).toBeFocused();
        await check("Done");
        await choose("Decide again");
        await expect(page.getByText("Read what changed.")).toBeFocused();
        await choose("Send back");
        await expect(heading(sentBack)).toBeFocused();
        await check("Todo");
      });
    }
  }

  test("another window follows both choices and removal", async ({ open }) => {
    const { page, button, heading } = await start(open);
    const other = await page.context().newPage();
    await other.goto(page.url());
    await expect(other.getByRole("heading", { name })).toBeVisible();
    await button("Accept result").click();
    await expect(heading(accepted)).toBeFocused();
    await expect(other.getByRole("heading", { name: accepted })).toBeVisible();
    await other.getByRole("button", { name: "Decide again" }).click();
    await expect(other.getByText("Read what changed.")).toBeFocused();
    await other.getByRole("button", { name: "Send back" }).click();
    await expect(other.getByRole("heading", { name: sentBack })).toBeFocused();
    await expect(heading(sentBack)).toBeVisible();
    await button("Remove example").click();
    await expect(heading("# general")).toBeVisible();
    await expect(
      other.getByRole("heading", { name: "# general" }),
    ).toBeVisible();
    await openAccount(other);
    await expect(other.getByRole("link", { name })).toHaveCount(0);
  });

  test("a choice arrives after removal elsewhere", async ({ open }) => {
    const { page, button, heading } = await start(open);
    const other = await page.context().newPage();
    await other.goto(page.url());
    await expect(other.getByRole("heading", { name })).toBeVisible();
    let release!: () => void;
    const wait = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.route(endpoint, async (route) => {
      await wait;
      await route.continue();
    });
    try {
      await button("Send back").click();
      await expect(page.getByText("Saving…")).toBeVisible();
      await other.getByRole("button", { name: "Remove example" }).click();
      await expect(
        other.getByRole("heading", { name: "# general" }),
      ).toBeVisible();
    } finally {
      release();
    }
    await expect(page.getByRole("alert")).toContainText(
      "removed in another window",
    );
    await expect(button("Send back")).toHaveCount(0);
    await page.getByRole("link", { name: "Back to Acme" }).click();
    await expect(heading("# general")).toBeVisible();
  });

  test("one slow request, a lost reply and a retry", async ({ open }) => {
    const { page, button, heading } = await start(open);
    let sent = 0;
    let release!: () => void;
    const wait = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.route(endpoint, async (route) => {
      sent++;
      await wait;
      if (sent === 2) await route.fetch();
      await route.abort();
    });
    try {
      await button("Accept result").click();
      await expect(button("Send back")).toBeDisabled();
      await button("Send back").click({ force: true });
      await expect(page.getByText("Saving…")).toBeVisible();
    } finally {
      release();
    }
    const alert = page.locator(".example").getByRole("alert");
    await expect(alert).toContainText("not saved");
    await expect(alert).toContainText("Try again");
    expect(sent).toBe(1);
    await button("Send back").click();
    await expect(heading(sentBack)).toBeFocused();
    expect(sent).toBe(2);
    await page.reload();
    await expect(heading(sentBack)).toBeVisible();
  });

  test("both links work before there is a project", async ({ open }) => {
    const { page, heading, writeBox, button } = await start(open);
    await button("Accept result").click();
    await expect(heading(accepted)).toBeFocused();
    await page.getByRole("link", { name: "Go to # general" }).click();
    await expect(heading("# general")).toBeVisible();
    await expect(writeBox).toBeEditable();
    await openAccount(page);
    await page.getByRole("link", { name }).click();
    await expect(heading(accepted)).toBeVisible();
    await page.getByRole("link", { name: "Create project" }).click();
    await expect(heading("Create a project")).toBeVisible();
    await expect(page.getByLabel("Name")).toBeEditable();
  });

  test("with two workspaces, the link and the removal still lead on", async ({
    open,
  }) => {
    const { page, heading, button, ask } = await start(open);
    await ask("POST", "/workspaces", { name: "Second" });
    await page.reload();
    await page.getByRole("link", { name: "My work" }).click();
    await expect(heading("My work")).toBeVisible();
    await openAccount(page);
    await page.getByRole("link", { name }).click();
    await page.getByRole("link", { name: "Go to # general" }).click();
    await expect(heading("# general")).toBeVisible();
    await openAccount(page);
    await page.getByRole("link", { name }).click();
    await button("Remove example").click();
    await expect(heading("# general")).toBeVisible();
  });

  test("the example stays out of work and exports", async ({ open }) => {
    const { page, heading, button } = await start(open);
    await button("Send back").click();
    await expect(heading(sentBack)).toBeFocused();
    const sample = /SHOP-4|voucher|cart\.js|small shop|"example"/i;
    for (const [list, empty] of [
      ["My work", "Nothing is assigned to you"],
      ["Inbox", "Nothing waits for you"],
    ] as const) {
      await page.getByRole("link", { name: list }).click();
      await expect(heading(list)).toBeVisible();
      await expect(heading(empty)).toBeVisible();
      await expect(page.getByRole("main")).not.toContainText(sample);
    }
    const search = page.getByRole("banner").getByRole("searchbox", {
      name: "Search",
    });
    await search.fill("voucher");
    await search.press("Enter");
    await expect(heading("Search")).toBeVisible();
    await expect(heading("Nothing found")).toBeVisible();
    await page.getByRole("link", { name: "Workspace settings" }).click();
    await expect(heading("Workspace settings")).toBeVisible();
    const download = page.waitForEvent("download");
    await page.getByRole("link", { name: "Download export" }).click();
    const file = await download;
    const contents = String(execFileSync("unzip", ["-p", await file.path()]));
    expect(contents).toContain("Acme");
    expect(contents).not.toMatch(sample);
  });
});
