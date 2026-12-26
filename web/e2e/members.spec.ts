import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";
import { openMenu } from "./menu";

test("members see who can invite people as owners change", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  for (const name of ["Cy", "Dan"]) {
    const person = await open(name);
    await person.joinWith(await ana.createInviteLink(), "Acme");
  }
  await ana.page.getByRole("link", { name: "Members" }).click();
  await bo.page.getByRole("link", { name: "Members" }).click();
  const hint = bo.page.getByText(/can invite people and change roles\./);
  await expect(hint).toHaveText("Ana can invite people and change roles.");
  await expect(ana.button("Make owner Cy")).toBeVisible();
  await expect(
    ana.page.getByText(/can invite people and change roles\./),
  ).toHaveCount(0);
  await ana.button("Make owner Cy").click();
  await expect(hint).toHaveText(
    "Ana and Cy can invite people and change roles.",
  );
  await ana.button("Make owner Dan").click();
  await expect(hint).toHaveText(
    "The owners can invite people and change roles.",
  );
});

test("nothing covers a new invite link", { tag: "@webkit" }, async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.button("Create invite link").click();

  const link = await ana.page.getByLabel("New invite link").boundingBox();
  const hint = await ana.page.getByText("Copy it now.").boundingBox();
  if (!link || !hint) throw new Error("The link or its hint is gone");
  expect(hint.y, "the hint starts below the link").toBeGreaterThanOrEqual(
    link.y + link.height,
  );
});

test("an owner downloads an export", async ({ open }) => {
  const { ana } = await startTeam(open);
  await ana.page.getByRole("link", { name: "Workspace settings" }).click();
  const download = ana.page.waitForEvent("download");
  await ana.page.getByRole("link", { name: "Download export" }).click();
  const file = await download;
  expect(file.suggestedFilename()).toMatch(/^Acme export [\d-]+\.zip$/);
  expect(await file.failure()).toBeNull();
});

test("Ana removes Bo with the keyboard", { tag: "@webkit" }, async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { keyboard } = ana.page;
  await ana.page.getByRole("link", { name: "Members" }).click();
  const remove = ana.button("Remove Bo");
  const keep = ana.button("Keep Bo");

  await ana.button("Create invite link").click();
  await expect(ana.page.getByLabel("New invite link")).toBeVisible();

  // The question starts on the safe answer. Escape closes it, and the focus goes back.
  await remove.focus();
  await keyboard.press("Enter");
  await expect(keep).toBeFocused();
  await keyboard.press("Escape");
  await expect(keep).toHaveCount(0);
  await expect(remove).toBeFocused();

  await keyboard.press("Enter");
  await expect(keep).toBeFocused();
  await keyboard.press(`Shift+${tabKey(ana.page)}`);
  await expect(remove).toBeFocused();
  await keyboard.press("Enter");
  await expect(ana.page.getByText("You removed Bo.")).toBeVisible();
  await expect(ana.heading("Members")).toBeFocused();
  await expect(ana.page.locator(".members > li")).toHaveCount(1); // the invite link has a list too
  // Bo may still have a link, so none of them works any more.
  await expect(ana.page.getByLabel("New invite link")).toHaveCount(0);
  await expect(ana.heading("Invite links")).toHaveCount(0);
  await expect(bo.heading("You can't open this workspace")).toBeVisible();
});

test("Bo leaves by himself, and comes back with a new link", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await bo.page.getByRole("link", { name: "Members" }).click();
  await expect(bo.page.locator(".members > li")).toHaveCount(2);
  // Bo can message Ana and leave, but can't change anyone's role.
  const rows = bo.page.locator(".members > li");
  await expect(rows.getByRole("button")).toHaveCount(2);
  await expect(
    rows.filter({ hasText: "Ana" }).getByRole("button"),
  ).toHaveAccessibleName("Message Ana");
  await expect(
    rows.filter({ hasText: "(you)" }).getByRole("button"),
  ).toHaveAccessibleName("Leave workspace");
  await bo.button("Leave workspace").click();
  await expect(bo.button("Stay in Acme")).toBeFocused();
  await expect(bo.page.getByText("nobody can open it any more")).toBeVisible();
  await bo.button("Leave workspace").click();
  await expect(bo.page.getByRole("link", { name: "Members" })).toHaveCount(0);
  await expect(bo.page.getByLabel("Name")).toBeVisible(); // of a workspace of his own

  await ana.page.getByRole("link", { name: "Members" }).click();
  await expect(ana.page.locator(".members > li")).toHaveCount(1);
  await ana.page.getByRole("link", { name: "# general" }).click();
  const { pathname, hash } = new URL(await ana.createInviteLink());
  await bo.page.goto(pathname + hash);
  await bo.page.getByRole("button", { name: /^Join/ }).click();
  await expect(bo.heading("# general")).toBeVisible();
});

test("a lost reply leaves the invite link in doubt", {
  tag: "@webkit",
}, async ({ open }) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const { page } = ana;
  await page.getByRole("link", { name: "Members" }).click();
  await ana.button("Create invite link").click();
  const cancel = page.getByRole("button", { name: /^Cancel link:/ });
  await page.route("**/invitations/*", (route) => route.abort());
  await cancel.press("Enter");
  await expect(ana.heading("Invite links")).toBeVisible();
  await expect(page.getByRole("alert")).toHaveText(
    "No reply from the server. The invite link may still work. Reload the page. If the link is still listed, cancel it again.",
  );
});

test("the keyboard stays with the invite links after cancellation", {
  tag: "@webkit",
}, async ({ open }) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const { page } = ana;
  await page.getByRole("link", { name: "Members" }).click();
  const cancel = page.getByRole("button", { name: /^Cancel link:/ });
  for (const count of [1, 2]) {
    await ana.button("Create invite link").click();
    await expect(cancel).toHaveCount(count);
  }
  await ana.button("Copy link").focus();
  await page.keyboard.press(tabKey(page));
  await expect(cancel.first()).toBeFocused();
  await page.keyboard.press("Space");
  await expect(page.locator(".invite li")).toHaveCount(1);
  await expect(cancel).toBeFocused();
  await page.keyboard.press("Space");
  await expect(page.locator(".invite li")).toHaveCount(0);
  await expect(ana.heading("Invite people")).toBeFocused();
});

test("200 people and long names fit both lists at 320 pixels", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.route("**/members", async (route) => {
    const response = await route.fetch();
    const data = await response.json();
    const list = data.members ?? data.people;
    for (let i = list.length; i < 200; i++) {
      list.push({
        ...list[0],
        id: `p${i}`,
        name: `Person${"a".repeat(60)}${i}`,
      });
    }
    await route.fulfill({ response, json: data });
  });
  await page.setViewportSize({ width: 320, height: 720 });
  async function checkList() {
    const list = page.locator(".members");
    await expect(list.getByRole("listitem")).toHaveCount(200);
    const buttons = list.getByRole("button", { name: /^Message / });
    await expect(buttons).toHaveCount(199);
    const overflow = await list.evaluate(
      (ul) => ul.scrollWidth - ul.clientWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
  }
  await page.getByRole("link", { name: "Show people" }).click();
  await checkList();
  await ana.button("Close").click();
  await openMenu(page);
  await page.getByRole("link", { name: "Members" }).click();
  await checkList();
});
