import { type BrowserContext, expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { signIn, signOut } from "./signing";
import { startProject } from "./ticketing";

// Nothing of a person may stay in the browser once they are out, however that happened. The next
// person on a shared computer would find it.

/** Notifications are allowed, and nothing comes up on the screen. */
const allowNotices = (context: BrowserContext) =>
  context.addInitScript(() => {
    class Pretend {
      static permission = "granted";
      close() {}
    }
    Object.defineProperty(window, "Notification", { value: Pretend });
  });

/** What the page itself has stored, without what says nothing about a person. */
const stored = (page: Page) =>
  page.evaluate(() =>
    [localStorage, sessionStorage]
      .flatMap((store) => Object.keys(store))
      .filter((key) => key !== "theme")
      .map((key) => key.split(".")[0])
      .sort(),
  );

const search = (page: Page) =>
  page.getByRole("banner").getByRole("searchbox", { name: "Search" });

/** Bo looks for something and gets a notification, in the first of his two tabs. */
async function leaveTraces(ana: Person, { page }: Person) {
  await allowNotices(page.context());
  await page.reload();
  const second = await page.context().newPage();
  await second.goto(page.url());
  await expect(second.getByRole("link", { name: /^# general/ })).toBeVisible();
  for (const tab of [page, second]) {
    await search(tab).fill("salary");
    await search(tab).press("Enter");
    await expect(tab.getByRole("heading", { name: "Search" })).toBeVisible();
  }
  await ana.say("<@channel> Lunch?");
  for (const tab of [page, second])
    await expect.poll(() => stored(tab)).toEqual(["page", "places", "told"]);
  return second;
}

test("Bo signs out, and Ana finds nothing of him", { tag: "@webkit" }, async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  await page.evaluate(() => localStorage.setItem("theme", "dark"));
  const second = await leaveTraces(ana, bo);

  // The browser keeps the state of a page in its history, so it says nothing either.
  expect(
    await page.evaluate(() => JSON.stringify(history.state)),
  ).not.toContain("salary");
  await page.reload();
  await expect(search(page)).toHaveValue("salary");

  await signOut(page);
  await expect(second.getByLabel("Password")).toBeVisible();
  for (const tab of [page, second]) expect(await stored(tab)).toEqual([]);
  expect(await page.evaluate(() => localStorage.getItem("theme"))).toBe("dark");

  await signIn(page, "ana");
  await page.goBack();
  await expect(search(page)).toHaveValue("");
});

test("the places that Bo used last are gone when he comes back", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  const jump = page.getByRole("dialog", { name: "Jump to" });
  const checkout = jump.getByRole("option", { name: /Checkout/ });
  const openJump = async () => {
    await page.getByRole("link", { name: "Members" }).click();
    await expect(bo.heading("Members")).toBeVisible();
    await page.keyboard.press("ControlOrMeta+k");
    await expect(jump.getByRole("combobox")).toBeFocused();
  };
  await startProject(bo);
  await openJump();
  await expect(checkout).toBeVisible();
  await page.keyboard.press("Escape");
  await signOut(page);
  await signIn(page, "bo");
  await openJump();
  await expect(checkout).toHaveCount(0);
  // It is still there for who looks for it.
  await jump.getByRole("combobox").fill("check");
  await expect(checkout).toBeVisible();
});

test("also when another device ends the session", async ({
  open,
  playwright,
}) => {
  const { ana, bo } = await startTeam(open);
  const second = await leaveTraces(ana, bo);
  const elsewhere = await playwright.request.newContext({
    storageState: await bo.page.context().storageState(),
  });
  const address = new URL("/api/v1/session", bo.page.url());
  const me = await elsewhere.get(new URL("/api/v1/me", address).href);
  const answer = await elsewhere.delete(address.href, {
    headers: {
      origin: address.origin,
      "Workbench-Account": (await me.json()).id,
    },
  });
  expect(answer.ok(), await answer.text()).toBe(true);
  await elsewhere.dispose();
  for (const tab of [bo.page, second]) {
    await expect(tab.getByLabel("Password")).toBeVisible();
    expect(await stored(tab)).toEqual([]);
  }
});

test("also when Bo loses the workspace", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const second = await leaveTraces(ana, bo);
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.button("Remove Bo").click();
  await ana.button("Remove Bo").click(); // the question
  await expect(ana.page.getByText("You removed Bo.")).toBeVisible();
  for (const tab of [bo.page, second])
    await expect.poll(() => stored(tab)).toEqual([]);
});

test("a file that Bo opened doesn't come back for the next person", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  const content = "Bo earns 100";
  const chooser = page.waitForEvent("filechooser");
  await bo.button("Add files").click();
  await (await chooser).setFiles([
    {
      name: "pay.pdf",
      mimeType: "application/pdf",
      buffer: Buffer.from(`%PDF-1.7 ${content}`),
    },
  ]);
  await expect(page.getByRole("progressbar")).toHaveCount(0);
  await bo.button("Send").click();
  const link = page.getByRole("link", { name: /pay/ });
  await expect(link).toBeVisible();
  const href = (await link.getAttribute("href")) ?? "";
  await expect(ana.page.getByRole("link", { name: /pay/ })).toBeVisible();
  const read = (cache: RequestCache) =>
    page.evaluate(
      ([href, cache]) =>
        fetch(href, { cache }).then(
          async (answer) => `${answer.status} ${await answer.text()}`,
          () => "nothing",
        ),
      [href, cache] as const,
    );
  expect(await read("default")).toContain(content);
  await signOut(page);
  // It takes whatever the browser has, however old that is, before it asks the server.
  expect(await read("force-cache")).not.toContain(content);
});

const ways: Record<string, (bo: Person) => Promise<void>> = {
  "New message": async ({ page, button }) => {
    await page
      .getByRole("navigation", { name: "Direct messages" })
      .getByRole("link", { name: "All direct messages" })
      .click();
    await button("New message").click();
    const choice = page.getByRole("combobox", { name: "Write to" });
    await choice.fill("Ana");
    await choice.press("Enter");
    await button("Start conversation").click();
  },
  "Jump to": async ({ page }) => {
    await page.keyboard.press("ControlOrMeta+k");
    const jump = page.getByRole("dialog", { name: "Jump to" });
    await jump.getByRole("combobox").fill("ana");
    await jump.getByRole("option", { name: /Ana/ }).click();
  },
  "the search": async ({ page }) => {
    await search(page).fill("ana");
    await search(page).press("Enter");
    await page
      .getByRole("list", { name: "Places" })
      .getByRole("button", { name: /Ana/ })
      .click();
  },
};
for (const [way, start] of Object.entries(ways))
  test(`a conversation started with ${way} keeps names out of the history`, async ({
    open,
  }) => {
    const { bo } = await startTeam(open);
    const { page } = bo;
    await start(bo);
    await expect(bo.heading("Ana")).toBeVisible();
    await expect(page).toHaveTitle("Direct message – Workngn");
    expect(
      await page.evaluate(() => JSON.stringify(history.state)),
    ).not.toContain("Ana");
    // A conversation without a message is in no list yet, and still there after a reload.
    await page.reload();
    await expect(bo.heading("Ana")).toBeVisible();
  });
