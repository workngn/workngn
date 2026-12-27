import { expect } from "@playwright/test";
import { type Open, startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { refuse } from "./refusal";

/** What someone does and sees in direct messages. "names" are the others in one. */
function directOf({ page, button, heading }: Person) {
  const all = page
    .getByRole("navigation", { name: "Direct messages" })
    .getByRole("link", { name: "All direct messages" });
  const choice = page.getByRole("combobox", { name: "Write to" });
  const box = (names: string) =>
    page.getByRole("textbox", { name: `Message ${names}`, exact: true });
  return {
    choice,
    box,
    link: (names: string) =>
      page
        .getByRole("navigation")
        .getByRole("link", { name: new RegExp(`^${names}\\b`) }),
    async start(...names: string[]) {
      await openMenu(page);
      await all.click();
      await button("New message").click();
      for (const name of names) {
        await choice.fill(name);
        await choice.press("Enter");
        await expect(button(`Remove ${name}`)).toBeVisible();
      }
      await button("Start conversation").click();
      await expect(heading(names.join(", "))).toBeVisible();
      await expect(box(names.join(", "))).toBeFocused();
    },
    async write(names: string, text: string) {
      await box(names).fill(text);
      await button("Send").click(); // on a phone, Return starts a new line
    },
  };
}

/** What stands below, the box to write in or why nobody can write, covers no message. */
async function expectLastMessageAboveBelow({ page }: Person) {
  const { bottom, top } = await page.evaluate(() => ({
    bottom: [...document.querySelectorAll(".message .text")]
      .at(-1)
      ?.getBoundingClientRect().bottom,
    top: document.querySelector(".below")?.getBoundingClientRect().top,
  }));
  expect(bottom).toBeLessThanOrEqual(top ?? 0);
}

/** Ana and Bo, and Cy who only came to join. */
async function startThree(open: Open) {
  const { ana, bo } = await startTeam(open);
  const cy = await open("Cy");
  await cy.joinWith(await ana.createInviteLink(), "Acme");
  return { ana, bo, cy };
}

test("Ana writes to Bo, who answers, and nobody else sees it", async ({
  open,
}) => {
  const { ana, bo, cy } = await startThree(open);
  const [anas, bos, cys] = [directOf(ana), directOf(bo), directOf(cy)];
  await anas.start("Bo");
  await ana.page.reload(); // it has no message yet, and stays open all the same
  await expect(ana.heading("Bo")).toBeVisible();
  await expect(bos.link("Ana")).toHaveCount(0);

  await anas.write("Bo", "Do you have a minute?");
  await ana.sees("Do you have a minute?");
  await expect(anas.link("Bo")).toBeVisible();
  await expect(bos.link("Ana")).toHaveAccessibleName(/new/i);
  await bo.page.getByRole("link", { name: /^Inbox 1/ }).click();
  await expect(bo.page.getByRole("list", { name: "Your inbox" })).toContainText(
    /Ana\s*wrote to you/,
  );
  await bos.link("Ana").click();
  await bo.sees("Do you have a minute?");
  await expect(bos.link("Ana")).not.toHaveAccessibleName(/new/i);
  await expect(
    bo.page.getByRole("link", { name: "Inbox", exact: true }),
  ).toBeVisible();
  await bos.write("Ana", "Sure.");
  await ana.sees("Sure.");

  await expect(cys.link("Ana")).toHaveCount(0);
  await cy.page.goto(new URL(ana.page.url()).pathname);
  await expect(cy.heading("This channel doesn't exist")).toBeVisible();
});

test("a group: choosing people, a thread, and the same people again", async ({
  open,
}) => {
  const { ana, bo } = await startThree(open);
  const [anas, bos] = [directOf(ana), directOf(bo)];
  await ana.page.getByRole("link", { name: "All direct messages" }).click();
  await ana.button("New message").click();
  await ana.button("Start conversation").click();
  await expect(ana.page.getByText("Choose at least one person.")).toBeVisible();
  await expect(anas.choice).toBeFocused();
  // Whoever types a name and doesn't pick it would think that Cy is in it too.
  await anas.choice.fill("Bo");
  await anas.choice.press("Enter");
  await anas.choice.fill("Cy");
  await ana.button("Start conversation").click();
  await expect(
    ana.page.getByText('Choose "Cy" from the list, or clear the field.'),
  ).toBeVisible();
  await expect(anas.choice).toBeFocused();
  await anas.choice.click();
  await ana.page.getByRole("option", { name: "Cy" }).click();
  await ana.button("Start conversation").click();
  await expect(ana.heading("Bo, Cy")).toBeVisible();
  const address = ana.page.url();
  await anas.write("Bo, Cy", "Lunch?");
  await bos.link("Ana, Cy").click();
  await bo.message("Lunch?").hover();
  await bo.page.getByRole("link", { name: "Reply", exact: true }).click();
  await bo.page.getByRole("link", { name: "# general" }).waitFor();
  await bo.page.getByRole("textbox", { name: "Reply" }).fill("At one.");
  await bo.page.keyboard.press("Enter");
  await ana.page.getByRole("link", { name: "# general" }).click();
  await ana.page
    .getByRole("link", {
      name: "New replies in a thread with Bo, Cy",
      exact: true,
    })
    .click();
  await expect(
    ana.page.getByRole("complementary", { name: "Thread with Bo, Cy" }),
  ).toContainText("At one.");
  await anas.start("Bo", "Cy");
  expect(ana.page.url()).toBe(address);
});

test("a conversation closes when someone in it is removed", async ({
  open,
}) => {
  const { ana, bo, cy } = await startThree(open);
  const [anas, bos] = [directOf(ana), directOf(bo)];
  await bos.start("Ana", "Cy");
  await bos.write("Ana, Cy", "Hello you two");
  await expect(anas.link("Bo, Cy")).toBeVisible();
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.button("Remove Cy").click();
  await ana.button("Remove Cy").click(); // the question
  await expect(ana.page.getByText("You removed Cy.")).toBeVisible();

  await expect(
    bo.page.getByText("Someone here isn't in this workspace any more"),
  ).toBeVisible();
  await expect(bos.box("Ana, Cy")).toHaveCount(0);
  await bo.sees("Hello you two");
  await expect(bos.link("Ana, Cy")).toContainText("Closed");
  await expect(cy.page.getByText("Hello you two")).toHaveCount(0);
});

test("a conversation whose only message is deleted looks empty", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const [anas, bos] = [directOf(ana), directOf(bo)];
  await anas.start("Bo");
  await anas.write("Bo", "Oops");
  await bos.link("Ana").click();
  await bo.sees("Oops");
  await ana.message("Oops").hover();
  await ana.message("Oops").getByRole("button", { name: "Delete" }).click();
  await ana.button("Delete message").click();
  await expect(bo.heading("No messages yet")).toBeVisible();
  await expect(bos.link("Ana")).toBeVisible();
  await expect(bos.box("Ana")).toBeVisible();
});

test("many names fit on a phone", async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const long = await open("Maximiliana-Alexandrina-Wolfeschlegelstein");
  await long.joinWith(await ana.createInviteLink(), "Acme");
  await directOf(bo).start("Ana", long.name);
  await directOf(bo).write(`Ana, ${long.name}`, "Lunch?");
  await bo.sees("Lunch?");
  await openMenu(bo.page);
  await expect(directOf(bo).link("Ana")).toBeVisible();
  await expect(bo.page.locator(".w-phone-place")).toHaveText(
    `Ana, ${long.name}`,
  );
  await bo.page.keyboard.press("Escape");
  await expectLastMessageAboveBelow(bo);
  const tooWide = await bo.page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth,
  );
  expect(tooWide, "pixels that stick out at the side").toBeLessThanOrEqual(0);

  await openMenu(ana.page);
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.button(`Remove ${long.name}`).click();
  await ana.button(`Remove ${long.name}`).click(); // the question
  await expect(
    bo.page.getByText("Someone here isn't in this workspace any more"),
  ).toBeVisible();
  await expectLastMessageAboveBelow(bo);
});

test("retry and discard return to the direct message box", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const direct = directOf(ana);
  await direct.start("Bo");
  await ana.page.route(/\/messages$/, (route) =>
    route.request().method() === "POST" ? route.abort() : route.continue(),
  );
  await direct.write("Bo", "Lunch?");
  for (const name of ["Try again", "Discard"]) {
    await ana.button(name).press("Enter");
    if (name === "Discard") await ana.button("Discard message").press("Enter");
    await expect(direct.box("Bo")).toBeFocused();
  }
});

test("Bo writes to Ana from Members on a phone", { tag: "@webkit" }, async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await openMenu(bo.page);
  await bo.page.getByRole("link", { name: "Members" }).tap();
  await bo.button("Actions for Ana").tap();
  await bo.button("Message Ana").tap();
  await expect(bo.heading("Ana")).toBeVisible();
  await expect(bo.page.getByRole("button", { name: /^Menu/ })).toHaveAttribute(
    "aria-expanded",
    "false",
  );
  const link = directOf(ana).link("Bo");
  await expect(link).toHaveCount(0);
  await directOf(bo).write("Ana", "Thanks for inviting me.");
  await expect(link).toHaveAccessibleName(/new/i);
  await link.click();
  await ana.sees("Thanks for inviting me.");
});

test("Ana can retry from Show people and continue the same conversation", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const direct = directOf(ana);
  await direct.start("Bo");
  await direct.write("Bo", "See you at noon.");
  await ana.hasSentAll();
  const address = page.url();
  await page.getByRole("link", { name: "# general" }).click();
  await page.getByRole("link", { name: "Show people" }).click();
  const button = ana.button("Message Bo");
  const row = page.getByRole("listitem").filter({ has: button });
  let attempts = 0;
  let release = () => {};
  const waiting = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route("**/direct-messages", async (route) => {
    if (route.request().method() !== "POST" || ++attempts > 1)
      return route.continue();
    await waiting;
    await refuse(route);
  });
  await button.press("Enter");
  await expect(button).toBeDisabled();
  await button.press("Enter");
  release();
  await expect(row.getByRole("alert")).toHaveText("Something went wrong here.");
  expect(attempts).toBe(1);
  await button.press("Enter");
  await expect(direct.box("Bo")).toBeFocused();
  await expect(page).toHaveURL(address);
  await ana.sees("See you at noon.");
  expect(attempts).toBe(2);
});

test("an open direct message waits for the window to have focus", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const from = directOf(ana);
  const link = directOf(bo).link("Ana");
  await from.start("Bo");
  await from.write("Bo", "Ready?");
  await link.click();
  await bo.sees("Ready?");
  await expect(link).not.toHaveAccessibleName(/new/i);
  await bo.page.evaluate(() => {
    document.hasFocus = () => false;
    window.dispatchEvent(new Event("blur"));
  });
  await from.write("Bo", "Here it is");
  await bo.sees("Here it is");
  await expect(link).toHaveAccessibleName(/new/i);
  await bo.page.evaluate(() => {
    document.hasFocus = () => true;
    window.dispatchEvent(new Event("focus"));
  });
  await expect(link).not.toHaveAccessibleName(/new/i);
});

test("Escape closes the list of people and keeps the typed name", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await openMenu(page);
  await page.getByRole("link", { name: "All direct messages" }).click();
  await ana.button("New message").click();
  const { choice } = directOf(ana);
  await choice.fill("Bo");
  const list = page.getByRole("listbox", { name: "Write to" });
  await expect(list).toBeVisible();
  await expect(choice).toHaveAttribute("aria-expanded", "true");
  const id = await list.evaluate((node) => node.id);
  await expect(choice).toHaveAttribute("aria-controls", id);
  await choice.press("Escape");
  await expect(list).toHaveCount(0);
  await expect(choice).toHaveAttribute("aria-expanded", "false");
  await expect(choice).not.toHaveAttribute("aria-controls");
  await expect(choice).not.toHaveAttribute("aria-activedescendant");
  await expect(choice).toHaveValue("Bo");
  await expect(choice).toBeFocused();
});

test("a draft waits for a member to return, even before the first message", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const cem = await open("Cem");
  await cem.joinWith(await ana.createInviteLink(), "Acme");
  const direct = directOf(bo);
  await direct.start("Ana", "Cem");
  const box = direct.box("Ana, Cem");
  await box.fill("Still here?");
  await bo.page.reload();
  await expect(box).toHaveValue("Still here?");
  await expect(directOf(cem).link("Ana, Bo")).toHaveCount(0);
  await expect(directOf(ana).link("Bo, Cem")).toHaveCount(0);
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.button("Remove Cem").press("Enter");
  await ana.button("Remove Cem").press("Enter");
  await expect(
    bo.page.getByText(/isn't in this workspace any more/),
  ).toBeVisible();
  await expect(box).toHaveCount(0);
  await expect(bo.page.getByLabel("Your unfinished reply")).toHaveValue(
    "Still here?",
  );
  await cem.page.goto(await ana.createInviteLink());
  await cem.button("Join Acme").press("Enter");
  await expect(box).toHaveValue("Still here?");
  await expect(directOf(ana).link("Bo, Cem")).toHaveCount(0);
  await box.press("Enter");
  await expect(directOf(ana).link("Bo, Cem")).toHaveAccessibleName(/new/i);
  await expect(directOf(cem).link("Ana, Bo")).toHaveAccessibleName(/new/i);
});

test("Bo's first visit has one inbox row for two direct messages", async ({
  open,
}) => {
  const ana = await open("Ana");
  const bo = await open("Bo");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const general = new URL(ana.page.url()).pathname;
  const acme = `/workspaces/${general.split("/")[2]}`;
  const invite = await ana.ask("POST", `${acme}/invitations`);
  await bo.createAccount({ invitation: invite.code });
  const direct = directOf(ana);
  await direct.start("Bo");
  await direct.write("Bo", "Hello");
  await direct.write("Bo", "Are you there?");
  await ana.hasSentAll();
  await bo.arriveAt(general);
  const link = directOf(bo).link("Ana");
  await expect(link).toHaveAccessibleName(/new/i);
  await bo.page
    .getByRole("link", { name: "Inbox 1 waiting for you" })
    .press("Enter");
  const inbox = bo.page.getByRole("list", { name: "Your inbox" });
  await expect(inbox).toContainText("2 messages");
  await expect(inbox).toContainText("Are you there?");
  await link.press("Enter");
  await bo.sees("Hello");
  await bo.sees("Are you there?");
  await expect(link).not.toHaveAccessibleName(/new/i);
  await expect(
    bo.page.getByRole("link", { name: "Inbox", exact: true }),
  ).toBeVisible();
});

test("a picture and a ticket link stay in the pair when Ana starts a group", async ({
  open,
}) => {
  const { choose } = await import("./choosing");
  const { startProject, title } = await import("./ticketing");
  const { ana, bo, cy } = await startThree(open);
  await startProject(ana);
  await title(ana).fill("Fix the receipt");
  await ana.button("Create ticket").click();
  const pair = directOf(ana);
  await pair.start("Bo");
  const address = new URL(ana.page.url()).pathname;
  await choose(ana, [
    {
      name: "receipt.png",
      mimeType: "image/png",
      buffer: await ana.page.screenshot(),
    },
  ]);
  const files = ana.page.getByRole("list", { name: "Files of this message" });
  await expect(files).toContainText("receipt.png");
  await expect(files.getByRole("progressbar")).toHaveCount(0);
  await expect(ana.button("Send")).toBeEnabled();
  await ana.button("Send").press("Enter");
  const other = directOf(bo);
  await other.link("Ana").press("Enter");
  const picture = bo.page.getByRole("img", { name: "receipt.png" });
  await expect(picture).toBeVisible();
  await other.write("Ana", "See PAY-1");
  const link = ana.page.getByRole("link", { name: /PAY-1/ });
  await expect(link).toBeVisible();
  await pair.start("Bo", "Cy");
  await pair.write("Bo, Cy", "Can we meet?");
  await directOf(cy).link("Ana, Bo").press("Enter");
  await cy.sees("Can we meet?");
  await expect(cy.page.getByRole("img", { name: "receipt.png" })).toHaveCount(
    0,
  );
  await expect(cy.page.getByRole("link", { name: /PAY-1/ })).toHaveCount(0);
  await pair
    .link("Bo")
    .and(ana.page.locator(`a[href="${address}"]`))
    .press("Enter");
  await expect(link).toBeVisible();
});

test("Bo can tell which Ana wrote before opening the conversation", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const from = directOf(ana);
  await from.start("Bo");
  await from.write("Bo", "Lunch tomorrow?");
  await ana.sees("Lunch tomorrow?");
  const { page } = bo;
  await expect(directOf(bo).link("Ana")).toBeVisible();
  await page.route("**/members", async (route) => {
    const response = await route.fetch();
    const { members } = await response.json();
    const first = members.find(
      (person: { name: string }) => person.name === "Ana",
    );
    first.joinedAt = "2020-01-02T12:00:00Z";
    members.push({
      ...first,
      id: "other-ana",
      joinedAt: "2021-03-04T12:00:00Z",
    });
    await route.fulfill({ response, json: { members } });
  });
  await page.reload();
  const name = /Ana \(joined [^)]+2020[^)]*\)/;
  const link = page
    .getByRole("navigation", { name: "Direct messages" })
    .getByRole("link", { name });
  await expect(link).toBeVisible();
  await expect(link).toContainText(name);
  expect(await link.evaluate((row) => row.scrollWidth <= row.clientWidth)).toBe(
    true,
  );
  await page.getByRole("link", { name: /^Inbox 1/ }).press("Enter");
  await expect(page.getByRole("list", { name: "Your inbox" })).toContainText(
    name,
  );
  await bo.button("Jump to…").press("Enter");
  const jump = page.getByRole("dialog", { name: "Jump to" });
  await jump.getByRole("combobox").fill("ana");
  await expect(jump.getByRole("option", { name })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(jump).toBeHidden();
  const field = page
    .getByRole("banner")
    .getByRole("searchbox", { name: "Search" });
  await field.fill("Lunch");
  await field.press("Enter");
  await expect(bo.heading("Search")).toBeVisible();
  await expect(
    page.getByRole("list", { name: "Messages", exact: true }),
  ).toContainText(name);
});
