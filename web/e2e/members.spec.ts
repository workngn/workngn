import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";
import { openMenu } from "./menu";
import { refuse } from "./refusal";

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
  await ana.button("Make owner Cy").click(); // confirm
  await expect(hint).toHaveText(
    "Ana and Cy can invite people and change roles.",
  );
  await ana.button("Make owner Dan").click();
  await ana.button("Make owner Dan").click(); // confirm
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
  // Bo's open page says what happened. After a reload, it doesn't know the name any more.
  await expect(bo.heading("You are no longer in Acme")).toBeVisible();
  await expect(bo.page.locator("main")).toContainText("a new invite link");
  await bo.page.reload();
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
  async function checkList(workspace: boolean) {
    const list = page.locator(".members");
    await expect(list.getByRole("listitem")).toHaveCount(200);
    const buttons = workspace
      ? list.locator('button[aria-label^="Message "]')
      : list.getByRole("button", { name: /^Message / });
    await expect(buttons).toHaveCount(199);
    const overflow = await list.evaluate(
      (ul) => ul.scrollWidth - ul.clientWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
    const find = page.getByLabel("Find a person");
    await find.fill("BO");
    await expect(list.getByRole("listitem")).toHaveCount(1);
    await expect(list).toContainText("Bo");
    await ana.button("Clear filters").click();
    await expect(find).toBeFocused();
    await expect(list.getByRole("listitem")).toHaveCount(200);
  }
  await page.getByRole("link", { name: "Show people" }).click();
  await checkList(false);
  await ana.button("Close").click();
  await openMenu(page);
  await page.getByRole("link", { name: "Members" }).click();
  await checkList(true);
  const toggle = ana.button("Invite people");
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await toggle.click();
  const welcome = page.getByLabel("What should they know first?");
  await welcome.fill("See you soon");
  await toggle.click();
  await expect(welcome).toBeHidden();
  await toggle.click();
  await expect(welcome).toHaveValue("See you soon");

  const changes = page.getByRole("button", { name: /^Change Person/ });
  await expect(changes).toHaveCount(198);
  await expect(page.locator(".members").getByRole("button")).toHaveCount(200);
  await expect(ana.button("Message Bo")).toBeHidden();
  await changes.first().click();
  const messages = page.getByRole("button", { name: /^Message Person/ });
  await expect(messages).toHaveCount(1);
  await ana.button("Change Bo").click();
  await expect(messages).toHaveCount(0);
  await expect(ana.button("Message Bo")).toBeVisible();
  await ana.button("Make owner Bo").click();
  await expect(ana.button("Keep Bo as a member")).toBeFocused();
  await ana.button("Make owner Bo").click();
  await expect(ana.button("Change Bo")).toBeFocused();
  await page.setViewportSize({ width: 1200, height: 800 });
  await expect(
    page.locator(".members").getByRole("button", { name: /^Message / }),
  ).toHaveCount(199);
  await expect(
    page.locator(".members li").filter({ hasText: "You made Bo an owner." }),
  ).toHaveCount(1);
});

test("find Bo, decline, retry a refused change and confirm by keyboard", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await manyPeople(page);
  await page.getByRole("link", { name: "Members" }).press("Enter");
  const find = page.getByLabel("Find a person");
  await find.focus();
  await page.keyboard.type("bo");
  const rows = page.locator(".members > li");
  await expect(rows).toHaveCount(1);
  for (const name of [
    "Show",
    "Sort by",
    "Clear filters",
    "Message Bo",
    "Make owner Bo",
  ]) {
    await page.keyboard.press(tabKey(page));
    await expect(
      page.getByRole(
        name === "Show" || name === "Sort by" ? "combobox" : "button",
        { name, exact: true },
      ),
    ).toBeFocused();
  }
  const make = ana.button("Make owner Bo");
  const safe = ana.button("Keep Bo as a member");
  await page.keyboard.press("Enter");
  await expect(safe).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(make).toBeFocused();
  await page.route("**/members/*", refuse, { times: 1 });
  for (const attempt of [1, 2]) {
    await page.keyboard.press("Enter");
    await expect(safe).toBeFocused();
    await page.keyboard.press(`Shift+${tabKey(page)}`);
    await expect(make).toBeFocused();
    await page.keyboard.press("Enter");
    if (attempt === 1) {
      await expect(rows.getByRole("alert")).toHaveText(
        "Something went wrong here.",
      );
      await expect(rows).toContainText("Member, joined");
      await page.keyboard.press("Escape");
      await expect(make).toBeFocused();
    }
  }
  await expect(rows).toContainText("You made Bo an owner.");
  await expect(ana.button("Make member Bo")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(ana.button("Keep Bo as an owner")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(ana.button("Make member Bo")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(ana.button("Keep Bo as an owner")).toBeFocused();
  await page.keyboard.press(`Shift+${tabKey(page)}`);
  await page.keyboard.press("Enter");
  await expect(rows).toContainText("You made Bo a member.");
  await expect(make).toBeFocused();
});

async function manyPeople(page: import("@playwright/test").Page) {
  await page.route("**/workspaces/*/members", async (route) => {
    const response = await route.fetch();
    const data = await response.json();
    for (let i = 0; i < 40; i++) {
      data.members.push({
        ...data.members[0],
        role: "member",
        id: `p${i}`,
        name: `Andréa ${i}`,
      });
    }
    await route.fulfill({ response, json: data });
  });
}

test("a live join leaves the question in place and a departure closes it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const link = await ana.createInviteLink();
  const { page } = ana;
  await manyPeople(page);
  await page.getByRole("link", { name: "Members" }).click();
  const find = page.getByLabel("Find a person");
  await find.fill("REA");
  await expect(page.locator(".members li")).toHaveCount(40);
  await page.getByLabel("Show", { exact: true }).selectOption("owners");
  await expect(
    page.getByText("No people found.", { exact: true }).first(),
  ).toBeVisible();
  await ana.button("Clear filters").click();
  await expect(find).toHaveValue("");
  await expect(page.locator(".members li")).toHaveCount(42);
  await find.fill("bo");
  await ana.button("Make owner Bo").click();
  const other = await open("Abou");
  await other.joinWith(link, "Acme");
  const rows = page.locator(".members li");
  await expect(rows).toHaveCount(2);
  await expect(
    rows.first().getByRole("button", { name: "Keep Bo as a member" }),
  ).toBeFocused();
  await expect(find).toHaveValue("bo");
  await bo.page.getByRole("link", { name: "Members" }).click();
  await bo.button("Leave workspace").click();
  await bo.button("Leave workspace").click();
  await expect(ana.button("Keep Bo as a member")).toHaveCount(0);
  await expect(
    page.getByText("Bo is no longer in this workspace."),
  ).toBeVisible();
  await expect(ana.button("Message Abou")).toBeFocused();
  await expect(find).toHaveValue("bo");
  await ana.button("Clear filters").click();
  await ana.button("Remove Abou").press("Enter");
  await expect(ana.button("Keep Abou")).toBeFocused();
  await ana.button("Remove Abou").press("Enter");
  await expect(ana.button("Message Andréa 0")).toBeFocused();
  await expect(rows.nth(1)).toContainText("You removed Abou.");
});

test("a question closes when another owner was faster", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const cy = await open("Cy");
  await cy.joinWith(await ana.createInviteLink(), "Acme");
  await ana.page.getByRole("link", { name: "Members" }).click();
  // The news about her own change can come before the answer to it.
  let answer = () => {};
  const held = new Promise<void>((resolve) => {
    answer = resolve;
  });
  await ana.page.route(
    "**/members/*",
    async (route) => {
      const response = await route.fetch();
      await held;
      await route.fulfill({ response });
    },
    { times: 1 },
  );
  const rowOfCy = ana.page.locator(".members > li", { hasText: "Cy" });
  await ana.button("Make owner Cy").click();
  await ana.button("Make owner Cy").click(); // confirm
  await expect(rowOfCy.getByText("Owner", { exact: true })).toBeVisible();
  await expect(ana.button("Keep Cy as a member")).toBeVisible();
  await expect(ana.page.getByText("Cy is already an owner.")).toHaveCount(0);
  answer();
  await expect(ana.page.getByText("You made Cy an owner.")).toBeVisible();
  await cy.page.getByRole("link", { name: "Members" }).click();
  await ana.button("Make owner Bo").click();
  await cy.button("Make owner Bo").click();
  await cy.button("Make owner Bo").click(); // confirm
  await expect(ana.page.getByText("Bo is already an owner.")).toBeVisible();
  await expect(ana.button("Keep Bo as a member")).toHaveCount(0);
  await bo.page.getByRole("link", { name: "Members" }).click();
  await expect(bo.heading("Invite people")).toBeVisible();
});
