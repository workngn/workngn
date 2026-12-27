import { expect, type Page, type WebSocketRoute } from "@playwright/test";
import { startTeam, test } from "./journey";
import { accountButton, openAccount, openMenu } from "./menu";
import type { Person } from "./person";
import { threadsOf } from "./thread";
import {
  afterAnswer,
  afterMessage,
  afterPaint,
  pastReadWindow,
  wheel,
} from "./wait";

// What counts as read, and that marks never move what someone reads. unread.spec.ts has the
// ordinary ways through unread messages.

const channelLink = ({ page }: Person, name: string) =>
  page
    .getByRole("navigation", { name: "Channels" })
    .getByRole("link", { name, exact: true });
const read = (person: Person) => channelLink(person, "# general");
const unread = (person: Person) => channelLink(person, "# general New");
const line = ({ page }: Person) =>
  page.getByRole("separator", { name: "New messages" });
const leave = async ({ page }: Person) => {
  await openMenu(page); // closed on a narrow screen
  await page
    .getByRole("navigation", { name: "Channels" })
    .getByRole("link", { name: "All channels" })
    .click();
};
const toTheEnd = ({ page }: Person) =>
  page.evaluate(() => scrollTo(0, document.body.scrollHeight));
const tall = (text: string) => `${text}\nsecond line\nthird line\nlast line`;
const many = (count: number, name = "Ana") =>
  Array.from({ length: count }, (_, i) => `${name} ${i + 1}`);

/** The place of a message on the screen. */
const placeOf = async (person: Person, text: string) =>
  (await person.message(text).boundingBox())?.y ?? Number.NaN;
/** The message under the line for new ones. */
const firstNewOf = async ({ page }: Person) => {
  const rows = page.locator(".channel .messages > li");
  const texts = await rows.allInnerTexts();
  return texts[texts.findIndex((text) => text.trim() === "New") + 1] ?? "";
};
/** The local mark can disappear before the server has saved the last message. */
function savedMarks({ page, ask }: Person) {
  const saved = new Set<number>();
  page.on("response", (reply) => {
    if (reply.ok() && reply.url().endsWith("/read"))
      saved.add(reply.request().postDataJSON().upTo);
  });
  return async (text: string) => {
    const [, , workspace, , channel] = new URL(page.url()).pathname.split("/");
    const { messages } = await ask(
      "GET",
      `/workspaces/${workspace}/channels/${channel}/messages`,
    );
    const message = messages.find((one: { text: string }) => one.text === text);
    await expect.poll(() => saved.has(message.number), text).toBe(true);
    return message.number;
  };
}

/** Stands between a page and its live updates. "change" returns what the page gets instead. */
async function standBetween(page: Page) {
  let change = (frame: string): string | undefined => frame;
  let live: WebSocketRoute | undefined;
  await page.routeWebSocket(/\/live/, (route) => {
    live = route;
    const server = route.connectToServer();
    server.onMessage((frame) => {
      const next = change(String(frame));
      if (next !== undefined) route.send(next);
    });
  });
  await page.reload();
  return {
    pass: () => {
      change = (frame) => frame;
    },
    use: (next: typeof change) => {
      change = next;
    },
    say: (frame: object) => live?.send(JSON.stringify(frame)),
  };
}

/** Holds the answers of some requests, until the function it returns is called. */
async function hold(page: Page, address: RegExp, method: string) {
  let release = () => {};
  const held = new Promise<void>((go) => {
    release = go;
  });
  await page.route(address, async (route) => {
    if (route.request().method() !== method) return route.continue();
    const response = await route.fetch();
    await held;
    await route.fulfill({ response }).catch(() => {}); // the page may be gone
  });
  return release;
}

test("what Bo read isn't marked for the next person", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const marks: string[] = [];
  bo.page.on("request", (request) => {
    if (request.url().endsWith("/read")) marks.push(request.method());
  });
  const answer = await hold(bo.page, /\/read$/, "PUT");
  await ana.say("One");
  await expect.poll(() => marks.length).toBe(1);
  await ana.say("Two"); // this mark waits for the answer
  await bo.sees("Two");
  await openAccount(bo.page);
  await bo.button("Sign out").click();
  await bo.page.getByLabel("Email").fill("ana@example.com");
  await bo.page.getByLabel("Password").fill("a few random words");
  await bo.button("Sign in").click();
  await expect(accountButton(bo.page)).toBeVisible();
  await afterAnswer(bo.page, bo.page.waitForResponse("**/read"), answer);
  await pastReadWindow(bo.page);
  expect(marks).toHaveLength(1);
});

test("a page that missed messages marks nothing until it has them", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const saved = savedMarks(bo);
  await ana.sayAll(many(30, "Before"));
  await bo.sees("Before 30");
  await expect(read(bo)).toBeVisible();
  await saved("Before 30");
  const live = await standBetween(bo.page);
  await expect(bo.message("Before 30")).toBeInViewport();
  await expect(read(bo)).toBeVisible();

  let number = 0;
  live.use((frame) => {
    const update = JSON.parse(frame);
    if (update.kind === "message_sent" && update.message?.text === "Ana 30")
      number = update.number;
    return undefined; // lost
  });
  await ana.sayAll(many(30));
  await ana.hasSentAll();
  await expect(ana.message("Ana 30")).toHaveCount(1);
  await expect.poll(() => number).toBeGreaterThan(0);
  const answer = await hold(bo.page, /\/messages$/, "GET");
  live.pass();
  live.say({ kind: "ready", number, reload: true });
  await ana.say("One more");
  await bo.sees("One more");
  await bo.doesNotSee("Ana 30");
  await pastReadWindow(bo.page);
  await expect(unread(bo)).toBeVisible();
  await expect(line(bo)).toHaveCount(0); // it would be in the wrong place

  answer();
  await bo.sees("Ana 30");
  await expect(unread(bo)).toBeVisible();
  // The line comes after what he sees now, so none of the missed ones was skipped.
  await expect(line(bo)).toHaveCount(1);
  const first = await firstNewOf(bo);
  const place = Number(/^Ana (\d+)$/m.exec(first)?.[1]);
  expect(place).toBeLessThan(20);
  await expect(
    bo.message(place > 1 ? `Ana ${place - 1}` : "Before 30"),
  ).toBeInViewport();
});

test("a new message doesn't move what Bo reads, though the line moves", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.saveAll(many(30));
  await bo.sees("Ana 30");
  await expect(read(bo)).toBeVisible();
  await leave(bo);
  await ana.saveAll(["New 1", ...many(45, "Later")]);
  await unread(bo).click();
  await expect(line(bo)).toBeInViewport();
  // He reads everything, and goes back to somewhere below the line.
  for (let i = 0; i < 40; i++) {
    await bo.page.mouse.move(600, 300);
    await wheel(bo.page, 150);
  }
  await expect(read(bo)).toBeVisible();
  await wheel(bo.page, -600);
  await expect(line(bo)).not.toBeInViewport();
  const before = await placeOf(bo, "Later 30");

  await ana.say("Newest");
  await expect(unread(bo)).toBeVisible();
  await expect(line(bo)).toHaveCount(1);
  expect(await placeOf(bo, "Later 30")).toBeCloseTo(before, 0);
  // The line isn't where it was, but above the message that is new now.
  const texts = await bo.page
    .locator(".channel .messages > li")
    .allInnerTexts();
  expect(texts[texts.indexOf("New") + 1]).toContain("Newest");
});

test("what is unread can come late, and moves nothing", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const saved = savedMarks(bo);
  await ana.say("Before");
  await expect(bo.message("Before")).toHaveCount(1);
  await expect(read(bo)).toBeVisible();
  await saved("Before");
  await leave(bo);
  await ana.sayAll(many(30));
  await ana.hasSentAll();
  const live = await standBetween(bo.page);
  let state = "";
  live.use((frame) => {
    if (JSON.parse(frame).kind !== "own_state") return frame;
    state = frame;
    return undefined;
  });
  await bo.page.reload();
  await read(bo).click();
  await expect(bo.message("Ana 30")).toBeInViewport();
  await expect.poll(() => state).not.toBe("");
  await pastReadWindow(bo.page);
  const before = await placeOf(bo, "Ana 25");
  live.say(JSON.parse(state));
  await expect(bo.button("Go to new messages")).toBeVisible();
  // The buttons need some room at the end, so the text moves up by that and no more.
  const bar = await bo.page.locator(".new-bar").boundingBox();
  const moved = before - (await placeOf(bo, "Ana 25"));
  expect(moved).toBeGreaterThanOrEqual(-1);
  expect(moved).toBeLessThanOrEqual((bar?.height ?? 0) + 1);
  await expect(bo.message("Ana 30")).toBeInViewport({ ratio: 1 });
  await expect(line(bo)).toHaveCount(1);
  await expect(line(bo)).not.toBeInViewport();
});

test("the buttons cover no message on a small screen", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await bo.page.setViewportSize({ width: 320, height: 640 });
  await leave(bo);
  await ana.sayAll(many(60));
  await ana.hasSentAll();
  await openMenu(bo.page); // closed on a screen this narrow
  await unread(bo).click();
  await bo.sees("Ana 60");
  await expect(bo.message("Ana 1")).toBeInViewport();
  await toTheEnd(bo);
  await expect(bo.button("Go to new messages")).toBeVisible();
  const last = await bo.message("Ana 60").boundingBox();
  const button = await bo.button("Go to new messages").boundingBox();
  expect((last?.y ?? 0) + (last?.height ?? 0)).toBeLessThanOrEqual(
    button?.y ?? 0,
  );
  // He is still at the end, so he sees what comes.
  await ana.say("Newest");
  await expect(bo.message("Newest")).toBeInViewport({ ratio: 1 });
});

test("nothing is read in a hidden tab", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await expect(read(bo)).toBeVisible();
  // The window can still have the focus, for example with its page list open.
  await bo.page.evaluate(() => {
    document.hasFocus = () => true;
    Object.defineProperty(document, "visibilityState", {
      configurable: true,
      get: () => "hidden",
    });
  });
  await ana.say("One");
  await bo.sees("One");
  await expect(unread(bo)).toBeVisible();
  await pastReadWindow(bo.page);
  await expect(unread(bo)).toBeVisible();
});

test("a message taller than the screen is read at its end", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.say("Before");
  await bo.sees("Before");
  await expect(read(bo)).toBeVisible();
  await leave(bo);
  const long = Array.from({ length: 60 }, (_, i) => `row ${i + 1}`).join("\n");
  await ana.say(long);
  await ana.hasSentAll();
  await unread(bo).click();
  await expect(line(bo)).toBeInViewport();
  await pastReadWindow(bo.page);
  await expect(unread(bo), "its end isn't in view").toBeVisible();
  await expect(bo.button("Go to new messages")).toHaveCount(0); // he is there
  await toTheEnd(bo);
  await expect(read(bo)).toBeVisible();
});

test("scrolling in a thread reads its replies", { tag: "@webkit" }, async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await bo.say("Lunch?");
  await ana.sees("Lunch?");
  const anas = threadsOf(ana);
  const bos = threadsOf(bo);
  const newReplies = channelLink(bo, "New replies in a thread in #general");
  await anas.open("Lunch?");
  for (let i = 1; i <= 10; i++) await anas.reply(tall(`Ana ${i}`));
  await ana.hasSentAll();
  await expect(newReplies).toBeVisible();
  await newReplies.click();
  await expect(bos.panel.getByRole("separator")).toBeVisible();
  await bos.standsStill();
  await pastReadWindow(bo.page);
  await expect(newReplies, "most are further down").toBeVisible();
  const height = await bos.body.evaluate((box) => box.scrollHeight);
  for (let y = 0; y < height; y += 150) {
    await bos.body.evaluate((box, by) => box.scrollTo(0, by), y);
    await afterPaint(bo.page);
  }
  await expect(newReplies).toHaveCount(0);
});

test("a mark that still waits is sent when the page closes", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const phone = await open("Bo", { phone: true });
  await phone.signIn("some other random words");
  await leave(phone);
  const marks: string[] = [];
  bo.page.on("request", (request) => {
    if (request.url().endsWith("/read")) marks.push(request.method());
  });
  await hold(bo.page, /\/read$/, "PUT"); // so the second mark can't leave yet
  await ana.say("One");
  await expect.poll(() => marks.length).toBe(1);
  await ana.say("Two");
  await bo.sees("Two");
  await openMenu(phone.page);
  await expect(unread(phone)).toBeVisible();
  await bo.page.unroute(/\/read$/);
  await bo.page.goto("about:blank");
  await expect(read(phone)).toBeVisible();
});

test("a slow new channel doesn't pull Bo back", async ({ open }) => {
  const { bo } = await startTeam(open);
  await leave(bo);
  const answer = await hold(bo.page, /\/channels$/, "POST");
  const created = bo.page.waitForResponse(
    (response) => response.request().method() === "POST",
  );
  await bo.button("Create channel").click();
  await bo.page.getByLabel("Name").fill("slow");
  await bo.button("Create channel").click();
  await read(bo).click();
  await expect(bo.heading("# general")).toBeVisible();
  await afterAnswer(bo.page, created, answer);
  await expect(channelLink(bo, "# slow")).toBeVisible();
  await expect(bo.heading("# general")).toBeVisible();

  // Whoever waits for it does get there.
  await leave(bo);
  await bo.button("Create channel").click();
  await bo.page.getByLabel("Name").fill("quick");
  await bo.button("Create channel").click();
  await expect(bo.heading("# quick")).toBeVisible();
});

test("a message that the buttons cover isn't read", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const phone = await open("Bo", { phone: true });
  let readTo = 0;
  phone.page.on("websocket", (socket) => {
    if (!socket.url().includes("/live")) return;
    socket.on("framereceived", ({ payload }) => {
      const update = JSON.parse(String(payload));
      if (update.kind === "own_state")
        readTo = update.state.unread[0]?.readTo ?? 0;
    });
  });
  await phone.signIn("some other random words");
  await leave(phone);
  await ana.sayAll(many(20, "Before"));
  await bo.sees("Before 20");
  await openMenu(phone.page);
  await expect(read(phone)).toBeVisible();
  await leave(bo);
  await ana.sayAll(many(24).map((text) => `${text}\nsecond line`));
  await ana.hasSentAll();

  // The screen ends right between two messages. Exactly the messages above the buttons are read.
  await bo.page.setViewportSize({ width: 1280, height: 706 });
  const saved = savedMarks(bo);
  await unread(bo).click();
  await expect(bo.button("Go to new messages")).toBeVisible();
  const bar = await bo.page.locator(".new-bar").boundingBox();
  let inView = 0;
  for (let i = 1; i <= 24; i++) {
    const row = await bo.message(`Ana ${i} second line`).boundingBox();
    if (row && bar && row.y + row.height <= bar.y + 1) inView = i;
  }
  expect(inView).toBeGreaterThan(2);
  expect(inView).toBeLessThan(24);
  const last = await saved(`Ana ${inView}\nsecond line`);
  await expect.poll(() => readTo).toBe(last);
  await openMenu(phone.page);
  await unread(phone).click();
  await expect(line(phone)).toBeVisible();
  expect(await firstNewOf(phone)).toContain(`Ana ${inView + 1}\n`);

  // He sees the rest at the end, and nothing is left.
  for (let y = 0; y < 3000; y += 150) {
    await bo.page.evaluate((by) => scrollTo(0, by), y);
    await afterPaint(bo.page);
  }
  await expect(read(bo)).toBeVisible();
  await expect(bo.page.locator(".new-bar")).toBeHidden();
});

test("the buttons come once and don't flicker, whatever they cover", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const problems: string[] = [];
  bo.page.on("pageerror", (error) => problems.push(error.message));
  for (let height = 700; height <= 800; height += 20) {
    await leave(bo);
    await ana.saveAll(
      many(40, `At ${height}`).map((text) => `${text}\nsecond line`),
    );
    await bo.page.setViewportSize({ width: 1280, height });
    await unread(bo).click();
    await expect(line(bo)).toBeInViewport();
    const observer = await bo.page.evaluateHandle(() => {
      let count = 0;
      const below = document.querySelector(".channel .below") as Element;
      const watch = new MutationObserver((list) => {
        count += list.length;
      });
      watch.observe(below, { childList: true });
      return () => {
        watch.disconnect();
        return count;
      };
    });
    await afterMessage(ana, bo, `After ${height}`);
    await afterPaint(bo.page);
    const changes = await observer.evaluate((stop) => stop());
    await observer.dispose();
    expect(changes, `at ${height} pixels`).toBe(0);
    await toTheEnd(bo);
    await bo.button("Mark channel as read").click();
    await expect(read(bo)).toBeVisible();
  }
  expect(problems).toEqual([]);
});

test("the channel's name never covers the line for new messages on a phone", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const { page } = bo;
  await ana.sayAll(many(3));
  await bo.sees("Ana 3");
  await leave(bo);
  await ana.sayAll(many(20, "New"));
  await ana.hasSentAll();
  await openMenu(page);
  await unread(bo).click();
  await expect(line(bo)).toBeVisible();
  await expect(line(bo)).toBeInViewport();
  await afterPaint(page);
  const name = await page.locator(".channel > header").boundingBox();
  const place = await line(bo).boundingBox();
  expect(place?.y).toBeGreaterThanOrEqual((name?.y ?? 0) + (name?.height ?? 0));
  await expect(line(bo)).toBeInViewport();
  expect(name?.height).toBeLessThan(130); // it leaves room to read
});

for (const phone of [false, true]) {
  test(`the last pixels of a channel stay still${phone ? " on a phone" : ""}`, async ({
    open,
  }) => {
    const { ana, bo } = await startTeam(open, { phone });
    const problems: string[] = [];
    bo.page.on("pageerror", (error) => problems.push(error.message));
    await leave(bo);
    await ana.saveAll(many(30));
    if (phone) await openMenu(bo.page);
    await unread(bo).click();
    await expect(line(bo)).toBeInViewport();
    // The buttons come and go here. If that moved the messages, it could go on without end.
    for (let left = 2000; left >= 0; left -= left > 200 ? 200 : 5) {
      const before = await bo.page.evaluate((pixels) => {
        const { scrollHeight } = document.documentElement;
        const end = scrollHeight - innerHeight;
        if (end - pixels > scrollY) scrollTo(0, end - pixels);
        return scrollY;
      }, left);
      await afterPaint(bo.page);
      const moved = Math.abs((await bo.page.evaluate(() => scrollY)) - before);
      expect(problems, `${left} pixels before the end`).toEqual([]);
      expect(moved, `${left} pixels before the end`).toBeLessThan(1);
    }
    await expect(bo.message("Ana 30")).toBeInViewport();
    if (phone) await openMenu(bo.page);
    await expect(read(bo)).toBeVisible();
  });
}
