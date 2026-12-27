import { type BrowserContext, expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";
import { leaveOut } from "./keys";
import { openMenu } from "./menu";

type Shown = { title: string; body: string; onclick?: () => void };
type Pretending = Window & { shown: Shown[]; asked: number };

/**
 * Replaces the browser's notifications with pretend ones, in every tab, so that no test can bring
 * up a real question or a real notification. The tabs share the answer, as real ones do.
 */
async function pretend(context: BrowserContext, answer: "granted" | "denied") {
  await context.addInitScript((answer) => {
    const page = window as unknown as Pretending;
    page.shown = [];
    page.asked = 0;
    class Pretend {
      static get permission() {
        return localStorage.getItem("pretend") ?? "default";
      }
      static async requestPermission() {
        page.asked++;
        localStorage.setItem("pretend", answer);
        return answer;
      }
      onclick?: () => void;
      body: string;
      constructor(
        public title: string,
        options: { body: string },
      ) {
        this.body = options.body;
        page.shown.push(this);
      }
      close() {
        page.shown = page.shown.filter((one) => one !== this);
      }
    }
    Object.defineProperty(window, "Notification", { value: Pretend });
  }, answer);
}

const shownIn = async (...pages: Page[]) => {
  const lists = await Promise.all(
    pages.map((page) =>
      page.evaluate(() =>
        (window as unknown as Pretending).shown.map(
          ({ title, body }) => `${title}: ${body}`,
        ),
      ),
    ),
  );
  return lists.flat();
};

/** How many events the tabs have dealt with, shown or not. */
const dealtWith = (page: Page) =>
  page.evaluate(
    () =>
      Object.entries(localStorage)
        .filter(([key]) => key.startsWith("told."))
        .flatMap(([, ids]) => JSON.parse(ids)).length,
  );

test("Bo allows notifications, gets each one once, and pauses them", async ({
  open,
}) => {
  leaveOut(
    "firefox",
    "the pretended ones don't replace each other, and the real ones do",
  );
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  await pretend(page.context(), "granted");
  await page.reload();
  await page.getByRole("link", { name: /^Inbox/ }).click();
  await page.getByRole("link", { name: "Notification settings" }).click();
  await expect(bo.heading("Notifications")).toBeVisible();
  const asked = () =>
    page.evaluate(() => (window as unknown as Pretending).asked);
  expect(await asked()).toBe(0); // only the button asks
  await bo.button("Allow notifications").click();
  await expect(
    page.getByText("This browser may show notifications."),
  ).toBeVisible();
  expect(await asked()).toBe(1);

  // Two tabs, and Bo looks at neither the channel nor the inbox.
  const second = await page.context().newPage();
  await second.goto(page.url());
  await expect(
    second.getByText("This browser may show notifications."),
  ).toBeVisible();
  await expect(second.getByRole("link", { name: /^# general/ })).toBeVisible();
  await expect(
    second.getByRole("heading", { name: "Settings for all your devices" }),
  ).toBeVisible();
  await ana.say("<@channel> **One** thing");
  await expect.poll(() => shownIn(page, second)).toHaveLength(1);
  const first = "Ana mentioned you in #general: @channel One thing";
  expect(await shownIn(page, second)).toEqual([first]);

  // Now he looks at the channel in one of them.
  await second.getByRole("link", { name: /^# general/ }).click();
  await ana.say("<@channel> Two");
  await expect.poll(() => dealtWith(page)).toBe(2);
  await second.getByRole("link", { name: "Members" }).click();
  await ana.say("<@channel> Three");
  await expect.poll(() => dealtWith(page)).toBe(3);
  await expect
    .poll(() => shownIn(page, second).then((all) => all.sort()))
    .toEqual([first, first.replace("One thing", "Three")]);
  await second.close();

  // A pause ends them, and the inbox goes on.
  await bo.button("Pause for 1 hour").click();
  await expect(page.getByText(/^Paused until /)).toBeVisible();
  const before = await shownIn(page);
  await ana.say("<@channel> Four");
  const inbox = page.getByRole("link", { name: /^Inbox/ });
  await expect(inbox).toHaveAccessibleName("Inbox 4 waiting for you");
  await bo.button("Turn on notifications").click();
  await expect(
    page.getByText("Notifications from this workspace are on."),
  ).toBeVisible();
  await ana.say("<@channel> Five");
  const last = first.replace("One thing", "Five");
  await expect.poll(() => shownIn(page)).toEqual([...before, last]);

  // Without the text, nobody can read along.
  await page.getByLabel(/^Show the message in notifications/).uncheck();
  await expect(page.getByLabel(/^Show the message/)).not.toBeChecked();
  await ana.say("<@channel> Six");
  const silent = "New message in Workngn: ";
  await expect.poll(() => shownIn(page)).toEqual([...before, last, silent]);

  // A click leads to the message.
  await page.evaluate(() =>
    (window as unknown as Pretending).shown.at(-1)?.onclick?.(),
  );
  await expect(page).toHaveURL(/\/c\/[^/]+\/t\/[^/]+$/);

  // Turned off stays off.
  await inbox.click();
  await page.getByRole("link", { name: "Notification settings" }).click();
  await bo.button("Turn off notifications").click();
  const off = page.getByText("Notifications from this workspace are off.");
  await expect(off).toBeVisible();
  await page.reload();
  await expect(off).toBeVisible();
});

test("a mention stays on the screen when others reply below it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  await page.evaluate(() => localStorage.setItem("pretend", "granted"));
  await pretend(page.context(), "granted");
  await page.reload();
  await page.getByRole("link", { name: "Members" }).click();
  await expect(bo.heading("Members")).toBeVisible();
  const [, workspace, channel] =
    /\/w\/([^/]+)\/c\/([^/]+)/.exec(ana.page.url()) ?? [];
  const messages = `/workspaces/${workspace}/channels/${channel}/messages`;
  const { id: bosId } = await bo.ask("GET", "/me");
  const write = async (text: string, below = "") => {
    const id = crypto.randomUUID();
    const path = below ? `${messages}/${below}/replies` : messages;
    await ana.ask("POST", path, { id, text });
    return id;
  };
  const inbox = page.getByRole("link", { name: /^Inbox/ });

  const first = await write(`<@person:${bosId}> One`);
  const one = "Ana mentioned you in #general: @Bo One";
  await expect.poll(() => shownIn(page)).toEqual([one]);
  await write("It's about the shop", first);
  // The reply comes before the page has shown the mention.
  await write("And this", await write(`<@person:${bosId}> Two`));
  const two = one.replace("One", "Two");
  await expect.poll(() => shownIn(page)).toEqual([one, two]);

  // Once he has dealt with them, they go.
  await inbox.click();
  await bo.button("Mark all as done").click();
  await expect.poll(() => shownIn(page)).toEqual([]);
});

test("an answer in the thread of a direct message is told, unless Bo looks at it", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  await pretend(page.context(), "granted");
  await page.evaluate(() => localStorage.setItem("pretend", "granted"));
  await page.reload();
  await page.getByRole("link", { name: "Members" }).click();
  await expect(bo.heading("Members")).toBeVisible();
  const acme = `/workspaces/${/\/w\/([^/]+)/.exec(page.url())?.[1]}`;
  const { id: anasId } = await ana.ask("GET", "/me");
  const talk = await bo.ask("POST", `${acme}/direct-messages`, {
    people: [anasId],
  });
  const messages = `${acme}/channels/${talk.id}/messages`;
  const id = crypto.randomUUID();
  await bo.ask("POST", messages, { id, text: "Which color?" });
  const answer = (text: string) =>
    ana.ask("POST", `${messages}/${id}/replies`, {
      id: crypto.randomUUID(),
      text,
    });

  await answer("Red");
  const told = "Ana replied in a thread in a direct message: Red";
  await expect.poll(() => shownIn(page)).toEqual([told]);
  await page.evaluate(() =>
    (window as unknown as Pretending).shown.at(-1)?.onclick?.(),
  );
  await expect(page).toHaveURL(new RegExp(`/c/${talk.id}/t/${id}$`));
  await bo.sees("Red");
  await expect.poll(() => shownIn(page)).toEqual([]); // read, so it goes
  await answer("Or blue");
  await expect.poll(() => dealtWith(page)).toBe(2);
  expect(await shownIn(page)).toEqual([]);
});

test("a browser that blocks them says how to change that", async ({ open }) => {
  const ana = await open("Ana");
  await pretend(ana.page.context(), "denied");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.page.getByRole("link", { name: /^Inbox/ }).click();
  await ana.page.getByRole("link", { name: "Notification settings" }).click();
  await ana.button("Allow notifications").click();
  await expect(
    ana.page.getByText("This browser blocks notifications from Workngn."),
  ).toBeVisible();
  await expect(ana.button("Allow notifications")).toBeHidden();
});

test("the keyboard follows the notification buttons", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  await ana.page.getByRole("link", { name: /^Inbox/ }).click();
  await ana.page.getByRole("link", { name: "Notification settings" }).click();
  await expect(ana.heading("Notifications")).toBeVisible();
  await expect(ana.button("Pause for 4 hours")).toBeVisible();
  for (const name of ["Pause for 1 hour", "Turn off notifications"]) {
    await ana.button(name).press("Enter");
    await expect(ana.button("Turn on notifications")).toBeFocused();
    await ana.page.keyboard.press("Enter");
    await expect(ana.button("Pause for 30 minutes")).toBeFocused();
  }
});

test("groups of three and four with two Cems at 390 pixels", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const cem = await open("Cem");
  const dan = await open("Dan");
  const invite = await ana.createInviteLink();
  await cem.joinWith(invite, "Acme");
  await dan.joinWith(invite, "Acme");
  await dan.ask("PUT", "/me/name", { name: "Cem" });
  const { page } = ana;
  const acme = `/workspaces/${new URL(page.url()).pathname.split("/")[2]}`;
  await pretend(page.context(), "granted");
  await page.evaluate(() => localStorage.setItem("pretend", "granted"));
  await page.reload();
  await page.getByRole("link", { name: "New message" }).press("Enter");
  await expect(
    page.getByText(/With one more person, a new conversation begins/),
  ).toBeVisible();
  const people = await Promise.all(
    [ana, cem, dan].map(async (person) => (await person.ask("GET", "/me")).id),
  );
  const twoCems = /Bo, Cem \(joined [^)]+\), Cem \(joined [^)]+\)/;
  for (const size of [3, 4]) {
    const talk = await bo.ask("POST", `${acme}/direct-messages`, {
      people: people.slice(0, size - 1),
    });
    await bo.ask("POST", `${acme}/channels/${talk.id}/messages`, {
      id: crypto.randomUUID(),
      text: `Hello ${size}`,
    });
    const names = size === 3 ? "Bo, Cem" : "Bo, Cem, Cem";
    await expect
      .poll(() => shownIn(page))
      .toContain(`Bo wrote to you in your group with ${names}: Hello ${size}`);
    const row = page
      .getByRole("navigation", { name: "Direct messages" })
      .locator(`a[href$="/c/${talk.id}"]`);
    await expect(row.locator(".w-sign-group")).toHaveText(String(size - 1));
    // Two people called Cem are told apart by when they joined.
    await expect(row).toContainText(size === 3 ? names : twoCems);
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await page.keyboard.press("ControlOrMeta+k");
  const jump = page.getByRole("dialog", { name: "Jump to" });
  await jump.getByRole("combobox").fill("Bo Cem");
  const groups = jump.getByRole("option");
  await expect(groups).toHaveCount(2);
  const three = groups.filter({ hasText: /^2/ });
  await expect(three).toContainText("Bo, Cem");
  await expect(groups.filter({ hasText: /^3/ })).toContainText(twoCems);
  if ((await three.getAttribute("aria-selected")) !== "true")
    await page.keyboard.press("ArrowDown");
  await expect(three).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("Enter");
  await ana.sees("Hello 3");
  const heading = page.getByRole("heading", {
    name: /^Bo, Cem \(joined [^)]+\)$/,
  });
  await expect(heading.locator(".w-sign-group")).toHaveText("2");
  await expect(
    page.getByRole("textbox", { name: /^Message Bo, Cem / }),
  ).toHaveAccessibleName(/^Message Bo, Cem \(joined [^)]+\)$/);
  await expect(page.getByText("Hello 4", { exact: true })).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );
});

test("Bo finds where to get notifications and how to start a project on a phone", async ({
  open,
}) => {
  const { bo } = await startTeam(open, { phone: true });
  const { page } = bo;
  await openMenu(page);
  await page.getByRole("link", { name: /^Inbox/ }).tap();
  await page.getByRole("link", { name: "Notification settings" }).tap();
  await expect(
    page.getByText("This browser can’t show notifications."),
  ).toBeVisible();
  await expect(
    page.getByText("a browser on a computer or the desktop app"),
  ).toBeVisible();
  await expect(page.getByText("Your inbox keeps everything")).toBeVisible();
  await expect(bo.heading("Settings for all your devices")).toBeVisible();
  await expect(bo.button("Pause for 30 minutes")).toBeEnabled();

  await openMenu(page);
  await page.getByRole("link", { name: "All projects", exact: true }).tap();
  await expect(bo.heading("No projects yet")).toBeVisible();
  await expect(page.getByText("Everyone can create one")).toBeVisible();
  await expect(
    page.getByText(
      "Choose a home channel for conversations about the tickets.",
    ),
  ).toBeVisible();
  await expect(bo.button("Create project")).toBeEnabled();
});

test("a notification can end with an emoji in place 200", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  await pretend(page.context(), "granted");
  await page.reload();
  await page.getByRole("link", { name: /^Inbox/ }).click();
  await page.getByRole("link", { name: "Notification settings" }).click();
  await bo.button("Allow notifications").click();
  await expect(
    page.getByText("This browser may show notifications."),
  ).toBeVisible();
  const words = `${"a".repeat(190)}🙂`;
  await ana.say(`<@channel> ${words}`);
  await expect
    .poll(() => shownIn(page))
    .toEqual([`Ana mentioned you in #general: @channel ${words}`]);
});

test("the workspace follows Bo across three tabs and a keyboard switch", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page, writeBox } = bo;
  const club = `Club ${"x".repeat(75)}`;
  const beta = await bo.ask("POST", "/workspaces", { name: "Beta" });
  const third = await bo.ask("POST", "/workspaces", { name: club });
  await pretend(page.context(), "granted");
  await page.evaluate(() => localStorage.setItem("pretend", "granted"));
  page.on("dialog", (dialog) => dialog.accept());
  await page.reload();
  const chooser = page.getByRole("combobox", {
    name: "Workspace",
    exact: true,
  });
  await expect(page).toHaveTitle("#general – Acme – Workngn");
  await writeBox.fill("For Acme");
  await chooser.selectOption("Beta");
  await expect(page).toHaveTitle("#general – Beta – Workngn");
  await expect(writeBox).toHaveValue("");
  await writeBox.fill("For Beta");
  const betaLink = page.url();
  await page.getByRole("link", { name: "Members" }).click();
  await expect(page).toHaveTitle("Members – Beta – Workngn");
  await chooser.selectOption(club);
  await expect(page.getByRole("main")).toHaveAccessibleName(club);
  await expect(writeBox).toHaveValue("");
  await writeBox.fill("For the club");
  await page.reload();
  await expect(writeBox).toHaveValue("For the club");
  await page.setViewportSize({ width: 360, height: 740 });
  await expect(page.locator(".w-phone-place")).toContainText(club);
  await page.keyboard.press("ControlOrMeta+k");
  const jump = page.getByRole("dialog", { name: "Jump to" });
  await jump.getByRole("combobox").fill("Beta");
  await expect(jump.getByRole("option", { name: /Beta/ })).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(page).toHaveTitle("Members – Beta – Workngn");
  await page.goto(betaLink);
  await expect(writeBox).toHaveValue("For Beta");
  await page.setViewportSize({ width: 1280, height: 800 });
  await chooser.selectOption("Acme");
  await expect(writeBox).toHaveValue("For Acme");
  await page.getByRole("link", { name: "Members" }).click();
  await expect(bo.heading("Members")).toBeVisible();

  const second = await page.context().newPage();
  const last = await page.context().newPage();
  await second.goto(`/w/${beta.id}`);
  await last.goto(`/w/${third.id}`);
  await expect(second).toHaveTitle("#general – Beta – Workngn");
  await expect(last).toHaveTitle(`#general – ${club} – Workngn`);
  await ana.say("<@channel> Lunch?");
  await expect
    .poll(() => shownIn(page, second, last))
    .toEqual(["Ana mentioned you in #general – Acme: @channel Lunch?"]);
  await last.close();
  await second.close();
});

test("turning off notices and leaving Acme keep Beta's settings and draft", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page, writeBox } = bo;
  await bo.ask("POST", "/workspaces", { name: "Beta" });
  await pretend(page.context(), "granted");
  page.on("dialog", (dialog) => dialog.accept());
  await page.reload();
  const chooser = page.getByRole("combobox", {
    name: "Workspace",
    exact: true,
  });
  const notifications = async (name: string) => {
    await page.getByRole("link", { name: /^Inbox/ }).click();
    await page.getByRole("link", { name: "Notification settings" }).click();
    await expect(page).toHaveTitle(`Notifications – ${name} – Workngn`);
  };
  await writeBox.fill("Old Acme draft");
  await notifications("Acme");
  await bo.button("Turn off notifications").click();
  await expect(
    page.getByText("Notifications from this workspace are off."),
  ).toBeVisible();
  await chooser.selectOption("Beta");
  await expect(writeBox).toHaveValue("");
  await writeBox.fill("Beta draft");
  await notifications("Beta");
  await expect(
    page.getByText("Notifications from this workspace are on."),
  ).toBeVisible();
  await chooser.selectOption("Acme");
  await expect(
    page.getByText("Notifications from this workspace are off."),
  ).toBeVisible();
  await page.getByRole("link", { name: "Members" }).click();
  await bo.button("Leave workspace").click();
  await bo.button("Leave workspace").click();
  await expect(chooser.getByRole("option", { name: "Acme" })).toHaveCount(0);
  await expect(
    page.getByRole("main").getByRole("link", { name: "Beta" }),
  ).toBeVisible();
  const { pathname, hash } = new URL(await ana.createInviteLink());
  await page.goto(pathname + hash);
  await expect(page).toHaveTitle("Join Acme – Workngn");
  await bo.button("Join Acme").click();
  await expect(page).toHaveTitle("#general – Acme – Workngn");
  await expect(writeBox).toHaveValue("");
  await chooser.selectOption("Beta");
  await expect(page).toHaveTitle("Notifications – Beta – Workngn");
  await page.getByRole("link", { name: /^# general/ }).click();
  await expect(writeBox).toHaveValue("Beta draft");
});

test("from a noisy channel to a quiet night and one new alert", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  const context = page.context();
  await pretend(context, "granted");
  await page.evaluate(() => localStorage.setItem("pretend", "granted"));
  await page.clock.install();
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.reload();
  await page.getByRole("link", { name: "Members" }).click();
  const { id } = await bo.ask("GET", "/me");
  const mention = (text: string) => ana.say(`<@person:${id}> ${text}`);
  await mention("Long discussion");
  await expect
    .poll(() => shownIn(page))
    .toEqual(["Ana mentioned you in #general: @Bo Long discussion"]);
  await page.evaluate(() =>
    (window as unknown as Pretending).shown[0]?.onclick?.(),
  );
  const settings = page.getByText("Channel settings");
  const choice = page.getByLabel("Notifications", { exact: true });
  const channel = page.getByRole("link", { name: /^# general/ });
  await settings.click();
  await choice.selectOption("Muted");
  await expect(channel).toHaveAccessibleName(/Muted/);
  await expect(page.getByText(/@channel doesn't reach you/)).toBeVisible();
  await settings.click();
  await expect(page.getByText(/^If you stop, mentions by name/)).toBeVisible();
  await bo.button("Stop following").click();
  await expect(bo.button("Follow thread")).toBeVisible();

  const inbox = page.getByRole("link", { name: /^Inbox/ });
  await inbox.click();
  await page.getByRole("link", { name: "Notification settings" }).click();
  const second = await context.newPage();
  await second.goto(page.url());
  const tabs = [page, second];
  const morning = await page.evaluate(() => {
    const end = new Date();
    end.setDate(end.getDate() + 1);
    end.setHours(8, 0, 0, 0);
    return {
      time: end.getTime(),
      label: end.toLocaleString(undefined, {
        weekday: "long",
        hour: "numeric",
        minute: "2-digit",
      }),
    };
  });
  await bo.button("Pause until tomorrow, 8:00").click();
  for (const tab of tabs) {
    await expect(tab.getByText(`Paused until ${morning.label}.`)).toBeVisible();
    await expect(
      tab.getByRole("link", { name: "Notifications paused" }),
    ).toBeVisible();
  }

  // Both tabs learn about the night's mail only after waking. The server's
  // clock stays put, so give the morning message the time of the two tabs.
  let wake!: () => void;
  const sleeping = new Promise<void>((resolve) => {
    wake = resolve;
  });
  for (const tab of tabs) {
    await tab.route("**/workspaces/*/inbox", async (route) => {
      await sleeping;
      const response = await route.fetch();
      const json = await response.json();
      for (const item of json.items) {
        // Use a real inbox change to stand in for an agent asking to run a command.
        if (item.message?.text.endsWith("Overnight")) {
          item.kind = "run_asks";
          item.message = undefined;
          item.about = "project/ticket/1";
          item.text = "Claude needs your permission on PAY-1";
        }
        if (item.message?.text.endsWith("Good morning"))
          item.createdAt = new Date(morning.time).toISOString();
      }
      await route.fulfill({ response, json });
    });
  }
  try {
    await ana.say("<@channel> Quiet");
    await mention("Overnight");
    await ana.hasSentAll();
    await expect(inbox).toHaveAccessibleName("Inbox 2 waiting for you");
    const now = await page.evaluate(() => Date.now());
    await page.clock.fastForward(morning.time - now + 1000);
  } finally {
    wake();
  }
  for (const tab of tabs) {
    await expect(tab.getByText("Notifications paused")).toHaveCount(0);
    await expect(
      tab.getByText("Notifications from this workspace are on."),
    ).toBeVisible();
  }
  await inbox.click();
  await expect(
    page.getByText("Claude needs your permission on PAY-1"),
  ).toBeVisible();
  await expect(page.getByRole("link", { name: "Open question" })).toBeVisible();
  await page.getByRole("link", { name: "Notification settings" }).click();
  await page.getByLabel(/^Show the message in notifications/).uncheck();
  await expect(second.getByLabel(/^Show the message/)).not.toBeChecked();
  await mention("Good morning");
  await expect
    .poll(() => shownIn(...tabs))
    .toEqual(["New message in Workngn: "]);
  await expect.poll(() => dealtWith(page)).toBe(2);

  await second
    .getByRole("button", { name: "Turn off notifications", exact: true })
    .click();
  await expect(
    page.getByText("Notifications from this workspace are off."),
  ).toBeVisible();
  await channel.click();
  await settings.click();
  await choice.selectOption("All messages");
  await expect(channel).toHaveAccessibleName(/All messages/);
  await expect(
    second.getByRole("link", { name: /^# general/ }),
  ).toHaveAccessibleName(/All messages/);
  await second.close();
});

test("a late pause reply cannot undo a restart in another tab", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  await page.getByRole("link", { name: /^Inbox/ }).click();
  await page.getByRole("link", { name: "Notification settings" }).click();
  const second = await page.context().newPage();
  await second.goto(page.url());
  let release!: () => void;
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route("**/workspaces/*/notifications", async (route) => {
    const response = await route.fetch();
    await held;
    await route.fulfill({ response });
  });
  try {
    await bo.button("Pause for 1 hour").click();
    await expect(page.getByText("Saving…")).toBeVisible();
    await expect(page.getByText(/^Paused until /)).toBeVisible();
    await second.getByRole("button", { name: "Turn on notifications" }).click();
    await expect(bo.button("Pause for 1 hour")).toBeVisible();
  } finally {
    release();
  }
  await expect(page.getByText("Saving…")).toBeHidden();
  await expect(bo.button("Pause for 1 hour")).toBeVisible();
  await second.close();
});

test("allowing a blocked site takes effect on return without another prompt", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  await pretend(page.context(), "denied");
  await page.reload();
  await page.getByRole("link", { name: /^Inbox/ }).click();
  await page.getByRole("link", { name: "Notification settings" }).click();
  await bo.button("Allow notifications").click();
  await expect(page.getByText(/This browser blocks/)).toBeVisible();
  await page.evaluate(() => {
    localStorage.setItem("pretend", "granted");
    window.dispatchEvent(new Event("focus"));
  });
  await expect(
    page.getByText("This browser may show notifications."),
  ).toBeVisible();
  const asked = await page.evaluate(
    () => (window as unknown as Pretending).asked,
  );
  expect(asked).toBe(1);
  await ana.say("<@channel> Back");
  await expect
    .poll(() => shownIn(page))
    .toEqual(["Ana mentioned you in #general: @channel Back"]);
});

test("Done on the phone beats a late notification on the laptop", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  await pretend(page.context(), "granted");
  await page.reload();
  const inbox = page.getByRole("link", { name: /^Inbox/ });
  await inbox.click();
  await page.getByRole("link", { name: "Notification settings" }).click();
  await bo.button("Allow notifications").click();
  const phone = await open("Bo", { phone: true });
  await phone.signIn("some other random words");
  await openMenu(phone.page);
  await phone.page.getByRole("link", { name: /^Inbox/ }).click();
  await expect(phone.heading("Nothing waits for you")).toBeVisible();

  // Closing a notification replaces the list. Keep the first list to catch a flash.
  const first = await page.evaluateHandle(
    () => (window as unknown as Pretending).shown,
  );
  // Hold the last look at the inbox, after the laptop has claimed the item.
  let release = () => {};
  const delayed = new Promise<void>((resolve) => {
    release = resolve;
  });
  let held = false;
  await page.route(/\/inbox$/, async (route) => {
    if (held || (await dealtWith(page)) === 0) return route.continue();
    const response = await route.fetch();
    held = true;
    await delayed;
    await route.fulfill({ response });
  });
  try {
    await ana.say("<@channel> Already settled");
    await expect.poll(() => held).toBe(true);
    await expect(inbox).toHaveAccessibleName("Inbox 1 waiting for you");
    await phone.page.getByRole("button", { name: /^Mark as done/ }).click();
    await expect(inbox).toHaveAccessibleName("Inbox");
  } finally {
    release();
  }
  // Another notification proves that the laptop has gone on listening.
  await ana.say("<@channel> Still waiting");
  await expect
    .poll(() => shownIn(page))
    .toEqual(["Ana mentioned you in #general: @channel Still waiting"]);
  expect(await first.evaluate((items) => items.map((one) => one.body))).toEqual(
    ["@channel Still waiting"],
  );
  await first.dispose();
});
