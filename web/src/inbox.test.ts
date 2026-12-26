import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import type { Channel } from "./channels";
import { InboxLink, InboxList, type ListProps } from "./InboxPage";
import {
  addEarlier,
  createInbox,
  firstOf,
  type InboxItem,
  type InboxView,
  listDownTo,
  markAllDone,
  markDone,
  mergeInbox,
  newItems,
  placeOf,
  preview,
  readInbox,
  refreshCompletions,
  showNew,
  updateMessage,
} from "./inbox";
import type { Message } from "./messages";

const url = "http://test.local";
const inbox = `${url}/api/v1/workspaces/1/inbox`;
const bo = { id: "8", name: "Bo" };
const message: Message = {
  id: "m1",
  number: 3,
  author: bo,
  text: "Can you look?",
  sentAt: "2027-01-02T09:12:00Z",
};
const item = (id: string, change: Partial<InboxItem> = {}): InboxItem => ({
  id,
  kind: "mention",
  createdAt: "2027-01-02T09:12:00Z",
  channelId: "5",
  message: { ...message, id: `m${id}` },
  ...change,
});

/** Pretends to be the server: always gives the same reply, and remembers the request. */
function setup(status: number, body?: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    body === undefined
      ? new Response(null, { status })
      : Response.json(body, { status }),
  );
  const onSignedOut = vi.fn();
  const api = createInbox(
    url,
    "1",
    "ana-1",
    onSignedOut,
    fetchFn as typeof fetch,
  );
  const sent = async () => {
    const request = fetchFn.mock.calls[0]?.[0] as Request;
    // Someone else may have signed in in another tab. Then the server refuses this.
    expect(request.headers.get("Workbench-Account")).toBe("ana-1");
    return `${request.method} ${request.url} ${await request.text()}`;
  };
  return { api, sent, onSignedOut };
}

test("the inbox is loaded in pages", async () => {
  const first = setup(200, { items: [item("9")], earlier: true });
  expect(await first.api.list()).toEqual({
    ok: true,
    rows: [{ ...item("9"), done: false }],
    earlier: true,
  });
  expect(await first.sent()).toBe(`GET ${inbox} `);
  const second = setup(200, { items: [], earlier: false });
  await second.api.list("9");
  expect(await second.sent()).toBe(`GET ${inbox}?before=9 `);
  const done = setup(200, { items: [item("8")], earlier: false });
  expect(await done.api.list("9", true)).toMatchObject({
    rows: [{ id: "8", done: true }],
  });
  expect(await done.sent()).toBe(`GET ${inbox}?before=9&done=true `);
});

test("items are marked as done, taken back, and cleared up to one", async () => {
  const done = setup(204);
  expect(await done.api.setDone("9", true)).toEqual({ ok: true });
  expect(await done.sent()).toBe(`PUT ${inbox}/9/done `);
  const back = setup(204);
  expect(await back.api.setDone("9", false)).toEqual({ ok: true });
  expect(await back.sent()).toBe(`DELETE ${inbox}/9/done `);
  const doneAt = "2027-01-02T09:12:00.123456Z"; // more exact than a Date
  const all = setup(200, { doneAt });
  expect(await all.api.clear("9")).toEqual({ ok: true, doneAt });
  expect(await all.sent()).toBe(`PUT ${inbox}/done {"upTo":"9"}`);
  const undo = setup(204);
  expect(await undo.api.unclear(doneAt)).toEqual({ ok: true });
  expect(await undo.sent()).toBe(`PUT ${inbox}/undone {"doneAt":"${doneAt}"}`);
});

test("a refusal or wrong data never looks like success", async () => {
  const refused = { code: "not_found", message: "It's gone." };
  const no = { ok: false, message: "It's gone." };
  expect(await setup(404, refused).api.list()).toEqual(no);
  expect(await setup(404, refused).api.setDone("9", true)).toEqual(no);
  expect(await setup(404, refused).api.clear("9")).toEqual(no);
  const wrong = {
    ok: false,
    message: "The server can't be reached. Try again in a moment.",
  };
  for (const body of [
    {},
    { items: [item("9")] },
    { items: [{ id: "9" }], earlier: false },
    { items: [item("9", { message: {} as Message })], earlier: false },
  ])
    expect(await setup(200, body).api.list()).toEqual(wrong);
});

test("being signed out is noticed", async () => {
  const { api, onSignedOut } = setup(401, { code: "x", message: "No." });
  await api.list();
  await api.setDone("9", true);
  await api.clear("9");
  expect(onSignedOut).toHaveBeenCalledTimes(3);
});

test("the live state says how many items are open", () => {
  const state = { open: 2, mark: "a" };
  expect(readInbox({ unread: [], inbox: state })).toEqual(state);
  for (const wrong of [undefined, null, {}, { inbox: { open: "2", mark: "" } }])
    expect(readInbox(wrong)).toBeUndefined();
});

type Good = Extract<InboxView, { ok: true }>;
/** A list with these items. "-" in front means done. */
const view = (ids: string, earlier = false): Good => ({
  ok: true,
  rows: ids
    .split(" ")
    .filter(Boolean)
    .map((id) => ({
      ...item(id.replace("-", "")),
      done: id.startsWith("-"),
    })),
  earlier,
});
const ids = (now: InboxView) =>
  now.ok
    ? now.rows.map(({ id, done }) => (done ? `-${id}` : id)).join(" ")
    : now.message;
const merged = (old: Good, next: Good) => mergeInbox(old, next) as Good;

test("new items wait until the person wants to see them", () => {
  const now = merged(view("5 4"), view("7 6 5 4"));
  expect(ids(now)).toBe("5 4");
  expect(newItems(now)).toBe(2);
  const shown = showNew(now) as Good;
  expect(ids(shown)).toBe("7 6 5 4");
  expect(newItems(shown)).toBe(0);
  // One that is gone again before it was shown never appears.
  expect(newItems(merged(now, view("7 5 4")))).toBe(1);
  expect(newItems(merged(now, view("5 4")))).toBe(0);
});

test("an empty inbox shows the first item at once", () => {
  expect(ids(merged(view(""), view("7")))).toBe("7");
  expect(ids(merged(view("5"), view("7")))).toBe("7");
});

test("the list goes down to the last item that the page shows", async () => {
  const pages = [["9", "8"], ["7", "6"], ["5", "4"], ["3"]];
  const asked: (string | undefined)[] = [];
  const list = async (before?: string) => {
    asked.push(before);
    const at = pages.findIndex(([first = ""]) => !before || first < before);
    const rows = (pages[at] ?? []).map((id) => ({ ...item(id), done: false }));
    return { ok: true as const, rows, earlier: at < pages.length - 1 };
  };
  const shown = await listDownTo(list, "6");
  expect(shown.ok && shown.rows.map(({ id }) => id)).toEqual([
    "9",
    "8",
    "7",
    "6",
  ]);
  expect(shown.ok && shown.earlier).toBe(true);
  expect(asked).toEqual([undefined, "8"]);
  asked.length = 0;
  await listDownTo(list, undefined);
  expect(asked).toEqual([undefined]);
  // The last one was done elsewhere, and what is above it was too.
  const less = await listDownTo(
    async () => ({ ok: true, rows: [], earlier: false }),
    "6",
  );
  expect(less).toEqual({ ok: true, rows: [], earlier: false });
});

test("done items stay in their place until new ones are shown", () => {
  const now = merged(view("5 -4 3"), view("5 3"));
  expect(ids(now)).toBe("5 -4 3");
  const more = merged(now, view("6 5 3"));
  expect(ids(more)).toBe("5 -4 3");
  expect(ids(showNew(more))).toBe("6 5 3");
  // Marked as done while the new ones were already loaded
  const later = markDone(more, { ...item("5"), done: false }, true);
  expect(ids(showNew(later))).toBe("6 3");
});

test("what was done or taken back elsewhere follows", () => {
  expect(ids(merged(view("5 4 3"), view("5 3")))).toBe("5 3");
  expect(ids(merged(view("5 -4 3"), view("5 4 3")))).toBe("5 4 3");
  expect(ids(merged(view("5 3"), view("5 4 3")))).toBe("5 4 3");
});

test("the first page says nothing about older items", () => {
  const now = merged(view("5 4 3 2", true), view("5 3", true));
  expect(ids(now)).toBe("5 3 2");
  expect(now.earlier).toBe(true);
  expect(merged(view("5 4 3 2"), view("5 4", true)).earlier).toBe(false);
  expect(merged(view("5 4", true), view("5 4")).earlier).toBe(false);
  expect(merged(view("5 4"), view("5 4 3", true)).earlier).toBe(true);
});

test("earlier items come below, each one once", () => {
  const now = addEarlier(view("5 4", true), view("4 3 2")) as Good;
  expect(ids(now)).toBe("5 4 3 2");
  expect(now.earlier).toBe(false);
});

test("marking one or all as done, and taking one back", () => {
  const row = { ...item("4"), done: false };
  const done = markDone(view("5 4 3"), row, true);
  expect(ids(done)).toBe("5 -4 3");
  expect(ids(markDone(done, row, false))).toBe("5 4 3");
  // The list can be faster than the answer. It must still be possible to take it back.
  expect(ids(markDone(view("5 3"), row, true))).toBe("5 -4 3");
  const all = markAllDone(view("6 3", true), view("5 4 3").rows) as Good;
  expect(ids(all)).toBe("-5 -4 -3"); // the new one waits, also if the change is made again
  expect(newItems(all)).toBe(1);
  expect(markAllDone(all, view("5 4 3").rows)).toEqual(all);
  expect(ids(showNew(all))).toBe("6");
  expect(all.earlier).toBe(false);
});

test("an edited message changes where it is shown", () => {
  const edited = { ...message, id: "m5", text: "Can you look today?" };
  const now = updateMessage(view("5"), edited) as Good;
  expect(now.rows[0]?.message?.text).toBe("Can you look today?");
  const other = updateMessage(view("5"), { ...edited, id: "m2" }) as Good;
  expect(other.rows[0]?.message?.text).toBe("Can you look?");
});

const id = "0190a0b0-0000-7000-8000-000000000008";
const mentioning = (text: string, name = "Bo"): Message => ({
  ...message,
  text,
  mentions: [{ id, name }],
});

test("a preview shows names, and cuts long texts", () => {
  expect(preview(mentioning(`<@person:${id}> and <@channel>, hi`))).toBe(
    "@Bo and @channel, hi",
  );
  expect(preview(mentioning(`<@person:${id}>`, "*Bo*"))).toBe("@\\*Bo\\*");
  // Someone the server doesn't name stays as it was typed.
  expect(preview({ ...message, text: `<@person:${id}>` })).toBe(
    `<@person:${id}>`,
  );
  expect(preview({ ...message, text: "a\nb\nc" })).toBe("a\nb\nc");
  const words = preview({ ...message, text: "word ".repeat(200) });
  expect(words.length).toBeLessThan(410);
  expect(words).toMatch(/word…$/);
  const lines = preview({ ...message, text: "a\n".repeat(20) });
  expect(lines.split("\n")).toHaveLength(6);
  expect(lines).toMatch(/…$/);
  // It never cuts through a sign of two halves.
  expect(preview({ ...message, text: "😀".repeat(500) })).not.toMatch(
    /\p{Surrogate}/u,
  );
});

test("each kind of item opens its own place", () => {
  const reply = { ...message, id: "m2", threadId: "m1" };
  expect(placeOf(item("1"))).toBe("c/5/t/m1");
  expect(placeOf(item("1", { message: reply }))).toBe("c/5/t/m1");
  expect(placeOf(item("1", { kind: "reply", message: reply }))).toBe(
    "c/5/t/m1",
  );
  expect(placeOf(item("1", { kind: "direct" }))).toBe("c/5");
  expect(placeOf(item("1", { kind: "message" }))).toBe("c/5");
  expect(placeOf(item("1", { message: undefined }))).toBeUndefined();
  const given = { kind: "ticket_assigned", message: undefined, about: "p1/t1" };
  expect(placeOf(item("1", given))).toBe("p/p1/t/t1");
  // A kind that this page doesn't know still opens its message.
  expect(placeOf(item("1", { kind: "new", text: "x" }))).toBe("c/5/t/m1");
});

test("the end of an agent's run opens the run", () => {
  const text = "Claude finished APP-12: Paying fails";
  const given = { kind: "run_ended", message: undefined, text };
  const ended = item("1", { ...given, about: "p1/t1/2" });
  expect(placeOf(ended)).toBe("p/p1/t/t1#run-2");
  expect(placeOf({ ...ended, kind: "run_accepted" })).toBe("p/p1/t/t1#run-2");
  expect(placeOf(item("1", { ...given, about: "p1/t1" }))).toBeUndefined();
  const page = drawList({
    ok: true,
    rows: [{ ...ended, done: false }],
    earlier: false,
  });
  expect(page).toContain(text);
  expect(page).toContain('/p/p1/t/t1#run-2"');
  expect(page).toContain("Open run");
});

test("the question of a waiting agent opens the run", () => {
  const given = { kind: "run_asks", message: undefined, about: "p1/t1/2" };
  const asks = item("1", { ...given, text: "Claude needs you on APP-12" });
  expect(placeOf(asks)).toBe("p/p1/t/t1#run-2");
  const rows = [{ ...asks, done: false }];
  expect(drawList({ ok: true, rows, earlier: false })).toContain(
    "Open question",
  );
});

test("a tool that needs an owner opens the connected tools", () => {
  const given = { kind: "tool_needs_owner", message: undefined, about: "t1" };
  const needs = item("1", { ...given, text: "Sentry doesn't work" });
  expect(placeOf(needs)).toBe("tools");
  const rows = [{ ...needs, done: false }];
  expect(drawList({ ok: true, rows, earlier: false })).toContain(
    "Open Connected tools",
  );
});

const app: Channel = {
  id: "5",
  name: "app",
  joined: true,
  notify: "mentions",
  archived: false,
  general: false,
  private: false,
};
const drawList = (now: Good, more: Partial<ListProps> = {}) =>
  draw(
    make(
      MemoryRouter,
      null,
      make(InboxList, {
        base: "/w/1",
        channels: [app],
        conversations: [],
        view: now,
        api: setup(204).api,
        onChange: () => {},
        onUndone: () => {},
        ...more,
      }),
    ),
  );
const one = (change: Partial<InboxItem>, channels = [app]) =>
  drawList(
    { ok: true, rows: [{ ...item("1", change), done: false }], earlier: false },
    { channels },
  ).replace(/<[^>]*>/g, "");

test("only a row for a single message leads to it", () => {
  const first = (change: Partial<InboxItem>) =>
    firstOf({ ...item("9"), ...change });
  const reply = { ...message, threadId: "m0" };
  expect(first({ kind: "reply", message: { ...reply, id: "m9" } })).toBe("m9");
  for (const kind of ["direct", "message"]) expect(first({ kind })).toBe("m9");
  const group = { count: 3, mentions: 0, oldest: "1", first: "m2" };
  expect(first({ kind: "direct", group })).toBeUndefined();
  for (const kind of ["ticket_assigned", "run_ended"])
    expect(first({ kind, about: "p1/t1/2" })).toBeUndefined();
});

test("every item says who did what, and where", () => {
  const reply = { ...message, threadId: "m0" };
  expect(one({})).toContain("Bo mentioned you in #app");
  expect(one({ kind: "reply", message: reply })).toContain(
    "Bo replied in a thread in #app",
  );
  expect(one({ kind: "direct" }, [])).toContain("Bo wrote to you");
  expect(one({ kind: "message" })).toContain("Bo wrote in #app");
  expect(one({ kind: "message" })).toContain("Open channel");
  expect(one({}, [])).toContain("Bo mentioned you in a direct message");
  expect(one({ kind: "reply", message: reply }, [])).toContain(
    "Bo replied in a thread in a direct message",
  );
  const group = {
    id: item("1").channelId ?? "",
    people: [
      { id: "b", name: "Bo" },
      { id: "c", name: "Cy" },
    ],
    closed: false,
  };
  const inGroup = drawList(
    {
      ok: true,
      rows: [{ ...item("1", { kind: "direct" }), done: false }],
      earlier: false,
    },
    { channels: [], conversations: [group] },
  );
  expect(inGroup.replace(/<[^>]*>/g, "")).toContain(
    "Bo wrote to you in your group with Bo, Cy",
  );
  const later = { kind: "ticket", message: undefined, text: "Ana gave you #4" };
  expect(one(later)).toContain("Ana gave you #4");
});

test("an open item can be opened and marked as done, a done one taken back", () => {
  const html = drawList(view("5 -4"));
  expect(html.match(/href="\/w\/1\/c\/5\/t\/m[45]"/g)).toHaveLength(2);
  expect(html.match(/>Mark as done</g)).toHaveLength(1);
  expect(html.match(/>Take back</g)).toHaveLength(1);
  expect(html.match(/>Done</g)).toHaveLength(1);
  expect(html).toContain("Mark all as done");
  expect(drawList(view("-5 -4"))).not.toContain("Mark all as done");
});

test("an empty inbox says so, and what will come here", () => {
  const html = drawList(view(""));
  expect(html).toContain("Nothing waits for you");
  expect(html).toMatch(/<h1>Inbox<\/h1>.*<h2[^>]*>Nothing waits for you<\/h2>/);
  expect(html).not.toContain("Mark all as done");
  expect(drawList(view("-5"))).not.toContain("Nothing waits for you");
});

test("the side list counts what waits, and says it in words", () => {
  const link = (open: number | undefined) =>
    draw(
      make(MemoryRouter, null, make(InboxLink, { base: "/w/1", open })),
    ).replace(/<[^>]*>/g, "");
  expect(link(3)).toBe("Inbox3 waiting for you");
  expect(link(0)).toBe("Inbox");
  expect(link(undefined)).toBe("Inbox");
});

test("new and earlier items are one press away", () => {
  const news = drawList(merged(view("5"), view("7 6 5")));
  expect(news).toContain("Show 2 new");
  expect(drawList(view("5"))).not.toContain("new");
  expect(drawList(view("5", true))).toContain("Show earlier");
  expect(drawList(view("5"))).not.toContain("Show earlier");
});

test("a conversation is one row with its number of messages", () => {
  const three = {
    kind: "direct",
    group: { count: 3, oldest: "1", mentions: 0, first: "m0" },
  };
  expect(one(three, [])).toMatch(/3 messages.*Open conversation/);
  expect(one({ kind: "direct" }, [])).not.toContain("messages");
  // The whole conversation opens, also if the newest line is in a thread too.
  const inThread = { ...message, threadId: "m0" };
  expect(placeOf(item("9", { ...three, message: inThread }))).toBe("c/5");
});

test("a row stays under the person's hand while its conversation goes on", () => {
  const talk = (id: string, count: number, oldest: string) =>
    item(id, {
      kind: "direct",
      group: { count, oldest, mentions: 0, first: "m0" },
    });
  const page = (...items: InboxItem[]): Good => ({
    ok: true,
    rows: items.map((one) => ({ ...one, done: false })),
    earlier: false,
  });
  const ids = (view: InboxView) =>
    view.ok && view.rows.map(({ id, group }) => `${id} x${group?.count ?? 1}`);
  const old = page(item("5"), talk("4", 3, "1"));

  const more = mergeInbox(old, page(talk("6", 4, "1"), item("5")));
  expect(ids(more)).toEqual(["5 x1", "4 x3"]);
  expect(newItems(more)).toBe(1);
  expect(ids(showNew(more))).toEqual(["6 x4", "5 x1"]);

  // Two of them were read elsewhere. The number is never more than what is open.
  const read = mergeInbox(old, page(talk("6", 2, "3"), item("5")));
  expect(ids(read)).toEqual(["5 x1", "4 x2"]);
  // All of them were, and only the new one is open.
  const gone = page(item("6", { kind: "direct" }), item("5"));
  expect(ids(mergeInbox(old, gone))).toEqual(["5 x1"]);
});

test("a thread is one row that says how many, and opens the first unread one", () => {
  const thread = (id: string, count: number, mentions: number): InboxItem =>
    item(id, {
      kind: mentions === count ? "mention" : "reply",
      message: { ...message, id: `m${id}`, threadId: "m1" },
      group: { count, oldest: "2", mentions, first: "m3" },
    });
  expect(one(thread("9", 4, 0), [])).toMatch(/4 messages, .*Open thread/);
  expect(one(thread("9", 4, 1), [])).toContain("4 messages, 1 mentions you,");
  expect(one(thread("9", 4, 4), [])).toContain("4 messages that mention you,");
  expect(placeOf(thread("9", 4, 1))).toBe("c/5/t/m1");
  expect(firstOf(thread("9", 4, 1))).toBe("m3");
  expect(firstOf(item("9"))).toBe(undefined); // it opens as the first message of its thread

  // It stays under the person's hand while the thread goes on.
  const page = (row: InboxItem): Good => ({
    ok: true,
    rows: [{ ...row, done: false }],
    earlier: false,
  });
  const more = mergeInbox(page(thread("5", 3, 1)), page(thread("6", 4, 1)));
  expect(more.ok && more.rows.map(({ id }) => id)).toEqual(["5"]);
  expect(more.ok && more.rows[0]?.group?.count).toBe(3);
});

test("a message without text shows the names of its files as they are", () => {
  const file = { id: "f", size: 1, type: "application/pdf" };
  const files = ["the_plan.pdf", "*b*.pdf"].map((name) => ({ ...file, name }));
  const page = one({ message: { ...message, text: "", files } });
  expect(page).toContain("the_plan.pdf, *b*.pdf");
});

test("a preview names people only outside code", () => {
  const tag = `<@person:${id}>`;
  const code = `\`${tag}\`\n\`\`\`\n<@channel>\n\`\`\``;
  expect(preview(mentioning(`${tag} <@channel> ${code}`))).toBe(
    `@Bo @channel ${code}`,
  );
});

test("longer code delimiters also protect mentions in a preview", () => {
  const code =
    "``a ` <@channel> ` b`` and ``<@channel>``\n~~~\n<@channel>\n~~~";
  expect(preview(mentioning(code))).toBe(code);
});

test("a backtick that starts no code leaves the names in a preview", () => {
  const tag = `<@person:${id}>`;
  for (const [typed, shown] of [
    [`It\`s ${tag}`, "It`s @Bo"],
    [`\`\`\`make\`\`\` ${tag}`, "```make``` @Bo"],
    [`one \`\n\ntwo \` ${tag}`, "one `\n\ntwo ` @Bo"],
    [`\`\`\`\nmake\n\`\`\`\n${tag}`, "```\nmake\n```\n@Bo"],
  ] as const)
    expect(preview(mentioning(typed))).toBe(shown);
});

test("Back keeps the inbox pages it loaded if the next one fails", async () => {
  const list = async (before?: string) => {
    if (!before) return view("9 8", true);
    if (before === "8") return view("7 6", true);
    return { ok: false as const, message: "Try again" };
  };
  expect(await listDownTo(list, "4", true)).toEqual(view("9 8 7 6", true));
});

test("the done buttons name the sender and message or the ticket", () => {
  const page = view("5 -4");
  page.rows[1] = {
    ...item("4", {
      kind: "ticket_assigned",
      message: undefined,
      text: "Bo gave you PAY-4: Fix checkout",
    }),
    done: true,
  };
  const html = drawList(page);
  expect(html).toContain('aria-label="Mark as done, Bo: Can you look?"');
  expect(html).toContain(
    'aria-label="Take back: Bo gave you PAY-4: Fix checkout"',
  );
});

test("the inbox never adds the preview dots to a link", () => {
  const row = (text: string) =>
    drawList({
      ok: true,
      rows: [{ ...item("1", { message: { ...message, text } }), done: false }],
      earlier: false,
    });
  const short = "https://example.com/report";
  const long = `https://example.com/${"a".repeat(420)}/report`;
  const html = row(long);
  expect(html).toContain(long.slice(0, 100));
  expect(html).not.toContain('href="https://example.com/');
  expect(preview({ ...message, text: long }).length).toBeLessThanOrEqual(400);
  for (const text of [
    short,
    `${short} ${long}`,
    `1\n2\n3\n4\n5\n${short}\n7`,
  ]) {
    expect(row(text)).toContain(`href="${short}"`);
  }
});

test("a reply that is gone doesn't show only the name of its ticket", () => {
  const { message: _, ...row } = item("1", {
    kind: "reply",
    text: "PAY-2: Second",
  });
  const html = drawList({
    ok: true,
    rows: [{ ...row, done: false }],
    earlier: false,
  });
  expect(html).toContain("This message can");
  expect(html).not.toContain("PAY-2");
});

test("ticket replies name the ticket in grouped and done rows", () => {
  const reply = item("1", {
    kind: "reply",
    message: { ...message, threadId: "m0" },
    text: "PAY-2: Second",
  });
  const group = { count: 2, mentions: 0, oldest: "1", first: "m1" };
  for (const row of [
    { ...reply, done: false, group },
    { ...reply, done: true },
  ]) {
    const html = drawList({ ok: true, rows: [row], earlier: false });
    expect(html.split(/<[^>]*>/).join("")).toContain(
      "Bo replied in PAY-2: Second",
    );
    expect(html).not.toContain("#app");
    expect(html).toContain(
      `aria-label="${row.done ? "Take back" : "Mark as done"}, Bo replied in PAY-2: Second: Can you look?"`,
    );
  }
});

test("a finished or cancelled ticket opens from the inbox", () => {
  const news = item("1", {
    kind: "ticket_finished",
    message: undefined,
    about: "p1/t1",
    text: "Bo finished PAY-1: Refunds fail",
  });
  expect(placeOf(news)).toBe("p/p1/t/t1");
  for (const done of [true, false]) {
    const html = drawList({
      ok: true,
      rows: [{ ...news, done }],
      earlier: false,
    });
    expect(html).toContain("Open ticket");
    expect(html).toContain("Bo finished PAY-1: Refunds fail");
  }
});

test("a reopened ticket leaves even the rows kept for Take back", () => {
  const old = view("-3 -2 -1");
  const row = old.rows[1];
  if (!row) throw new Error("Missing row");
  row.kind = "ticket_finished";
  expect(ids(refreshCompletions(old, view("-3 -1"), true))).toBe("-3 -1");
  expect(ids(refreshCompletions(old, view("-3 -2"), true))).toBe("-3 -2 -1");
});

test("a departure opens the tickets left with the person and their agents", () => {
  expect(
    placeOf(
      item("1", { kind: "member_left", message: undefined, about: "bo" }),
    ),
  ).toBe("my-work?left=bo");
});

test("a departure kept for Take back shows the current count", () => {
  const old = view("-1");
  const next = view("-1");
  const before = old.rows[0];
  const after = next.rows[0];
  if (!before || !after) throw new Error("Missing row");
  before.kind = after.kind = "member_left";
  before.text = "Bo left. 2 open tickets need somebody else";
  after.text = "Bo left. 1 open ticket needs somebody else";
  expect(refreshCompletions(old, next, true)).toEqual(next);
});

test("an AI service that needs an owner opens AI help", () => {
  const needs = item("1", {
    kind: "ai_needs_owner",
    message: undefined,
    about: "s1",
    text: "Anthropic refused the workspace's key.",
  });
  expect(placeOf(needs)).toBe("ai");
  const rows = [{ ...needs, done: false }];
  expect(drawList({ ok: true, rows, earlier: false })).toContain(
    "Open AI help",
  );
});

test("Show new keeps edits to both waiting and visible messages", () => {
  let now: InboxView = merged(view("1"), view("2 1"));
  for (const id of ["m1", "m2"])
    now = updateMessage(now, { ...message, id, text: "Edited" });
  const shown = showNew(now);
  expect(shown.ok && shown.rows.map((row) => row.message?.text)).toEqual([
    "Edited",
    "Edited",
  ]);
});

test("Show new keeps the earlier page just loaded", () => {
  const now = merged(view("3", true), view("4 3", true));
  const shown = showNew(addEarlier(now, view("2 1")));
  expect(ids(shown)).toBe("4 3 2 1");
  expect(shown.ok && shown.earlier).toBe(false);
});

test("a withdrawn assignment leaves no Take back beside the new one", () => {
  const old = view("2 -1");
  for (const row of old.rows) {
    row.kind = "ticket_assigned";
    row.about = "p/t";
    row.message = undefined;
  }
  expect(ids(refreshCompletions(old, view(""), true))).toBe("2");
});

test("a deleted message leaves the rows kept for Take back", () => {
  const old = view("-2 -1");
  expect(ids(refreshCompletions(old, view("-1"), true, "messages"))).toBe("-1");
});

test("deleting the newest direct message keeps the rest of the row", () => {
  const old = view("-3");
  const next = view("-1");
  const row = old.rows[0];
  if (!row || !next.rows[0]) throw new Error("Missing row");
  row.kind = next.rows[0].kind = "direct";
  row.group = { count: 2, oldest: "1", first: "m1", mentions: 0 };
  expect(refreshCompletions(old, next, true, "messages")).toEqual(next);
});

test("a change in sharing opens the agent", () => {
  const news = item("1", {
    kind: "agent_sharing",
    message: undefined,
    channelId: undefined,
    about: "a1",
    text: "Bo shared Claude with you",
  });
  expect(placeOf(news)).toBe("agents/a1");
  const rows = [{ ...news, done: false }];
  expect(drawList({ ok: true, rows, earlier: false })).toContain("Open agent");
});

test("the inbox shows questions and failures before finished runs with their reasons", () => {
  const rows = ["6", "5", "4", "3", "2"].map((id) => ({
    ...item(id, {
      kind: id === "2" ? "run_asks" : "run_ended",
      message: undefined,
      about: `p/${id}/1`,
      text: `Ticket ${id}`,
    }),
    done: false,
  }));
  const runs = rows.map(({ id, createdAt }) => ({
    ticket: { projectId: "p", id },
    number: 1,
    since: createdAt,
    workedSeconds: 420,
    ...(id === "2"
      ? { question: "Which account?" }
      : id === "3"
        ? { ended: "failed", reason: "time-limit" }
        : {}),
  }));
  const html = drawList({ ok: true, rows, earlier: false }, {
    runs,
  } as unknown as ListProps);
  expect(html.indexOf("Ticket 2")).toBeLessThan(html.indexOf("Ticket 3"));
  expect(html.indexOf("Ticket 3")).toBeLessThan(html.indexOf("Ticket 6"));
  expect(html).toContain("Which account?");
  expect(html).toContain("It reached the time limit.");
  expect(html).toContain("7 min");
});

test("a settled question in Done items names the answerer and opens the run", () => {
  const row = item("1", {
    kind: "run_answered",
    message: undefined,
    about: "p1/t1/2",
    text: "Bo answered on APP-1",
  });
  const page = drawList({
    ok: true,
    rows: [{ ...row, done: true }],
    earlier: false,
  });
  expect(page).toContain("Bo answered on APP-1");
  expect(page).toContain('/p/p1/t/t1#run-2"');
  expect(page).toContain("Open run");
});
