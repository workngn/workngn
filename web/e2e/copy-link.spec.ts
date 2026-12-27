import { expect, type Locator } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openMore } from "./more";
import type { Person } from "./person";
import { threadsOf } from "./thread";
import { description, startProject, title } from "./ticketing";

// Where to put pictures of the page, if somebody wants to see them.
const pictures = process.env.PICTURES;
const picture = async ({ page }: Person, name: string) => {
  if (pictures)
    await page.screenshot({
      path: `${pictures}/${name}.png`,
      animations: "disabled",
    });
};

/** Keeps what the page copies, without the clipboard of this computer. */
const catchCopies = (person: Person, refuse = false) =>
  person.page.evaluate((no) => {
    const writeText = async (text: string) => {
      if (no) throw new Error("not allowed");
      document.documentElement.dataset.copied = text;
    };
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });
  }, refuse);
const copied = ({ page }: Person) =>
  page.evaluate(() => document.documentElement.dataset.copied ?? "");

async function copyLinkOf(person: Person, row: Locator) {
  await catchCopies(person);
  await row.hover();
  await row.getByRole("button", { name: "Copy link" }).click();
  await expect(row.getByRole("button", { name: "Copied." })).toBeVisible();
  await expect(row.getByRole("status")).toHaveText("Copied.");
  return copied(person);
}

const main = ({ page }: Person) => page.getByRole("main");
const linkTo = (person: Person, name: string | RegExp) =>
  main(person).getByRole("link", { name, exact: true });

test("copy a number, commit title or branch from a ticket and its board panel", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const name = "Check café & prices!";
  const commit = `PAY-1 ${name}`;
  const branch = "pay-1-check-cafe-prices";
  await startProject(ana);
  await title(ana).fill(name);
  await ana.button("Create ticket").click();
  await expect(ana.heading(name)).toBeVisible();
  await catchCopies(ana);
  const copy = ana.button("Copy…");
  const list = page.getByRole("group", { name: "Copy", exact: true });
  await copy.click();
  await expect(list.getByRole("button")).toHaveText(["PAY-1", commit, branch]);
  await ana.button(commit).click();
  await expect(ana.button("Copied.")).toBeVisible();
  expect(await copied(ana)).toBe(commit);

  await page.goto(page.url().replace("/t/", "/board/t/"));
  await expect(ana.heading(name)).toBeVisible();
  await catchCopies(ana);
  await copy.press("Enter");
  await expect(list).toBeVisible();
  await page.keyboard.press("ArrowDown");
  await expect(ana.button("PAY-1")).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(ana.button(branch)).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(list).toBeHidden();
  await expect(copy).toBeFocused();
  await expect(ana.heading(name)).toBeVisible();
  await copy.click();
  // Something else scrolls, and the button stays where it is.
  await page.evaluate(() => document.dispatchEvent(new Event("scroll")));
  await ana.button(branch).click();
  await expect(ana.button("Copied.")).toBeFocused();
  expect(await copied(ana)).toBe(branch);

  await catchCopies(ana, true);
  await page.keyboard.press("Enter");
  await expect(list).toBeVisible();
  await ana.button("PAY-1").click();
  const field = page.getByLabel("Text to copy");
  await expect(field).toHaveValue("PAY-1");
  await expect(field).toBeFocused();
  expect(
    await field.evaluate((input: HTMLInputElement) => [
      input.selectionStart,
      input.selectionEnd,
    ]),
  ).toEqual([0, 5]);
});

test("Ana copies links to a message, a reply and a ticket, and Bo opens them", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const anas = threadsOf(ana);
  await ana.say("The price list");
  await anas.open("The price list");
  await anas.reply("Page two is new");
  await expect(anas.inThread("Page two is new")).toBeVisible();
  const reply = await copyLinkOf(ana, anas.inThread("Page two is new"));
  const message = await copyLinkOf(ana, anas.inChannel("The price list"));
  await ana.saveAll(Array.from({ length: 70 }, (_, i) => `Reply ${i}`));
  await anas.panel.getByRole("button", { name: "Close" }).click();
  await ana.saveAll(Array.from({ length: 70 }, (_, i) => `Line ${i}`));

  await startProject(ana);
  await title(ana).fill("Prices with cents");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Prices with cents")).toBeVisible();
  await catchCopies(ana);
  await ana.button("Copy link").click();
  await expect(ana.button("Copied.")).toBeVisible();
  const ticket = await copied(ana);
  expect(ticket).toBe(ana.page.url());
  await picture(ana, "ticket");
  await ana.page.getByRole("link", { name: "# general" }).click();

  await ana.say(`See ${message} and ${reply}`);
  await ana.say(`For ${ticket}, read [the plan](${message}) first`);
  await expect(linkTo(bo, "Message in # general")).toHaveCount(2);
  await expect(linkTo(bo, /^PAY-1\s*Prices with cents/)).toBeVisible();
  await expect(linkTo(bo, "the plan")).toBeVisible();
  await picture(bo, "links");

  // The message is far up, so the page has to load earlier ones.
  const bos = threadsOf(bo);
  await linkTo(bo, "Message in # general").first().click();
  await expect(bos.inChannel("The price list")).toBeFocused();
  await expect(bos.inChannel("The price list")).toBeInViewport();
  expect(bo.page.url()).toBe(message);
  expect(bo.page.context().pages()).toHaveLength(1);

  // Closing a thread that was opened from there doesn't jump there again.
  await bo.page.goBack();
  await linkTo(bo, "Message in # general").nth(1).click();
  await expect(bos.inThread("Page two is new")).toBeFocused();
  await expect(bos.inThread("Page two is new")).toBeInViewport();
  // The same thread is open, and another link leads to its first message.
  await bos.panel.getByRole("button", { name: "Close" }).click();
  await expect(bos.panel).toBeHidden();

  await linkTo(bo, /^PAY-1/).click();
  await expect(bo.heading("Prices with cents")).toBeVisible();
  expect(bo.page.url()).toBe(ticket);

  // On the board, the open ticket has the same link.
  await bo.page.goto(ticket.replace("/t/", "/board/t/"));
  await catchCopies(bo);
  await bo.button("Copy link").click();
  await expect(bo.button("Copied.")).toBeVisible();
  expect(await copied(bo)).toBe(ticket);
  await picture(bo, "board");

  // Somebody who has to sign in first still gets there.
  await bo.page.context().clearCookies();
  await bo.page.goto(reply);
  await bo.page.getByLabel("Email").fill("bo@example.com");
  await bo.page.getByLabel("Password").fill("some other random words");
  await bo.button("Sign in").click();
  await expect(bos.inThread("Page two is new")).toBeFocused();
  expect(bo.page.url()).toBe(reply);
});

test("beside the board, news about the connection never covers Copy link or Close", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  let online = true;
  await page.route("**/api/v1/health", (route) =>
    online ? route.fallback() : route.abort(),
  );
  await startProject(ana);
  await title(ana).fill("Prices with cents");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Prices with cents")).toBeVisible();
  const beside = page.url().replace("/t/", "/board/t/");
  const news = page.locator('main > [role="status"]');
  for (const width of [1280, 375]) {
    await page.setViewportSize({ width, height: 800 });
    for (const working of [true, false]) {
      online = true;
      await page.goto(beside);
      await expect(ana.heading("Prices with cents")).toBeVisible();
      await catchCopies(ana);
      online = working;
      if (working) await expect(news).toBeEmpty();
      else {
        await expect(news).toContainText("Trying again");
        const low = await news.locator("p").boundingBox();
        for (const name of ["Copy link", "Close"]) {
          const box = await ana.button(name).boundingBox();
          expect(box?.y).toBeGreaterThanOrEqual(
            (low?.y ?? 0) + (low?.height ?? 0),
          );
        }
      }
      await ana.button("Copy link").click();
      await expect(ana.button("Copied.")).toBeVisible();
      await expect(
        page.getByRole("status").filter({ hasText: "Copied." }),
      ).toHaveCount(1);
      await ana.button("Close").click();
      await expect(ana.heading("Prices with cents")).toHaveCount(0);
    }
  }
});

test("Cem reads only the address of what he can't see, as if it didn't exist", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const cem = await open("Cem");
  await cem.joinWith(await ana.createInviteLink(), "Acme");
  const { page } = ana;
  await page.getByRole("link", { name: "All channels" }).click();
  await ana.button("Create channel").click();
  await page.getByLabel("Name").fill("shop");
  await ana.button("Create channel").click();
  const box = page.getByRole("textbox", { name: "Message #shop" });
  for (const text of ["We raise the prices", "A mistake"]) {
    await box.fill(text);
    await box.press("Enter");
  }
  const secret = await copyLinkOf(ana, ana.message("We raise the prices"));
  const mistake = await copyLinkOf(ana, ana.message("A mistake"));
  const unknown = secret.replace(/.{12}$/, "000000000000");
  await page.getByRole("link", { name: "# general" }).click();
  await ana.say(`Read ${secret}`);
  await ana.say(`Not ${mistake}`);
  await ana.say(`Nowhere ${unknown}`);
  await expect(linkTo(cem, "Message in # shop")).toHaveCount(2);
  await expect(linkTo(cem, unknown)).toBeVisible();

  // A deleted one says so, and opening it stands in the channel.
  await page
    .getByRole("navigation")
    .getByRole("link", { name: "# shop" })
    .click();
  const wrong = ana.message("A mistake");
  await wrong.hover();
  await wrong.getByRole("button", { name: "Delete" }).click();
  await ana.button("Delete message").click();
  await expect(linkTo(cem, "Message in # shop")).toHaveCount(1);
  await linkTo(cem, "Message deleted").click();
  await expect(cem.heading("# shop")).toBeVisible();
  await expect(main(cem).getByText("Message deleted")).toBeInViewport();
  await picture(cem, "deleted");
  await cem.page.goto(unknown);
  await expect(
    main(cem).getByText("This message doesn't exist, or it was deleted."),
  ).toBeInViewport();
  await cem.page.getByRole("link", { name: "# general" }).click();
  await expect(linkTo(cem, "Message in # shop")).toBeVisible();

  // The channel becomes private, without Cem and Bo.
  await page.getByRole("link", { name: "Show people" }).click();
  await ana.button("Make channel private").click();
  await ana.button("Make channel private").click(); // the question
  for (const person of [cem, bo]) {
    for (const reload of [false, true]) {
      if (reload) await person.page.reload();
      for (const address of [secret, mistake, unknown])
        await expect(linkTo(person, address)).toBeVisible();
      await expect(main(person).getByText("# shop")).toHaveCount(0);
      await expect(main(person).getByText("Message deleted")).toHaveCount(0);
    }
  }
  await picture(cem, "cem");
  await linkTo(cem, secret).click();
  await expect(cem.heading("This channel doesn't exist")).toBeVisible();
  const said = await main(cem).innerText();
  await cem.page.goto(
    unknown.replace(/\/c\/[^?]+/, `/c/${crypto.randomUUID()}`),
  );
  await expect(main(cem)).toHaveText(said.replace(/\s+/g, " ").trim(), {
    useInnerText: true,
  });
  await page.getByRole("link", { name: "# general" }).click();
  await expect(linkTo(ana, "Message in # shop")).toBeVisible();
});

test("a link to a direct message has no names, and works only for its people", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const cem = await open("Cem");
  await cem.joinWith(await ana.createInviteLink(), "Acme");
  const [, workspace] = /\/w\/([^/]+)/.exec(ana.page.url()) ?? [];
  const { members } = await ana.ask("GET", `/workspaces/${workspace}/members`);
  const { id } = await ana.ask(
    "POST",
    `/workspaces/${workspace}/direct-messages`,
    {
      people: [members.find((one: { name: string }) => one.name === "Bo").id],
    },
  );
  // The conversation is only listed once it has a message.
  await ana.ask("POST", `/workspaces/${workspace}/channels/${id}/messages`, {
    id: crypto.randomUUID(),
    text: "Lunch at one?",
  });
  await ana.page.goto(`/w/${workspace}/c/${id}`);
  const link = await copyLinkOf(ana, ana.message("Lunch at one?"));
  await ana.page.getByRole("link", { name: "# general" }).click();
  await ana.say(`Bo, see ${link}`);
  await expect(linkTo(cem, link)).toBeVisible();
  await linkTo(bo, "Direct message").click();
  await expect(bo.message("Lunch at one?")).toBeFocused();
});

test("on a phone, and in a browser that refuses to copy", async ({ open }) => {
  const { ana } = await startTeam(open);
  await ana.say("The price list");
  const phone = await open("Ana", { phone: true });
  await phone.signIn("a few random words");
  const row = phone.message("The price list");
  await openMore(row);
  await catchCopies(phone);
  await row.getByRole("button", { name: "Copy link" }).tap();
  await expect(row.getByRole("button", { name: "Copied." })).toBeVisible();
  await picture(phone, "phone");
  const link = await copied(phone);

  await catchCopies(phone, true);
  await row.getByRole("button", { name: /^Cop/ }).tap();
  const field = phone.page.getByLabel("Link to this message");
  await expect(field).toHaveValue(link);
  await expect(field).toBeFocused();
  expect(await phone.page.evaluate(() => String(getSelection()))).toBe(link);
  await expect(row.getByRole("alert")).toContainText("blocked copying");
  await picture(phone, "refused");
  await row.getByRole("button", { name: "Close" }).tap();
  await expect(field).toHaveCount(0);
});

test("a linked reply keeps focus when the channel loads later", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Plans");
  const thread = threadsOf(ana);
  await thread.open("Plans");
  await thread.reply("Start here");
  await ana.hasSentAll();
  const link = await copyLinkOf(ana, thread.inThread("Start here"));
  let release = () => {};
  const held = new Promise<void>((go) => {
    release = go;
  });
  await bo.page.route("**/channels/*/messages", async (route) => {
    await held;
    await route.continue();
  });
  const other = threadsOf(bo);
  try {
    await bo.page.goto(link);
    await expect(other.inThread("Start here")).toBeFocused();
    await expect(other.inChannel("Plans")).toHaveCount(0);
  } finally {
    release();
  }
  await expect(other.inChannel("Plans")).toBeVisible();
  await expect(other.inThread("Start here")).toBeFocused();
  await expect(other.inThread("Start here")).toBeInViewport();
});

test("old Mac links open here and new invitations use this address", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const here = new URL(page.url());
  await ana.say("The plan from the Mac");
  const row = threadsOf(ana).inChannel("The plan from the Mac");
  await expect(row).toBeVisible();
  const copiedHere = await copyLinkOf(ana, row);
  const old = copiedHere.replace(here.origin, "http://127.0.0.1:8470");
  await ana.say(old);
  const link = linkTo(ana, "Message in # general");
  await expect(link).toBeVisible();
  await link.click();
  await expect(row).toBeFocused();
  await expect(page).toHaveURL(copiedHere);
  await ana.writeBox.fill("Still a draft");
  const invite = await ana.createInviteLink();
  expect(new URL(invite).origin).toBe(here.origin);
  await expect(ana.writeBox).toHaveValue("Still a draft");
});

test("review a ticket before copying it for Claude Code or Codex", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const details = "Only for the team\nCheck Friday’s totals.";
  await startProject(ana);
  await title(ana).fill("Check café prices");
  await description(ana).fill(details);
  await ana.button("Create ticket").click();
  await expect(ana.heading("Check café prices")).toBeVisible();
  const link = page.url();
  const start = ana.button("Copy for Claude Code or Codex…");
  const field = page.getByLabel("Text to copy", { exact: true });
  const add = ana.button("Add saved description");
  const copy = ana.button("Copy text");
  const close = ana.button("Close preview");
  const initial =
    "Review this ticket in the current project. Suggest a plan before making changes.\n\nPAY-1 Check café prices";
  for (const panel of [false, true]) {
    if (panel) {
      await page.setViewportSize({ width: 375, height: 780 });
      await page.goto(link.replace("/t/", "/board/t/"));
    }
    await catchCopies(ana);
    await start.press("Enter");
    await expect(close).toBeFocused();
    await expect(field).toHaveValue(initial);
    await expect(add).toBeVisible();
    await expect(page.getByText(/Workngn only copies text/)).toBeInViewport({
      ratio: 1,
    });
    await expect(close).toBeInViewport({ ratio: 1 });
    await picture(ana, panel ? "handoff-narrow" : "handoff-wide");
    const separate = page.getByText("Work in a separate Git checkout", {
      exact: true,
    });
    const commands = page
      .locator("details")
      .filter({ has: separate })
      .locator("code");
    await expect(separate).toBeVisible();
    await expect(commands.first()).toBeHidden();
    await field.fill("Review PAY-1 $(echo hello)");
    await separate.press("Enter");
    await expect(commands).toHaveText([
      "claude --worktree",
      "codex --worktree",
    ]);
    await expect(commands.last()).toBeVisible();
    await expect(field).toHaveValue("Review PAY-1 $(echo hello)");
    expect(await copied(ana)).toBe("");
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    ).toBe(true);
    await picture(ana, panel ? "worktree-narrow" : "worktree-wide");
    await separate.press("Enter");
    await expect(commands.first()).toBeHidden();
    await close.press("Escape");
    await expect(start).toBeFocused();
    expect(await copied(ana)).toBe("");
    await start.press("Enter");
    await copy.press("Enter");
    await expect(
      page.getByRole("status").filter({ hasText: "Copied." }),
    ).toBeVisible();
    expect(await copied(ana)).toBe(initial);
    await field.fill(" ");
    await expect(copy).toBeDisabled();
    await field.fill("Review PAY-1");
    await add.press("Enter");
    await expect(field).toBeFocused();
    const full = `Review PAY-1\n\n${details}`;
    await expect(field).toHaveValue(full);
    expect(await copied(ana)).toBe(initial);
    await catchCopies(ana, true);
    await copy.click();
    await expect(field).toBeFocused();
    expect(
      await field.evaluate((node: HTMLTextAreaElement) => [
        node.selectionStart,
        node.selectionEnd,
      ]),
    ).toEqual([0, full.length]);
    await field.fill("Review PAY-1\nCheck Friday’s totals.");
    await catchCopies(ana);
    await copy.click();
    expect(await copied(ana)).toBe("Review PAY-1\nCheck Friday’s totals.");
    await close.click();
    await expect(start).toBeFocused();
    await start.click();
    await expect(field).toHaveValue(initial);
    await field.press("Escape");
    await expect(start).toBeFocused();
    expect(page.context().pages()).toHaveLength(1);
  }
});
