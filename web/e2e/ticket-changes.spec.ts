import { expect, type Route } from "@playwright/test";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { signIn, signOut } from "./signing";
import {
  description,
  main,
  openProject,
  startProject,
  title,
  ways,
} from "./ticketing";

const status = (person: Person) => person.page.getByLabel("Status");
const priority = (person: Person) => person.page.getByLabel("Priority");
const assignee = (person: Person) => person.page.getByLabel("Assignee");
const edit = (person: Person) => person.button("Edit title and description");
const lines = (person: Person) =>
  person.page.locator("details", { hasText: "History" }).getByRole("listitem");
const conflict = (person: Person) =>
  person.page.getByText("Someone else changed the description");

/** Ana and Bo both look at the ticket PAY-1. */
async function openTicket(ana: Person, bo: Person) {
  await startProject(ana);
  await title(ana).fill("Paying fails");
  await description(ana).fill("Only with old cards");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await expect(bo.heading("Paying fails")).toBeVisible();
}

test("Ana and Bo change every field, and both see it and who did it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  await bo.page.getByText("History").click();
  await expect(main(bo)).toContainText("Nobody has changed this ticket.");

  await status(bo).selectOption("In progress");
  await expect(status(ana)).toHaveValue("in_progress");
  await priority(ana).selectOption("Urgent");
  await expect(priority(bo)).toHaveValue("urgent");
  await expect(status(bo)).toHaveValue("in_progress");
  await assignee(ana).selectOption("Bo");
  await expect(assignee(bo).locator("option:checked")).toHaveText("Bo");
  await assignee(bo).selectOption("Nobody");
  await expect(assignee(ana)).toHaveValue("");

  // Each one changes another text at the same time, and both are kept.
  await edit(ana).click();
  await edit(bo).click();
  await title(ana).fill("Paying is slow");
  await description(bo).fill("Only with **blue** cards");
  await ana.button("Save changes").click();
  await expect(ana.heading("Paying is slow")).toBeVisible();
  await expect(title(bo)).toHaveValue("Paying is slow");
  await bo.button("Save changes").click();
  await expect(main(ana).locator("strong", { hasText: "blue" })).toBeVisible();
  await expect(ana.heading("Paying is slow")).toBeVisible();

  await expect(lines(bo)).toHaveText([
    /^Bo changed the description\. /,
    /^Ana changed the title from “Paying fails” to “Paying is slow”\. /,
    /^Bo changed the assignee from Bo to Nobody\. /,
    /^Ana changed the assignee from Nobody to Bo\. /,
    /^Ana changed the priority from None to Urgent\. /,
    /^Bo changed the status from Todo to In progress\. /,
  ]);
  await openProject(ana);
  await expect(main(ana).getByRole("listitem")).toHaveText([
    /PAY-1 Paying is slow.*In progress/,
  ]);
});

test("two people write a description, and nobody's text is lost", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  await edit(bo).click();
  await description(bo).fill("Bo's text");
  const change = async (text: string) => {
    await edit(ana).click();
    await description(ana).fill(text);
    await ana.button("Save changes").click();
    await expect(edit(ana)).toBeVisible();
  };
  await change("Ana's text");

  // Bo hears it while writing, and sees both.
  await expect(conflict(bo)).toBeVisible();
  await expect(main(bo)).toContainText("Ana's text");
  const mine = bo.page.getByLabel("Your description");
  await expect(mine).toHaveValue("Bo's text");
  await mine.fill("Bo's text, and Ana's");
  await expect(conflict(bo)).toBeVisible();
  await bo.button("Keep mine").click();
  await expect(conflict(bo)).toHaveCount(0);
  await expect(description(bo)).toBeFocused();
  await bo.button("Save changes").click();
  await expect(main(ana)).toContainText("Bo's text, and Ana's");

  // The next time Bo takes the other one.
  await edit(bo).click();
  await description(bo).fill("Something else");
  await change("Ana's last word");
  await bo.button("Use the new one").click();
  await expect(description(bo)).toHaveValue("Ana's last word");
  await bo.button("Cancel").click();
  await expect(edit(bo)).toBeFocused();
});

test("the server refuses a description over one that Bo hasn't seen", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  // Bo's page doesn't hear any news.
  await bo.page.routeWebSocket(/\/live/, (page) => {
    page.connectToServer().onMessage(() => {});
  });
  await bo.page.reload();
  await edit(bo).click();
  await description(bo).fill("Bo's text");
  await edit(ana).click();
  await description(ana).fill("Ana's text");
  await ana.button("Save changes").click();
  await expect(edit(ana)).toBeVisible();
  await expect(conflict(bo)).toHaveCount(0);
  await bo.button("Save changes").click();
  await expect(conflict(bo)).toBeVisible();
  await expect(main(bo)).toContainText("Ana's text");
  await expect(bo.page.getByLabel("Your description")).toHaveValue("Bo's text");
  await expect(main(ana)).toContainText("Ana's text");
});

const onlyChanges = (person: Person, answer: (route: Route) => unknown) =>
  person.page.route(/\/tickets\/[^/]+$/, async (route: Route) => {
    if (route.request().method() !== "PATCH") return route.fallback();
    await answer(route);
  });

test("the last of two quick choices wins, and a failed one goes back", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  let running = 0;
  let most = 0;
  const sent: unknown[] = [];
  let release!: () => void;
  const choicesMade = new Promise<void>((done) => {
    release = done;
  });
  await onlyChanges(ana, async (route) => {
    most = Math.max(most, ++running);
    sent.push(route.request().postDataJSON());
    const first = sent.length === 1;
    const response = await route.fetch();
    if (first) await choicesMade;
    running--;
    await route.fulfill({ response });
  });
  try {
    await status(ana).selectOption("Done");
    await expect(status(bo)).toHaveValue("done");
    await status(ana).selectOption("In review");
    await status(ana).selectOption("Backlog");
    await expect(status(ana)).toHaveValue("backlog");
  } finally {
    release();
  }
  await expect.poll(() => sent.length).toBe(2);
  await expect(status(bo)).toHaveValue("backlog");
  await expect.poll(() => running).toBe(0);
  await expect(status(ana)).toHaveValue("backlog");
  expect(sent).toEqual([{ status: "done" }, { status: "backlog" }]);
  expect(most).toBe(1);

  await ana.page.unrouteAll({ behavior: "wait" });
  await onlyChanges(ana, (route) => route.abort());
  await priority(ana).selectOption("High");
  await expect(ana.page.getByRole("alert")).toContainText(
    "High may have been saved",
  );
  await expect(priority(ana)).toHaveValue("none");
});

test("an unsaved description waits for Bo, also while Ana uses the browser", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  await edit(bo).click();
  await description(bo).fill("Bo's text");
  await ways(bo, "Channels").getByRole("link", { name: "# general" }).click();
  await expect(bo.heading("# general")).toBeVisible();
  const back = async () => {
    await openProject(bo);
    await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
    await expect(thread(bo)).toBeVisible();
  };
  await back();
  await expect(description(bo)).toHaveValue("Bo's text");

  const look = () =>
    bo.page.evaluate(() => window.dispatchEvent(new Event("focus")));
  const other = await bo.page.context().newPage();
  await other.goto(new URL("/", bo.page.url()).href);
  await signOut(other);
  await signIn(other, "ana");
  await look();
  await expect(bo.page.getByText("Bo has unsent text here.")).toBeVisible();
  await bo.button("Continue as Ana").click();
  await back();
  await expect(edit(bo)).toBeVisible(); // Ana sees no form with Bo's text
  await expect(main(bo)).not.toContainText("Bo's text");

  await signOut(other);
  await signIn(other, "bo");
  await look();
  await bo.button("Continue as Bo").click();
  await back();
  await expect(description(bo)).toHaveValue("Bo's text");
  await bo.button("Discard changes").click();
  await expect(bo.button("Keep editing")).toBeFocused();
  await bo.button("Keep editing").press("Escape");
  await expect(bo.button("Discard changes")).toBeFocused();
  await expect(description(bo)).toHaveValue("Bo's text");
  await bo.button("Discard changes").press("Enter");
  await expect(bo.button("Keep editing")).toBeFocused();
  await bo.button("Discard changes").press("Enter");
  await expect(edit(bo)).toBeFocused();
  await expect(main(bo)).toContainText("Only with old cards");
});

const thread = (person: Person) =>
  person.page.getByRole("region", { name: /^Thread of / });

test("nobody can change a ticket while the home channel is archived", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  await assignee(ana).selectOption("Bo");
  await expect(assignee(bo).locator("option:checked")).toHaveText("Bo");
  await edit(bo).click();
  await description(bo).fill("Bo's text");
  await ways(ana, "Channels").getByRole("link", { name: "# shop" }).click();
  await ana.page.getByText("Channel settings").click();
  await ana.button("Archive channel").click();
  await ana.button("Archive channel").click();
  await expect(main(bo)).toContainText("AssigneeBo");
  await expect(main(bo)).toContainText("StatusTodo");
  await expect(main(bo)).toContainText("Only with old cards");
  await expect(main(bo).getByRole("combobox")).toHaveCount(0);
  await expect(edit(bo)).toHaveCount(0);
  await ana.button("Restore channel").click();
  await expect(description(bo)).toHaveValue("Bo's text");
});

test("someone who left the workspace stays assigned until it's changed", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  await assignee(ana).selectOption("Bo");
  await expect(assignee(bo).locator("option:checked")).toHaveText("Bo");
  const address = ana.page.url();
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.button("Remove Bo").click();
  await ana.button("Remove Bo").last().click();
  await expect(main(ana)).toContainText("You removed Bo.");
  await ana.page.goto(address);
  await expect(assignee(ana).locator("option:checked")).toHaveText("Bo (left)");
  await status(ana).selectOption("Done"); // the rest can still change
  await assignee(ana).selectOption("Nobody");
  await expect(assignee(ana).locator("option")).toHaveText(["Nobody", "Ana"]);
});

test("Ana edits a ticket with only the keyboard", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  const { keyboard } = ana.page;
  await edit(ana).focus();
  await keyboard.press("Enter");
  await expect(title(ana)).toBeFocused();
  await keyboard.press("ControlOrMeta+a");
  await keyboard.type("Paying is slow");
  await keyboard.press("Enter");
  await expect(ana.heading("Paying is slow")).toBeVisible();
  await expect(edit(ana)).toBeFocused();
});

test("a long history shows its newest part first", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  await ana.page.evaluate(async () => {
    const [, , workspace, , , , ticket] = location.pathname.split("/");
    const { id } = await (await fetch("/api/v1/me")).json();
    for (let n = 1; n <= 60; n++) {
      const reply = await fetch(
        `/api/v1/workspaces/${workspace}/tickets/${ticket}`,
        {
          method: "PATCH",
          headers: {
            "Content-Type": "application/json",
            "Workbench-Account": id,
          },
          body: JSON.stringify({ title: `Title ${n}` }),
        },
      );
      if (!reply.ok) throw new Error(await reply.text());
    }
  });
  await expect(bo.heading("Title 60")).toBeVisible();
  await bo.page.getByText("History").click();
  await expect(lines(bo)).toHaveCount(50);
  await expect(lines(bo).first()).toContainText("to “Title 60”");
  await bo.button("Show earlier changes").click();
  await expect(lines(bo)).toHaveCount(60);
  await expect(lines(bo).last()).toContainText("from “Paying fails”");
  await expect(bo.button("Show earlier changes")).toHaveCount(0);
  await status(ana).selectOption("Done");
  await expect(lines(bo)).toHaveCount(61); // the earlier ones stay
});

test("changing a ticket fits on a phone", async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await openTicket(ana, bo);
  await bo.page.setViewportSize({ width: 320, height: 640 });
  const fits = async () => {
    const tooWide = await bo.page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(tooWide, "pixels that stick out at the side").toBeLessThanOrEqual(0);
  };
  const long = "Verylongword".repeat(8);
  await edit(bo).click();
  await description(bo).fill(long);
  await edit(ana).click();
  await title(ana).fill(long);
  await description(ana).fill(`${long} from Ana`);
  await ana.button("Save changes").click();
  await expect(conflict(bo)).toBeVisible();
  await fits();
  await bo.button("Use the new one").tap();
  await bo.button("Cancel").tap();
  await bo.page.getByText("History").tap();
  await expect(lines(bo)).toHaveCount(1);
  await expect(lines(bo)).toContainText(
    `Ana changed the description and changed the title from “Paying fails” to “${long}”.`,
  );
  await fits();
});

for (const noticed of [false, true]) {
  test(`Bo retries a lost priority himself (browser noticed: ${noticed})`, async ({
    open,
  }) => {
    const { ana, bo } = await startTeam(open, { cable: true });
    await openTicket(ana, bo);
    const { page } = bo;
    const health = "**/api/v1/health";
    await page.waitForResponse(health);
    const changes: unknown[] = [];
    page.on("request", (request) => {
      if (
        request.method() === "PATCH" &&
        /\/tickets\/[^/]+$/.test(request.url())
      )
        changes.push(request.postDataJSON());
    });
    await bo.loseConnection("now", noticed);
    await priority(bo).selectOption("High");
    const error = page.getByText("High may have been saved");
    await expect(error).toBeVisible();
    await expect(priority(bo)).toHaveValue("none");
    await expect(bo.button("Reload page")).toHaveCount(0);
    await expect(page.locator('main > [role="status"]')).toContainText(
      /keeps trying|Trying again/,
    );
    await expect(bo.button("Reload page")).toHaveCount(0);

    await bo.getConnectionBack();
    await page.waitForResponse(health);
    await expect(error).toBeVisible();
    expect(changes).toEqual([{ priority: "high" }]);
    await bo.button("Try again").press("Enter");
    await expect(priority(ana)).toHaveValue("high");
    await expect(error).toHaveCount(0);
    await expect(bo.button("Try again")).toHaveCount(0);
    expect(changes).toEqual([{ priority: "high" }, { priority: "high" }]);
  });
}

test("a new choice or another person's change clears only that field's retry", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  await onlyChanges(bo, (route) => route.abort());
  await priority(bo).selectOption("High");
  await expect(bo.page.getByText("High may have been saved")).toBeVisible();
  await priority(bo).selectOption("Low");
  await expect(bo.page.getByText("Low may have been saved")).toBeVisible();
  await expect(bo.page.getByText("High may have been saved")).toHaveCount(0);
  await status(bo).selectOption("Backlog");
  await expect(bo.button("Try again")).toHaveCount(2);
  await priority(ana).selectOption("Urgent");
  await expect(priority(bo)).toHaveValue("urgent");
  await expect(bo.page.getByText("Low may have been saved")).toHaveCount(0);
  await expect(bo.page.getByText("Backlog may have been saved")).toBeVisible();
  await expect(bo.button("Try again")).toHaveCount(1);
});

test("Try again right after the connection is back keeps what Ana chose meanwhile", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  await openTicket(ana, bo);
  await bo.loseConnection("now", false);
  await priority(bo).selectOption("High");
  await expect(bo.page.getByText("High may have been saved")).toBeVisible();
  const saved = ana.page.waitForResponse(
    (response) => response.request().method() === "PATCH",
  );
  await priority(ana).selectOption("Urgent");
  expect((await saved).ok()).toBe(true);
  const changes: unknown[] = [];
  bo.page.on("request", (request) => {
    if (request.method() === "PATCH") changes.push(request.postDataJSON());
  });
  await bo.getConnectionBack();
  await bo.button("Try again").click();
  await expect(priority(bo)).toHaveValue("urgent");
  await expect(bo.button("Try again")).toHaveCount(0);
  await expect(priority(ana)).toHaveValue("urgent");
  expect(changes).toEqual([]);
});

test("an owner can follow the removal notice and reassign the ticket", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  await assignee(ana).selectOption("Bo");
  await expect(assignee(bo).locator("option:checked")).toHaveText("Bo");
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.button("Remove Bo").click();
  await ana.button("Remove Bo").last().click();
  await expect(main(ana)).toContainText(
    "You removed Bo. 1 open ticket needs somebody else",
  );
  await main(ana)
    .getByRole("link", { name: "1 open ticket needs somebody else" })
    .press("Enter");
  await expect(ana.heading("Tickets to reassign")).toBeVisible();
  const list = ana.page.url();
  await main(ana)
    .getByRole("link", { name: /PAY-1 Paying fails/ })
    .click();
  const saved = ana.page.waitForResponse(
    (response) =>
      response.request().method() === "PATCH" &&
      response.url().includes("/tickets/"),
  );
  await assignee(ana).selectOption("Ana");
  expect((await saved).ok()).toBe(true);
  await ana.page.goto(list);
  await expect(main(ana)).toContainText("No tickets need somebody else.");
});

test("Bo learns that only owners see the tickets to reassign, whoever the link is about", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const base = new URL(bo.page.url()).pathname.replace(/\/c\/.*/, "");
  for (const person of [crypto.randomUUID(), "nobody"]) {
    await bo.page.goto(`${base}/my-work?left=${person}`);
    await expect(bo.heading("Tickets to reassign")).toBeVisible();
    await expect(main(bo)).toContainText(
      "can see the open tickets of people who left. Ask Ana.",
    );
    await expect(main(bo)).not.toContainText("No tickets");
    await expect(
      main(bo).getByRole("link", { name: "See all members" }),
    ).toBeVisible();
  }
});

test("an owner can open the tickets from the inbox when Bo leaves", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  await assignee(ana).selectOption("Bo");
  await expect(assignee(bo).locator("option:checked")).toHaveText("Bo");
  await bo.page.getByRole("link", { name: "Members" }).click();
  await bo.button("Leave workspace").click();
  await bo.button("Leave workspace").click();
  await expect(bo.heading("Welcome, Bo")).toBeVisible();
  await ana.page.getByRole("link", { name: /^Inbox/ }).click();
  await expect(main(ana)).toContainText(
    "Bo left. 1 open ticket needs somebody else",
  );
  await main(ana).getByRole("link", { name: "Open tickets" }).click();
  await expect(ana.heading("Tickets to reassign")).toBeVisible();
  await expect(
    main(ana).getByRole("link", { name: /PAY-1 Paying fails/ }),
  ).toBeVisible();
  await expect(ana.page.locator(".inbox-strip")).toContainText("1 of 1");
});

test("a saved status with a lost reply doesn't count as a refusal", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  const sent: unknown[] = [];
  let release!: () => void;
  const chosen = new Promise<void>((resolve) => {
    release = resolve;
  });
  await onlyChanges(ana, async (route) => {
    sent.push(route.request().postDataJSON());
    if (sent.length > 1) return route.continue();
    await route.fetch();
    await chosen;
    await route.abort();
  });
  try {
    await status(ana).selectOption("Done");
    await expect(status(bo)).toHaveValue("done");
    await status(ana).selectOption("Backlog");
  } finally {
    release();
  }
  await expect(status(bo)).toHaveValue("backlog");
  await expect(status(ana)).toHaveAttribute("aria-busy", "false");
  await expect(status(ana)).toHaveValue("backlog");
  await expect(ana.page.getByText(/earlier choice wasn't saved/)).toHaveCount(
    0,
  );
  expect(sent).toEqual([{ status: "done" }, { status: "backlog" }]);
});

test("two labels both stay when the reply to the first gets lost", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  for (const name of ["Bug", "Shop"]) {
    await ana.button("New label").click();
    await ana.page.getByLabel("Name of the new label").fill(name);
    await ana.button("Add label").click();
    await ana.button(`Remove the label ${name}`).click();
    await expect(ana.button(`Remove the label ${name}`)).toHaveCount(0);
  }
  let sent = 0;
  let release!: () => void;
  const chosen = new Promise<void>((resolve) => {
    release = resolve;
  });
  await onlyChanges(ana, async (route) => {
    if (++sent > 1) return route.continue();
    await chosen;
    await route.abort(); // the server never hears of it
  });
  const labels = ana.page.locator("summary", { hasText: "Labels" });
  try {
    await labels.click();
    await ana.page.getByRole("checkbox", { name: "Bug" }).check();
    await ana.page.getByRole("checkbox", { name: "Shop" }).check();
  } finally {
    release();
  }
  const tags = bo.page.locator(".ticket-labels");
  await expect(tags).toContainText("Shop");
  await expect(tags).toContainText("Bug");
  await expect(ana.page.getByText(/earlier choice wasn't saved/)).toHaveCount(
    0,
  );
  expect(sent).toBe(2);
});

test("a label whose reply got lost may have been added, and can be tried again", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openTicket(ana, bo);
  await ana.button("New label").click();
  await ana.page.getByLabel("Name of the new label").fill("Bug");
  await ana.button("Add label").click();
  const remove = ana.button("Remove the label Bug");
  await expect(remove).toBeVisible();
  let lost = false;
  await onlyChanges(ana, async (route) => {
    if (lost) return route.continue();
    lost = true;
    await route.abort();
  });
  await remove.click();
  await expect(
    ana.page.getByText(
      "No reply from the server. Removing Bug may have worked.",
    ),
  ).toBeVisible();
  await ana.button("Try again").click();
  await expect(remove).toHaveCount(0);
  await expect(ana.button("Try again")).toHaveCount(0);
});
