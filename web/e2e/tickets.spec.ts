import { expect, type Route } from "@playwright/test";
import { agentTeam, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";
import type { Person } from "./person";
import { signIn, signOut } from "./signing";
import { slowList } from "./slowList";
import {
  description,
  main,
  openProject,
  startProject,
  title,
  ways,
} from "./ticketing";
import { afterMessage } from "./wait";

const thread = (person: Person) =>
  person.page.getByRole("region", { name: /^Thread of / });
const reply = (person: Person) =>
  thread(person).getByRole("textbox", { name: "Reply" });

test("Bo creates a ticket, and both talk in its thread", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await expect(main(ana)).toContainText("No tickets yet");

  // Bo isn't in #shop. That's enough to create a ticket, but not to reply.
  await openProject(bo);
  await title(bo).fill("Paying fails");
  await description(bo).fill("Only with **old** cards:\n- blue\n- green");
  await bo.button("Create ticket").click();
  await expect(bo.heading("Paying fails")).toBeVisible();
  await expect(main(bo)).toContainText("PAY-1");
  await expect(bo.page.getByLabel("Status")).toHaveValue("todo");
  await expect(main(bo)).toContainText("by Bo");
  await expect(main(bo).locator("strong", { hasText: "old" })).toBeVisible();
  await expect(thread(bo)).toContainText("Bo created PAY-1");
  await expect(reply(bo)).toHaveCount(0);
  const explained = thread(bo).getByText("Everyone who can see #shop");
  await expect(explained).toBeVisible();

  // Ana sees it appear without reloading, and opens it.
  const row = main(ana).getByRole("link", { name: "PAY-1 Paying fails" });
  await expect(row).toBeVisible();
  await row.click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await reply(ana).fill("Which bank?");
  await reply(ana).press("Enter");
  await bo.sees("Which bank?");
  await expect(explained).toHaveCount(0);
  await bo.button("Join channel").click();
  await reply(bo).fill("All of them");
  await reply(bo).press("Enter");
  await ana.sees("All of them");

  // The channel shows the same thread.
  await ways(ana, "Channels").getByRole("link", { name: "# shop" }).click();
  await expect(main(ana)).toContainText("Bo created PAY-1"); // and the ticket's title, a moment later
  await expect(main(ana)).toContainText("2 replies");

  // The next ticket is on top, and the prefix can't change any more.
  await openProject(ana);
  await title(ana).fill("Receipts are late");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Receipts are late")).toBeVisible();
  await main(ana).getByRole("link", { name: "Checkout" }).click();
  await expect(main(ana).getByRole("listitem")).toHaveText([
    /PAY-2 Receipts are late/,
    /PAY-1 Paying fails/,
  ]);
  await ana.page.getByText("Project settings").click();
  await ana.page.getByLabel("Prefix").fill("NEW");
  await ana.button("Save changes").click();
  await expect(ana.page.getByRole("alert")).toContainText("has tickets");
  await ana.page.getByLabel("Prefix").fill("PAY");
  await ana.page.getByLabel("Name", { exact: true }).fill("Payments");
  await ana.button("Save changes").click();
  await expect(
    main(bo).getByRole("link", { name: "Payments", exact: true }),
  ).toBeVisible();
  await expect(bo.heading("Paying fails")).toBeVisible();
  await expect(main(bo)).toContainText("PAY-1");
});

test("a new ticket is new in its channel, and reading its thread is enough", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  const menu = ways(bo, "Channels");
  await menu.getByRole("link", { name: "All channels" }).click();
  await main(bo).getByRole("link", { name: "# shop" }).click();
  await bo.button("Join channel").click();
  await expect(bo.button("Join channel")).toHaveCount(0);
  await openProject(bo);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await expect(menu.getByRole("link", { name: "# shop New" })).toBeVisible();
  await expect(
    ways(ana, "Channels").getByRole("link", { name: "# shop", exact: true }),
  ).toBeVisible(); // it isn't new for her

  // Whoever replies follows the thread, so the next reply is new.
  const newReplies = menu.getByRole("link", {
    name: "New replies in a thread",
  });
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await reply(bo).fill("Which bank?");
  await reply(bo).press("Enter");
  await ana.sees("Which bank?");
  await openProject(bo);
  await reply(ana).fill("All of them");
  await reply(ana).press("Enter");
  await expect(newReplies).toBeVisible();
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await bo.sees("All of them");
  await expect(newReplies).toHaveCount(0);
});

test("the text of a new ticket stays until it's created", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await openProject(bo);
  await title(bo).fill("Paying fails");
  await description(bo).fill("Only with old cards");

  // Bo looks at the channel, and Ana archives it.
  await ways(bo, "Channels").getByRole("link", { name: "# general" }).click();
  await expect(bo.heading("# general")).toBeVisible();
  await openProject(bo);
  await expect(title(bo)).toHaveValue("Paying fails");
  await main(ana).getByRole("link", { name: "# shop" }).click();
  await ana.page.getByText("Channel settings").click();
  await ana.button("Archive channel").click();
  await ana.button("Archive channel").click();
  await expect(main(bo)).toContainText("add tickets");
  await expect(title(bo)).toHaveCount(0);
  await ana.button("Restore channel").click();
  await expect(description(bo)).toHaveValue("Only with old cards");

  await bo.button("Create ticket").click();
  await expect(bo.heading("Paying fails")).toBeVisible();
  await openProject(bo);
  await expect(title(bo)).toHaveValue("");
  await expect(description(bo)).toHaveValue("");
});

/** Holds back the answers to new tickets, after the server has saved them. */
async function holdAnswers(person: Person) {
  let letGo = () => {};
  const free = new Promise<void>((done) => {
    letGo = done;
  });
  const bodies: unknown[] = [];
  await person.page.route(/\/tickets$/, async (route: Route) => {
    if (route.request().method() !== "POST") return route.fallback();
    bodies.push(route.request().postDataJSON());
    const response = await route.fetch();
    await free;
    await route.fulfill({ response });
  });
  return { bodies, letGo };
}

test("a slow new ticket is created once, and doesn't pull Ana back", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  const { bodies, letGo } = await holdAnswers(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.button("Creating…").click({ force: true }); // too fast
  await expect.poll(() => bodies.length).toBe(1);
  await ways(ana, "Channels").getByRole("link", { name: "# general" }).click();
  await expect(ana.heading("# general")).toBeVisible();
  const answered = ana.page.waitForResponse(
    (response) => response.request().method() === "POST",
  );
  letGo();
  await (await answered).finished();
  await ana.say("Still here");
  await ana.sees("Still here");
  await expect(ana.heading("# general")).toBeVisible();
  await openProject(ana);
  await expect(main(ana).getByRole("listitem")).toHaveText([/PAY-1/]);
  await expect(title(ana)).toHaveValue("");
  expect(bodies).toHaveLength(1);
});

test("Ana comes back during a slow save, and the form knows how it ended", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  const leaveAndReturn = async () => {
    await ways(ana, "Channels")
      .getByRole("link", { name: "# general" })
      .click();
    await expect(ana.heading("# general")).toBeVisible();
    await openProject(ana);
  };

  // She changes nothing. So the form gets ready for the next ticket.
  const first = await holdAnswers(ana);
  await title(ana).fill("Paying fails");
  await description(ana).fill("Only with old cards");
  await ana.button("Create ticket").click();
  await expect.poll(() => first.bodies.length).toBe(1);
  await leaveAndReturn();
  await expect(ana.button("Creating…")).toBeVisible();
  first.letGo();
  await expect(main(ana)).toContainText("PAY-1 was created.");
  await expect(title(ana)).toHaveValue("");
  await expect(description(ana)).toHaveValue("");
  await ana.page.unroute(/\/tickets$/);

  // This time she changes the text before the answer.
  const second = await holdAnswers(ana);
  await title(ana).fill("Receipts are late");
  await description(ana).fill("Old");
  await ana.button("Create ticket").click();
  await expect.poll(() => second.bodies.length).toBe(1);
  await leaveAndReturn();
  await description(ana).fill("Old and new");
  second.letGo();
  await expect(ana.page.getByRole("alert")).toContainText(
    "PAY-2 was created with an earlier version of this text.",
  );
  await title(ana).fill("Receipts are late!");
  await expect(title(ana)).toHaveValue("Receipts are late!");
  await expect(description(ana)).toHaveValue("Old and new");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Receipts are late!")).toBeVisible();
  await expect(main(ana)).toContainText("PAY-3");
});

test("a failed save is still explained after a look at another page", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  let fail = () => {};
  const free = new Promise<void>((done) => {
    fail = done;
  });
  await ana.page.route(/\/tickets$/, async (route: Route) => {
    if (route.request().method() !== "POST") return route.fallback();
    await free;
    await route.abort();
  });
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ways(ana, "Channels").getByRole("link", { name: "# general" }).click();
  await expect(ana.heading("# general")).toBeVisible();
  await openProject(ana);
  fail();
  await expect(ana.page.getByRole("alert")).toContainText("can't be reached");
  await expect(title(ana)).toHaveValue("Paying fails");
});

test("text that is too long is refused before it's sent", async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("x".repeat(201));
  await description(ana).fill("x".repeat(81_000));
  await ana.button("Create ticket").click();
  await expect(ana.page.getByRole("alert")).toHaveText([
    "That's 201 characters. A title can have 200.",
    "That's 81,000 characters. A description can have 10,000.",
  ]);
  await expect(title(ana)).toHaveAttribute("aria-invalid", "true");
  await title(ana).fill("Paying fails");
  await description(ana).fill("Short");
  await expect(ana.page.getByRole("alert")).toHaveCount(0);
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
});

test("what Ana types during a slow save isn't lost", async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  const { bodies, letGo } = await holdAnswers(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect.poll(() => bodies.length).toBe(1);
  await description(ana).fill("Only with old cards");
  letGo();
  await expect(ana.page.getByRole("alert")).toContainText(
    "PAY-1 was created with an earlier version of this text.",
  );
  await expect(description(ana)).toHaveValue("Only with old cards");
  await ana.button("Create ticket").click();
  await expect(main(ana)).toContainText("PAY-2");
  await expect(main(ana)).toContainText("Only with old cards");
});

test("Ana tries again after a lost answer, and gets the one ticket", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  let lost = 0;
  await ana.page.route(/\/tickets$/, async (route: Route) => {
    if (route.request().method() !== "POST" || lost++) return route.fallback();
    await route.fetch(); // the server has saved it
    await route.abort();
  });
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.page.getByRole("alert")).toContainText("can't be reached");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await openProject(ana);
  await expect(main(ana).getByRole("listitem")).toHaveText([/PAY-1/]);
});

test("Ana creates a ticket and replies with only the keyboard", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  const { keyboard } = ana.page;
  await title(ana).focus();
  await keyboard.type("Paying fails");
  await keyboard.press(tabKey(ana.page));
  await expect(description(ana)).toBeFocused();
  await keyboard.type("Only with old cards");
  await keyboard.press(tabKey(ana.page));
  await expect(main(ana).getByText("More", { exact: true })).toBeFocused();
  await keyboard.press(tabKey(ana.page));
  await expect(ana.button("Create ticket")).toBeFocused();
  await keyboard.press("Enter");
  await expect(ana.heading("Paying fails")).toBeVisible();
  await expect(ana.heading("Paying fails")).toBeFocused();
  await expect(reply(ana)).toBeVisible();
  for (let steps = 0; steps < 40; steps++) {
    if (await reply(ana).evaluate((box) => box === document.activeElement))
      break;
    await keyboard.press(tabKey(ana.page));
  }
  await expect(reply(ana)).toBeFocused();
  await keyboard.type("Which bank?");
  await keyboard.press("Enter");
  await ana.sees("Which bank?");
});

test("a ticket fits on a phone, and starts at its title", async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await startProject(ana);
  const long = "Verylongword".repeat(8);
  await title(ana).fill(long);
  await description(ana).fill(
    `${long}\n\`\`\`\n${"code ".repeat(60)}\n\`\`\`\n> ${long}`,
  );
  await ana.button("Create ticket").click();
  await expect(ana.heading(long)).toBeVisible();
  for (let n = 1; n <= 15; n++) {
    await reply(ana).fill(`Reply ${n}`);
    await reply(ana).press("Enter");
  }
  await ana.sees("Reply 15");
  await expect(thread(ana).getByText("Sending…")).toHaveCount(0);

  await bo.page.setViewportSize({ width: 320, height: 640 });
  const fits = async () => {
    const tooWide = await bo.page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(tooWide, "pixels that stick out at the side").toBeLessThanOrEqual(0);
  };
  await openProject(bo);
  const row = main(bo).getByRole("link", { name: `PAY-1 ${long}` });
  await expect(row).toBeVisible();
  await fits();
  await row.tap();
  await expect(bo.heading(long)).toBeVisible();
  await bo.sees("Reply 15");
  await fits();
  // The thread shows its newest reply, but the page itself hasn't moved past the title.
  const { top, bottom } = await thread(bo)
    .locator(".w-panel-body")
    .evaluate((box) => ({
      top: box.scrollTop,
      bottom: box.scrollHeight - box.clientHeight,
    }));
  expect(bottom).toBeGreaterThan(100);
  expect(bottom - top).toBeLessThan(5);
  const titleAt = await bo
    .heading(long)
    .evaluate((text) => text.getBoundingClientRect().top + window.scrollY);
  const lookingAt = await bo.page.evaluate(() => window.scrollY);
  expect(lookingAt).toBeLessThanOrEqual(titleAt);
});

test("on a wide screen the thread is beside the ticket, with room to read", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await ana.page.setViewportSize({ width: 1440, height: 900 });
  await startProject(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(reply(ana)).toBeVisible();
  const heading = await ana.heading("Paying fails").boundingBox();
  const beside = await thread(ana).boundingBox();
  expect(beside?.width).toBeGreaterThan(400);
  expect(beside?.x).toBeGreaterThan(heading?.x ?? Infinity);
  expect(beside?.y).toBeLessThan(heading?.y ?? 0);
});

test("a ticket that doesn't exist says so", async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  const project = ana.page.url();
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  const ticket = ana.page.url().split("/").at(-1);
  await ana.page.goto(`${project}/t/00000000-0000-0000-0000-000000000000`);
  await expect(ana.heading("This ticket doesn't exist")).toBeVisible();
  // The right ticket below the wrong project isn't there either.
  await ways(ana, "Projects")
    .getByRole("link", { name: "All projects" })
    .click();
  await expect(ana.heading("All projects")).toBeVisible();
  await ana.button("Create project").click();
  await ana.page.getByLabel("Name").fill("Website");
  await ana.page.getByLabel("Prefix").fill("WEB");
  await ana.page.getByLabel("Home channel").selectOption("# shop");
  await ana.button("Create project").click();
  await expect(ana.heading("Website")).toBeVisible();
  await ana.page.goto(`${ana.page.url()}/t/${ticket}`);
  await expect(ana.heading("This ticket doesn't exist")).toBeVisible();
});

test("an open ticket goes away when Bo may not see it any more", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await expect(bo.heading("Paying fails")).toBeVisible();

  // Private channels come later, so the test itself gives the server's answer for a hidden ticket.
  await bo.page.route(/\/tickets\/[^/]+$/, (route: Route) =>
    route.fulfill({
      status: 404,
      json: { code: "not_found", message: "This ticket doesn't exist." },
    }),
  );
  await openProject(ana); // nothing changes for Bo until the news arrives
  await expect(bo.heading("Paying fails")).toBeVisible();
  await title(ana).fill("Another one");
  await ana.button("Create ticket").click();
  await expect(bo.heading("This ticket doesn't exist")).toBeVisible();
  await expect(main(bo)).not.toContainText("Paying fails");
});

/** Creates tickets through the server, much faster than anyone could type them. */
const createMany = (person: Person, titles: string[]) =>
  person.page.evaluate(async (titles) => {
    const [, , workspace, , project] = location.pathname.split("/");
    const { id } = await (await fetch("/api/v1/me")).json();
    for (const title of titles) {
      const reply = await fetch(
        `/api/v1/workspaces/${workspace}/projects/${project}/tickets`,
        {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "Workbench-Account": id,
          },
          body: JSON.stringify({ id: crypto.randomUUID(), title }),
        },
      );
      if (!reply.ok) throw new Error(await reply.text());
    }
  }, titles);

test("a busy list keeps up on a slow line, without a load for each ticket", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await openProject(bo);
  await expect(main(bo)).toContainText("No tickets yet");
  const list = await slowList(bo.page, /\/tickets$/);
  // Create more tickets while each of the first two answers is on its way.
  const rows = main(bo).getByRole("listitem");
  for (let n = 1; n <= 8; n++) {
    await createMany(ana, [`Busy ${n}`]);
    if (n === 1 || n === 5) await list.held();
    if (n === 4) {
      list.next();
      await expect(rows.first()).toBeVisible();
    }
  }
  expect(await rows.count()).toBeGreaterThan(0); // while it's still busy
  list.release();
  await expect(rows).toHaveCount(8); // and it doesn't stop too early
  list.reset();
  await createMany(
    ana,
    Array.from({ length: 40 }, (_, n) => `Fast ${n}`),
  );
  await list.held();
  list.release();
  await expect(rows).toHaveCount(48);
  expect(list.loads()).toBeLessThan(10);
});

test("the settings of a project are easy to find below many tickets", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await createMany(
    ana,
    Array.from({ length: 40 }, (_, n) => `Ticket ${n}`),
  );
  await expect(main(ana).getByRole("listitem")).toHaveCount(40);
  await expect(ana.page.getByText("Project settings")).toBeInViewport();
});

/** Leaves out what the server says live about tickets. Returns a way to say something else. */
async function withoutTicketNews(person: Person) {
  type Update = { kind: string; number?: number; reload?: boolean };
  let say = (_: Update) => {};
  let missed = false;
  let number = 0;
  await person.page.routeWebSocket(/\/live/, (page) => {
    const server = page.connectToServer();
    server.onMessage((text) => {
      const update: Update = JSON.parse(String(text));
      number = update.number ?? number;
      if (update.kind === "tickets_changed") missed = true;
      else page.send(text);
    });
    say = (update) => page.send(JSON.stringify({ number, ...update }));
  });
  await person.page.reload();
  await expect(person.heading("Checkout")).toBeVisible();
  return {
    say: (update: Update) => say(update),
    missed: () => missed,
  };
}

for (const [name, update] of [
  ["missed updates", { kind: "ready", reload: true }],
  ["news about channels", { kind: "channels_changed" }],
] as const) {
  test(`the tickets are loaded again after ${name}`, async ({ open }) => {
    const { ana, bo } = await startTeam(open);
    await startProject(ana);
    await openProject(bo);
    const news = await withoutTicketNews(bo);
    await expect(main(bo)).toContainText("No tickets yet");
    await title(ana).fill("Paying fails");
    await ana.button("Create ticket").click();
    await expect(ana.heading("Paying fails")).toBeVisible();
    await expect.poll(news.missed).toBe(true);
    // The next message reaches Bo, but the ticket must still be missing.
    await ways(ana, "Channels")
      .getByRole("link", { name: "# general" })
      .click();
    await afterMessage(
      ana,
      bo,
      "Ticket saved",
      ways(bo, "Channels").getByRole("link", { name: "# general New" }),
    );
    await expect(main(bo)).toContainText("No tickets yet");
    news.say(update);
    await expect(main(bo).getByRole("listitem")).toHaveText([/PAY-1/]);
  });
}

test("nobody can change a reply while the channel is archived", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await reply(ana).fill("Which bank?");
  await reply(ana).press("Enter");
  await reply(ana).fill("I still need to check");
  for (const name of ["React", "Edit", "Delete"])
    await expect(
      ana.message("Which bank?").getByRole("button", { name }),
    ).toHaveCount(1);
  await bo.page.getByRole("link", { name: "All channels" }).click();
  await main(bo).getByRole("link", { name: "# shop" }).click();
  await bo.button("Join channel").click();
  await bo.page.getByText("Channel settings").click();
  await bo.button("Archive channel").click();
  await bo.button("Archive channel").click();
  await expect(thread(ana)).toContainText("nobody can reply");
  await ana.button("Copy…").click();
  await expect(ana.button("pay-1-paying-fails")).toBeVisible();
  await ana.button("Copy…").press("Escape");
  await expect(ana.button("pay-1-paying-fails")).toBeHidden();
  // Its link still helps whoever reads the channel.
  await expect(ana.message("Which bank?").getByRole("button")).toHaveText([
    "Copy link",
  ]);
  await expect(thread(ana).getByLabel("Your unfinished reply")).toHaveValue(
    "I still need to check",
  );
  await bo.button("Restore channel").click();
  await expect(reply(ana)).toBeEditable();
  await expect(reply(ana)).toHaveValue("I still need to check");
});

test("what Bo typed for a ticket waits for Bo while Ana uses the browser", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await openProject(bo);
  await title(bo).fill("Paying fails");
  await description(bo).fill("Only with old cards");
  const look = () =>
    bo.page.evaluate(() => window.dispatchEvent(new Event("focus")));
  const other = await bo.page.context().newPage();
  await other.goto(new URL("/", bo.page.url()).href);
  await signOut(other);
  await signIn(other, "ana");
  await look();
  await expect(bo.page.getByText("Bo has unsent text here.")).toBeVisible();
  await bo.button("Continue as Ana").click();
  await openProject(bo);
  await expect(title(bo)).toHaveValue("");

  await signOut(other);
  await signIn(other, "bo");
  await look();
  await bo.button("Continue as Bo").click();
  await openProject(bo);
  await expect(title(bo)).toHaveValue("Paying fails");
  await expect(description(bo)).toHaveValue("Only with old cards");
});

test("a ticket that is saved after Ana signed in isn't unsent any more", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await openProject(bo);
  let letGo = () => {};
  const held = new Promise<void>((done) => {
    letGo = done;
  });
  let sent = false;
  await bo.page.route(/\/tickets$/, async (route: Route) => {
    if (route.request().method() !== "POST") return route.fallback();
    const response = await route.fetch();
    sent = true;
    await held;
    await route.fulfill({ response });
  });
  await title(bo).fill("Paying fails");
  await bo.button("Create ticket").click();
  await expect.poll(() => sent).toBe(true);
  const other = await bo.page.context().newPage();
  await other.goto(new URL("/", bo.page.url()).href);
  await signOut(other);
  await signIn(other, "ana");
  await bo.page.evaluate(() => window.dispatchEvent(new Event("focus")));
  const unsent = bo.page.getByText("Bo has unsent text here.");
  await expect(unsent).toBeVisible(); // nobody knows yet
  letGo();
  await expect(unsent).toHaveCount(0);
});

test("a ticket goes away when its project's channel becomes private", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await openProject(bo);
  await title(bo).fill("Paying fails");
  await bo.button("Create ticket").click();
  await expect(bo.heading("Paying fails")).toBeVisible();

  await ways(ana, "Channels").getByRole("link", { name: "# shop" }).click();
  await ana.page.getByRole("link", { name: "Show people" }).click();
  await ana.button("Make channel private").click();
  await ana.button("Make channel private").click(); // the question
  await expect(ana.heading("# shop Private")).toBeVisible();

  await expect(bo.heading("This ticket doesn't exist")).toBeVisible({
    timeout: 1000,
  });
  await expect(main(bo)).not.toContainText("Paying fails");
  await expect(bo.page.getByText("Checkout")).toHaveCount(0);
  await expect(bo.page.getByText(/shop/)).toHaveCount(0);
  await expect(bo.page.getByText(/unread|\d+ new/i)).toHaveCount(0);
});

test("a ticket shows signs that nobody could see, and keeps them as they are", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Paying\u200b fails");
  await description(ana).fill("Only **old** cards\u{e0048}\u{e0069}");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying[U+200B] fails")).toBeVisible();
  await expect(main(ana)).toContainText("Only old cards[U+E0048][U+E0069]");
  await openProject(bo);
  await expect(
    main(bo).getByRole("link", { name: "PAY-1 Paying[U+200B] fails" }),
  ).toBeVisible();
  await ana.button("Edit title and description").click();
  await expect(title(ana)).toHaveValue("Paying\u200b fails");
  await expect(description(ana)).toHaveValue(
    "Only **old** cards\u{e0048}\u{e0069}",
  );
});

test("the ticket list names the assignee even on a phone", async ({
  open,
}, info) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await openProject(bo);
  await title(bo).fill("Send a receipt after payment");
  await bo.button("Create ticket").click();
  await expect(bo.heading("Send a receipt after payment")).toBeVisible();
  const row = main(ana).getByRole("link", {
    name: /PAY-1 Send a receipt after payment/,
  });
  await expect(row).toBeVisible();
  await expect(row.locator(".w-sign")).toHaveCount(0);
  await bo.page.getByLabel("Assignee").selectOption("Ana");

  for (const width of [1280, 375]) {
    await ana.page.setViewportSize({ width, height: 850 });
    await expect(row).toHaveAccessibleName(/\bAna\b/);
    await expect(row.locator(".w-sign")).toBeVisible();
    await expect(row.getByText("Ana", { exact: true })).toHaveCSS(
      "position",
      width === 375 ? "absolute" : "static",
    );
    await row.focus();
    await expect(row).toBeFocused();
    await info.attach(`ticket-list-${width}.png`, {
      body: await ana.page.screenshot(),
      contentType: "image/png",
    });
  }
  await row.press("Enter");
  await expect(ana.heading("Send a receipt after payment")).toBeVisible();
});

test("Show more focuses the next ticket and Back keeps the list open", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await createMany(
    ana,
    Array.from({ length: 51 }, (_, n) => `Receipt ${n + 1}`),
  );
  const rows = main(ana).getByRole("listitem");
  await expect(rows).toHaveCount(50);
  await ana.page.getByLabel("Status", { exact: true }).selectOption("todo");
  await expect(main(ana)).toContainText("51 of 51 tickets");
  await ana.page.setViewportSize({ width: 390, height: 800 });
  const more = ana.button("Show more");
  await more.press("Enter");
  await expect(rows).toHaveCount(51);
  await expect(more).toHaveCount(0);
  const next = rows.nth(50).getByRole("link");
  await expect(next).toBeFocused();
  await ana.page.keyboard.press("Enter");
  await expect(ana.heading("Receipt 1")).toBeVisible();
  await ana.page.goBack();
  await expect(main(ana)).toContainText("51 of 51 tickets");
  await expect(next).toContainText("PAY-1");
  await expect(next).toBeFocused();
  await expect(next).toBeInViewport();
});

test("Tab and Enter follow the list and Back returns to the last row", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await startProject(ana);
  await createMany(ana, ["First", "Second", "Third"]);
  const list = main(ana);
  const first = list.getByRole("link", { name: /PAY-3 Third/ });
  await expect(first).toBeVisible();
  const tab = tabKey(page);
  for (let i = 0; i < 30; i++) {
    if (await first.evaluate((it) => it === document.activeElement)) break;
    await page.keyboard.press(tab);
  }
  await expect(first).toBeFocused();
  await page.keyboard.press("Enter");
  const next = list.getByRole("link", { name: "Next ticket" });
  const previous = list.getByRole("link", { name: "Previous ticket" });
  await expect(ana.heading("Third")).toBeFocused();
  await expect(previous).toHaveCount(0);
  await page.keyboard.press(tab);
  await expect(next).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(ana.heading("Second")).toBeFocused();
  await expect(ana.heading("Second")).toHaveAccessibleDescription("2 of 3");
  await page.keyboard.press(tab);
  await expect(previous).toBeFocused();
  await page.keyboard.press(tab);
  await expect(next).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(ana.heading("First")).toBeFocused();
  await expect(next).toHaveCount(0);
  await page.goBack();
  const last = list.getByRole("link", { name: /PAY-1 First/ });
  await expect(last).toBeFocused();
  await expect(last).toBeInViewport();
});

test("the old order and the reply survive a change and a reload", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await startProject(ana);
  await createMany(ana, ["One", "Two", "Three"]);
  const list = main(ana);
  const status = page.getByLabel("Status", { exact: true });
  await status.selectOption("todo");
  await page.getByLabel("Sort by").selectOption("oldest");
  await expect(list).toContainText("3 of 3 tickets");
  const address = page.url();
  const row = list.getByRole("link", { name: /PAY-2 Two/ });
  await row.click();
  await expect(ana.heading("Two")).toBeVisible();
  await page.reload();
  const next = list.getByRole("link", { name: "Next ticket" });
  const previous = list.getByRole("link", { name: "Previous ticket" });
  await expect(ana.heading("Two")).toHaveAccessibleDescription("2 of 3");
  await expect(previous).toBeVisible();
  await status.selectOption("Done");
  await expect(status).toHaveAttribute("aria-busy", "false");
  await ana.button("Edit title and description").click();
  await title(ana).fill("Unfinished title");
  await description(ana).fill("Unfinished description");
  await reply(ana).fill("Still writing");
  await next.click();
  await expect(ana.heading("Three")).toBeFocused();
  await expect(reply(ana)).toHaveValue("");
  await previous.click();
  await expect(ana.heading("Two")).toBeFocused();
  await expect(title(ana)).toHaveValue("Unfinished title");
  await expect(description(ana)).toHaveValue("Unfinished description");
  await expect(reply(ana)).toHaveValue("Still writing");
  await expect(status).toHaveValue("done");
  await list.getByRole("link", { name: "Checkout" }).click();
  await expect(page).toHaveURL(address);
  await expect(row).toHaveCount(0);
  const replacement = list.getByRole("link", { name: /PAY-3 Three/ });
  await expect(replacement).toBeFocused();
  await replacement.click();
  await expect(ana.heading("Three")).toBeVisible();
  await page.goBack();
  await expect(replacement).toBeFocused();
  expect(await replacement.evaluate((it) => it.matches(":focus-visible"))).toBe(
    false,
  );
});

test("Back goes to the heading when no ticket fits anymore", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await createMany(ana, ["One"]);
  const status = ana.page.getByLabel("Status", { exact: true });
  await status.selectOption("todo");
  await expect(main(ana)).toContainText("1 of 1 ticket");
  await main(ana)
    .getByRole("link", { name: /PAY-1 One/ })
    .press("Enter");
  await expect(ana.heading("One")).toBeFocused();
  await status.selectOption("Done");
  await expect(status).toHaveAttribute("aria-busy", "false");
  await ana.page.goBack();
  await expect(main(ana)).toContainText("No tickets found.");
  await expect(ana.heading("Checkout")).toBeFocused();
});

test("a ticket out of sight is skipped in both directions", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await createMany(ana, ["One", "Two", "Three"]);
  const list = main(ana);
  const hidden = await list
    .getByRole("link", { name: /PAY-2 Two/ })
    .getAttribute("href");
  await ana.page.route(`**/tickets/${hidden?.split("/").at(-1)}`, (route) =>
    route.fulfill({
      status: 404,
      json: { code: "not_found", message: "This ticket doesn't exist." },
    }),
  );
  await list.getByRole("link", { name: /PAY-3 Three/ }).click();
  await list.getByRole("link", { name: "Next ticket" }).click();
  await expect(ana.heading("One")).toHaveAccessibleDescription("2 of 2");
  await expect(list).not.toContainText("PAY-2");
  await list.getByRole("link", { name: "Previous ticket" }).click();
  await expect(ana.heading("Three")).toHaveAccessibleDescription("1 of 2");
});

test("a ticket that is taken away stays put, and gives nothing away", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await createMany(ana, ["One", "Two", "Three"]);
  await openProject(bo);
  const list = main(bo);
  await list.getByRole("link", { name: /PAY-2 Two/ }).click();
  await expect(bo.heading("Two")).toHaveAccessibleDescription("2 of 3");
  await bo.button("Join channel").click();
  await reply(bo).fill("Only for Two");
  const address = bo.page.url();

  // The answer for this one ticket is as if Bo had just lost it.
  await bo.page.route(`**/tickets/${address.split("/").at(-1)}`, (route) =>
    route.fulfill({
      status: 404,
      json: { code: "not_found", message: "This ticket doesn't exist." },
    }),
  );
  await ana.page
    .getByRole("main")
    .getByRole("link", { name: /PAY-2 Two/ })
    .click();
  await expect(ana.heading("Two")).toBeVisible();
  await ana.page.getByLabel("Priority").selectOption("High");
  await expect(bo.heading("This ticket doesn't exist")).toBeVisible();
  expect(bo.page.url()).toBe(address);
  await expect(list).not.toContainText("PAY-2");
  await expect(list).not.toContainText("Two");
  await expect(list).not.toContainText(/\d+ of \d+/);
});

test("the order of a list goes when its reader signs out", async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await createMany(ana, ["One", "Two"]);
  await main(ana)
    .getByRole("link", { name: /PAY-2 Two/ })
    .click();
  await expect(ana.heading("Two")).toHaveAccessibleDescription("1 of 2");
  const id = ana.page.url().split("/").at(-1) ?? "";
  const kept = () =>
    ana.page.evaluate(() =>
      JSON.stringify([{ ...localStorage }, { ...sessionStorage }]),
    );
  expect(await kept()).toContain(id);
  expect(await kept()).not.toContain("Two");
  await signOut(ana.page);
  await expect.poll(kept).not.toContain(id);
});

test("a phone has room for both ticket links and the title", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await startProject(ana);
  await createMany(ana, ["One", "Two", "Three"]);
  await bo.page.setViewportSize({ width: 320, height: 640 });
  await openProject(bo);
  await main(bo)
    .getByRole("link", { name: /PAY-2 Two/ })
    .tap();
  await expect(bo.heading("Two")).toBeInViewport({ ratio: 1 });
  for (const name of ["Previous ticket", "Next ticket"]) {
    const link = main(bo).getByRole("link", { name });
    await expect(link).toBeInViewport({ ratio: 1 });
    const box = await link.boundingBox();
    expect(box?.height).toBeGreaterThanOrEqual(44);
    expect(box?.width).toBeGreaterThanOrEqual(44);
  }
});

test("ticket lengths appear while typing", async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("🙂".repeat(201));
  await description(ana).fill("x".repeat(10_001));
  await expect(title(ana)).toHaveAccessibleDescription(/201 characters/);
  await expect(description(ana)).toHaveAccessibleDescription(
    /10,001 characters/,
  );
  await expect(ana.page.getByRole("alert").first()).toHaveAttribute(
    "aria-relevant",
    "additions",
  );
  await title(ana).press("End");
  await title(ana).press("x");
  await expect(title(ana)).toHaveAccessibleDescription(/202 characters/);
});

test("Bo follows an open ticket when assigned and gets the first comment", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await expect(ana.button("Stop following")).toBeVisible();
  await openProject(bo);
  await main(bo).getByRole("link", { name: "PAY-1 Paying fails" }).click();
  await expect(bo.button("Follow thread")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Bo");
  await expect(bo.button("Stop following")).toBeVisible();

  await bo.page.getByRole("link", { name: /^Inbox/ }).click();
  const inbox = bo.page.getByRole("list", { name: "Your inbox" });
  await expect(inbox).toContainText("Ana assigned PAY-1 to you: Paying fails");
  await reply(ana).fill("Please check the key first.");
  await reply(ana).press("Enter");
  await bo.button("Show 1 new").click();
  const comment = inbox.getByRole("listitem").filter({
    hasText: "Ana replied in PAY-1: Paying fails",
  });
  await expect(comment).toContainText("Please check the key first.");
});

for (const keyboardOnly of [false, true]) {
  test(`assign three tickets in the list with the ${keyboardOnly ? "keyboard" : "mouse"}`, async ({
    open,
  }) => {
    const { ana } = await startTeam(open);
    await startProject(ana);
    await createMany(ana, ["First", "Second", "Third"]);
    const { page } = ana;
    const rows = main(ana).getByRole("listitem");
    await expect(rows).toHaveCount(3);
    if (keyboardOnly) {
      const first = rows.first().getByRole("link");
      for (let i = 0; i < 30; i++) {
        if (await first.evaluate((it) => it === document.activeElement)) break;
        await page.keyboard.press(tabKey(page));
      }
      await expect(first).toBeFocused();
    }
    for (const number of [3, 2, 1]) {
      const button = ana.button(`Change PAY-${number}`);
      const row = rows.filter({ has: button });
      if (keyboardOnly) {
        if (number !== 3) await page.keyboard.press(tabKey(page));
        await page.keyboard.press(tabKey(page));
        await expect(button).toBeFocused();
        await page.keyboard.press("Enter");
      } else await button.click();
      await expect(rows.getByRole("group")).toHaveCount(1);
      await expect(row.getByLabel("Status")).toBeFocused();
      const person = row.getByLabel("Assignee");
      await expect(person.locator("option")).toHaveText([
        "Nobody",
        "Ana",
        "Bo",
      ]);
      if (keyboardOnly) {
        await page.keyboard.press("Tab");
        await expect(row.getByLabel("Priority")).toBeFocused();
        await page.keyboard.press("Tab");
        await expect(person).toBeFocused();
        await page.keyboard.press("b");
      } else await person.selectOption("Bo");
      await expect(row.getByRole("link")).toContainText("Bo");
      await expect(button).toHaveAttribute("aria-expanded", "true");
      if (keyboardOnly) {
        await page.keyboard.press("Escape");
        await expect(button).toBeFocused();
      }
    }
    if (!keyboardOnly) await ana.button("Change PAY-1").click();
    await expect(rows.getByRole("group")).toHaveCount(0);
    await page.reload();
    await expect(
      main(ana).getByRole("link", { name: /PAY-\d .*Bo/ }),
    ).toHaveCount(3);
  });
}

test("a ticket changes place or leaves the filter only after Escape", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await createMany(ana, ["First", "Second", "Third"]);
  const rows = main(ana).getByRole("listitem");
  await expect(rows).toHaveCount(3);
  const filters = main(ana).getByRole("region", { name: "Filters" });
  await filters.getByLabel("Sort by").selectOption("Priority");
  await filters.getByLabel("Status").selectOption("Todo");
  await ana.button("Change PAY-2").click();
  await rows.getByLabel("Priority").selectOption("High");
  await expect(rows.nth(1).getByRole("link")).toContainText(/PAY-2.*High/);
  await ana.page.keyboard.press("Escape");
  await expect(rows.first()).toContainText("PAY-2");
  await expect(ana.button("Change PAY-1")).toBeFocused();
  await expect(
    main(ana).getByRole("status").filter({ hasText: "PAY-2 moved" }),
  ).toHaveCount(1);
  await ana.button("Change PAY-2").click();
  await rows.getByLabel("Status").selectOption("Done");
  await expect(rows.first().getByRole("link")).toContainText(/PAY-2.*Done/);
  await rows.getByLabel("Priority").selectOption("Urgent");
  await expect(rows.first().getByRole("link")).toContainText("Urgent");
  await ana.button("Change PAY-2").click();
  await expect(rows).toHaveCount(2);
  await expect(ana.button("Change PAY-3")).toBeFocused();
  await expect(
    main(ana).getByRole("status").filter({ hasText: "PAY-2 no longer fits" }),
  ).toHaveCount(1);
});

test("a refused choice goes back and a newer choice from Bo appears", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await openProject(bo);
  await title(bo).fill("First");
  await bo.button("Create ticket").click();
  await expect(bo.heading("First")).toBeVisible();
  await ana.page.route(/\/tickets\/[^/]+$/, (route) =>
    route.request().method() === "PATCH"
      ? route.fulfill({
          status: 409,
          json: { code: "changed_meanwhile", message: "This ticket changed." },
        })
      : route.fallback(),
  );
  await ana.button("Change PAY-1").click();
  const row = main(ana).getByRole("listitem");
  const priority = row.getByLabel("Priority");
  await priority.selectOption("High");
  await expect(row.getByRole("alert")).toContainText(
    "High wasn't saved. This ticket changed.",
  );
  await expect(priority).toHaveValue("none");
  await bo.page.getByLabel("Priority").selectOption("Urgent");
  await expect(priority).toHaveValue("urgent");
  await expect(row.getByRole("alert")).toHaveCount(0);

  // This time Bo changes the field before the refusal comes back.
  let release!: () => void;
  const wait = new Promise<void>((done) => {
    release = done;
  });
  await ana.page.route(/\/tickets\/[^/]+$/, async (route) => {
    if (route.request().method() === "PATCH") await wait;
    await route.fallback();
  });
  try {
    await priority.selectOption("Low");
    await expect(priority).toHaveAttribute("aria-busy", "true");
    await bo.page.getByLabel("Priority").selectOption("Medium");
    await expect(row.getByRole("link")).toContainText("Medium");
  } finally {
    release();
  }
  await expect(priority).toHaveValue("medium");
  await expect(row.getByRole("alert")).toHaveCount(0);
});

test("a phone shows Nobody and room for every choice below the title", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await createMany(ana, ["A".repeat(120)]);
  await ana.page.setViewportSize({ width: 320, height: 760 });
  const row = main(ana).getByRole("listitem");
  await expect(row.getByText("Nobody", { exact: true })).toBeVisible();
  await ana.button("Change PAY-1").click();
  const fields = row.getByRole("combobox");
  await expect(fields).toHaveCount(3);
  const bottom = await row
    .getByRole("link")
    .evaluate((el) => el.getBoundingClientRect().bottom);
  for (const field of await fields.all()) {
    const box = await field.boundingBox();
    expect(box?.height).toBeGreaterThanOrEqual(44);
    expect(box?.y).toBeGreaterThanOrEqual(bottom);
  }
  expect(
    await ana.page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(320);
});

test("an agent's ticket offers only priority and a link in the list", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await agentTeam(open, newRunner());
  await openProject(bo);
  await title(ana).fill("First");
  await ana.button("Create ticket").click();
  await expect(ana.heading("First")).toBeVisible();
  const row = main(bo).getByRole("listitem");
  await bo.button("Change PAY-1").click();
  await expect(row.getByLabel("Assignee").locator("option")).toHaveText([
    "Nobody",
    "Ana",
    "Bo",
  ]);
  await expect(row).toContainText("Choose an agent on the ticket");
  await ana.page.getByLabel("Status").selectOption("Backlog");
  await expect(row.getByRole("link")).toContainText("Backlog");
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await expect(row.getByRole("combobox")).toHaveCount(1);
  await row.getByLabel("Priority").selectOption("High");
  await expect(row.getByRole("link", { name: /PAY-1 First/ })).toContainText(
    /Claude.*High/,
  );
  await row.getByRole("link", { name: /Open PAY-1/ }).click();
  await expect(bo.heading("First")).toBeVisible();
});

test("a choice in the list never stops an agent that got the ticket meanwhile", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await agentTeam(open, newRunner());
  await openProject(bo);
  await title(ana).fill("First");
  await ana.button("Create ticket").click();
  await expect(ana.heading("First")).toBeVisible();
  const row = main(bo).getByRole("listitem");
  await bo.button("Change PAY-1").click();
  await expect(row.getByLabel("Assignee")).toBeVisible();

  // Bo's page hears nothing for a while, and Ana gives the ticket to Claude.
  let changed = 0;
  await bo.page.route(/\/tickets(\?.*)?$/, (route) => route.abort());
  await bo.page.route(/\/tickets\/[^/]+$/, (route) => {
    if (route.request().method() === "PATCH") changed++;
    return route.fallback();
  });
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  const runs = work(ana).getByRole("listitem");
  await expect(runs).toHaveCount(1);

  await expect(row.getByLabel("Status")).toHaveValue("todo");
  await row.getByLabel("Status").selectOption("Done");
  await expect(row.getByRole("link", { name: /Open PAY-1/ })).toBeVisible();
  await expect(row.getByRole("combobox")).toHaveCount(1);
  await expect(row.getByLabel("Priority")).toBeFocused();
  expect(changed).toBe(0);
  await expect(ana.page.getByLabel("Status")).toHaveValue("todo");
  await expect(runs).not.toContainText(/stopped|cancelled/i);
});

test("everyone sees that whoever has an open ticket has left", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Email the customer");
  await ana.button("Create ticket").click();
  const assignee = ana.page.getByLabel("Assignee");
  await assignee.selectOption("Bo");
  await bo.page.getByRole("link", { name: "Members" }).click();
  await bo.button("Leave workspace").click();
  await expect(main(bo)).toContainText("Open tickets stay assigned to you");
  await bo.button("Leave workspace").click();
  await expect(bo.heading("Welcome, Bo")).toBeVisible();

  // Ana's open page hears about it.
  await expect(assignee.locator("option:checked")).toHaveText("Bo (left)");
  await expect(main(ana)).toContainText("Bo can't see this ticket any more");
  await ana.page.getByRole("link", { name: "PAY Checkout" }).first().click();
  await ana.page.getByRole("link", { name: "List", exact: true }).click();
  const row = main(ana).getByRole("listitem");
  await expect(row).toContainText("Bo (left)");
  await ana.page.setViewportSize({ width: 375, height: 800 });
  await expect(row.getByText("Bo (left)")).toBeInViewport();
  await ana.page.setViewportSize({ width: 1280, height: 800 });
  await ana.page.getByLabel("Assignee").selectOption("Bo (left)");
  await expect(ana.page).toHaveURL(/assignee=/);
  await ana.page.reload();
  await expect(
    ana.page.getByLabel("Assignee").locator("option:checked"),
  ).toHaveText("Bo (left)");
  await expect(row).toHaveCount(1);
  await ana.page.getByRole("link", { name: "Board", exact: true }).click();
  await expect(main(ana)).toContainText("Bo (left)");

  await bo.page.goto(await ana.createInviteLink());
  await bo.button("Join Acme").click();
  await openProject(ana);
  await expect(main(ana)).toContainText("Email the customer");
  await expect(main(ana)).not.toContainText("(left)");
});

test("in a private project, a ticket is only for people who can see it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Raise the prices");
  await ana.button("Create ticket").click();
  const assignee = ana.page.getByLabel("Assignee");
  await expect(assignee.locator("option")).toHaveText(["Nobody", "Ana", "Bo"]);
  await assignee.selectOption("Bo");

  // The channel becomes private, and Bo isn't in it.
  await ways(ana, "Channels").getByRole("link", { name: "# shop" }).click();
  await ana.page.getByRole("link", { name: "Show people" }).click();
  await ana.button("Make channel private").click();
  await ana.button("Make channel private").click(); // the question
  await expect(ana.heading("# shop Private")).toBeVisible();
  await openProject(ana);
  await expect(main(ana)).toContainText("Bo (left)");
  await main(ana)
    .getByRole("link", { name: /Raise the prices/ })
    .click();
  await expect(assignee.locator("option")).toHaveText([
    "Nobody",
    "Bo (left)",
    "Ana",
  ]);

  const people = ana.page.getByLabel("Add someone from the workspace");
  await ways(ana, "Channels")
    .getByRole("link", { name: /# shop/ })
    .click();
  await ana.page.getByRole("link", { name: "Show people" }).click();
  await people.selectOption("Bo");
  await ana.button("Add person").click();
  await openProject(bo);
  await main(bo)
    .getByRole("link", { name: /Raise the prices/ })
    .click();
  const seen = bo.page.getByLabel("Assignee").locator("option");
  await expect(seen).toHaveText(["Nobody", "Ana", "Bo"]);
  // Bo's open page hears that Ana leaves the channel.
  await bo.page.getByLabel("Assignee").selectOption("Ana");
  await ana.button("Close").click();
  await ana.page.getByText("Channel settings").click();
  await ana.button("Leave channel").click();
  await ana.button("Leave channel").click(); // the question
  await expect(seen).toHaveText(["Nobody", "Ana (left)", "Bo"]);
});
