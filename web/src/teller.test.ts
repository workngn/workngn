import { expect, test, vi } from "vitest";
import type { Channel } from "./channels";
import { type InboxItem, type InboxRow, placeOf } from "./inbox";
import type { Message } from "./messages";
import {
  createTeller,
  isAt,
  type Notice,
  noticeFor,
  withoutText,
} from "./teller";

const message = (change: Partial<Message> = {}): Message => ({
  id: "m1",
  number: 3,
  author: { id: "8", name: "Bo" },
  text: "Can you look?",
  sentAt: "2027-01-02T09:12:00Z",
  ...change,
});
const item = (id: string, change: Partial<InboxItem> = {}): InboxRow => ({
  id,
  kind: "mention",
  createdAt: "2027-01-02T09:12:00Z",
  channelId: "5",
  message: message(),
  done: false,
  ...change,
});
const settled = () => new Promise((resolve) => setTimeout(resolve));

/** One tab. "taken" is what the tabs of a browser share. The pretend notifications land in "shown". */
function tab(taken: Set<string>, start: InboxRow[] = [item("1")]) {
  const now = {
    rows: start,
    ok: true,
    wanted: true,
    lookingAt: "",
    away: () => {},
  };
  const shown: string[] = [];
  const gone: string[] = []; // taken off the screen again
  const list = vi.fn(async () =>
    now.ok
      ? { ok: true as const, rows: now.rows, earlier: false }
      : { ok: false as const, message: "No." },
  );
  const teller = createTeller({
    list,
    isWanted: () => now.wanted,
    isLookedAt: ({ id }) => id === now.lookingAt,
    isDirect: ({ channelId }) => channelId === "talk",
    noticeFor: ({ id }) => ({ id, title: id, text: "", page: "" }),
    manyNotice: (count) => ({ id: "", title: `${count}`, text: "", page: "" }),
    claim: async (ids) => {
      const free = ids.filter((id) => !taken.has(id));
      for (const id of free) taken.add(id);
      return free;
    },
    show: ({ title }: Notice) => {
      shown.push(title);
      return () => gone.push(title);
    },
    wait: async () => now.away(),
  });
  let mark = 0;
  const get = async (...rows: InboxRow[]) => {
    now.rows = rows;
    teller.changed(`${++mark}`);
    await settled();
  };
  return { now, shown, gone, list, teller, get };
}

test("accepted work reaches the inbox only", async () => {
  const one = tab(new Set());
  await one.get(item("1"));
  await one.get(item("2", { kind: "run_accepted" }), item("1"));
  await one.get(item("3", { kind: "run_ended" }), item("1"));
  expect(one.shown).toEqual(["3"]);
});

test("only what is new is told, once, and no replies or other messages", async () => {
  const one = tab(new Set());
  await one.get(item("1")); // was there before the page
  await one.get(item("2"), item("1"));
  await one.get(item("3", { kind: "reply" }), item("2"), item("1"));
  await one.get(item("2")); // something was done
  expect(one.shown).toEqual(["2"]);
  one.teller.changed("4"); // the same list, after the connection came back
  await settled();
  await one.get(item("4", { kind: "direct" }), item("2"));
  await one.get(item("5", { kind: "message" })); // "all messages" is for the inbox only
  await one.get(item("6", { kind: "ticket_assigned", message: undefined }));
  expect(one.shown).toEqual(["2", "4", "6"]);
});

test("a reply in the thread of a conversation is told like a direct message", async () => {
  const one = tab(new Set());
  await one.get(item("1"));
  await one.get(item("2", { kind: "reply", channelId: "talk" }), item("1"));
  await one.get(item("3", { kind: "reply" }), item("1"));
  expect([one.shown, one.gone]).toEqual([["2"], ["2"]]);
});

test("an empty inbox at the start also counts", async () => {
  const one = tab(new Set(), []);
  await one.get();
  await one.get(item("1"));
  expect(one.shown).toEqual(["1"]);
});

test("many at once become one", async () => {
  const one = tab(new Set());
  await one.get(item("1"));
  await one.get(...["6", "5", "4", "3", "2", "1"].map((id) => item(id)));
  expect(one.shown).toEqual(["5"]);
});

test("many at once stay one with several tabs", async () => {
  const taken = new Set<string>();
  const tabs = [tab(taken), tab(taken)];
  for (const one of tabs) await one.get(item("1"));
  const rows = ["6", "5", "4", "3", "2", "1"].map((id) => item(id));
  await Promise.all(tabs.map((one) => one.get(...rows)));
  expect(tabs.flatMap(({ shown }) => shown)).toEqual(["5"]);
});

test("nothing while they are off, and nothing later about that time", async () => {
  const one = tab(new Set());
  await one.get(item("1"));
  one.now.wanted = false;
  await one.get(item("2"), item("1"));
  one.now.wanted = true;
  await one.get(item("3"), item("2"), item("1"));
  expect(one.shown).toEqual(["3"]);
});

test("one of several tabs tells, and none if the person looks at it in one", async () => {
  const taken = new Set<string>();
  const [front, back] = [tab(taken), tab(taken)];
  for (const one of [front, back]) await one.get(item("1"));
  await Promise.all([front, back].map((one) => one.get(item("2"), item("1"))));
  expect([...front.shown, ...back.shown]).toEqual(["2"]);
  front.now.lookingAt = "3";
  // The tab behind hears of it first, but waits a moment.
  await Promise.all(
    [back, front].map((one) => one.get(item("3"), item("2"), item("1"))),
  );
  expect([...front.shown, ...back.shown]).toEqual(["2"]);
});

test("a page that closes while it waits says nothing", async () => {
  const one = tab(new Set());
  await one.get(item("1"));
  one.now.away = () => one.teller.stop();
  await one.get(item("2"), item("1"));
  expect(one.shown).toEqual([]);
});

test("what the person can't see any more isn't told, also in the last moment", async () => {
  const one = tab(new Set());
  await one.get(item("1"));
  one.now.away = () => {
    one.now.rows = [item("3"), item("1")]; // they lost the channel of the second one
  };
  await one.get(item("3"), item("2"), item("1"));
  expect(one.shown).toEqual(["3"]);
  one.now.away = () => {
    one.now.ok = false; // signed out
  };
  await one.get(item("4"), item("3"), item("1"));
  expect(one.shown).toEqual(["3"]);
});

test("the text is the one of that moment", async () => {
  const words: string[] = [];
  let text = "old";
  const row = () => item("2", { message: message({ text }) });
  const teller = createTeller({
    list: async () => ({
      ok: true,
      rows: text === "none" ? [] : [row()],
      earlier: false,
    }),
    isWanted: () => true,
    isLookedAt: () => false,
    isDirect: () => false,
    noticeFor: ({ id, message }) => {
      words.push(message?.text ?? "");
      return { id, title: "", text: "", page: "" };
    },
    manyNotice: () => ({ id: "", title: "", text: "", page: "" }),
    claim: async (ids) => ids,
    show: () => () => {},
    wait: async () => {
      text = "edited";
    },
  });
  text = "none";
  teller.changed("a");
  await settled();
  text = "old";
  teller.changed("b");
  await settled();
  expect(words).toEqual(["edited"]);
});

test("a notification goes when its item does, and all go with the page", async () => {
  const one = tab(new Set());
  await one.get(item("1"));
  await one.get(item("2"), item("1"));
  await one.get(item("3"), item("2"), item("1"));
  await one.get(item("3"), item("1"));
  expect(one.gone).toEqual(["2"]);
  one.teller.stop();
  expect(one.gone).toEqual(["2", "3"]);
});

test("a reply below a mention neither hides it nor takes it away", async () => {
  const one = tab(new Set());
  await one.get(item("1"));
  const reply = (id: string, mention: string) =>
    item(id, {
      kind: "reply",
      group: {
        count: 2,
        oldest: mention,
        mentions: 1,
        first: "m1",
        mention: { id: mention, message: message() },
      },
    });
  await one.get(item("2"), item("1"));
  await one.get(reply("3", "2"), item("1"));
  expect([one.shown, one.gone]).toEqual([["2"], []]);
  await one.get(item("1"));
  expect(one.gone).toEqual(["2"]);
  await one.get(reply("5", "4"), item("1")); // both came before the page asked
  expect(one.shown).toEqual(["2", "4"]);
});

test("a problem with the list is tried again", async () => {
  const one = tab(new Set());
  await one.get(item("1"));
  one.now.ok = false;
  one.now.away = () => {
    one.now.ok = true;
  };
  await one.get(item("2"), item("1"));
  expect(one.shown).toEqual(["2"]);
});

const app = { id: "5", name: "app" } as Channel;

test("the words are plain, and lead to the place", () => {
  const words = (change: Partial<InboxItem>, channels = [app]) =>
    noticeFor(item("9", change), "/w/1", channels, []);
  const text = `**Hi** <@person:7>, see [the plan](https://example.com)
- one
- \`two\``;
  const mentions = [{ id: "7", name: "Ana *B*" }];
  expect(words({ message: message({ text, mentions }) })).toEqual({
    id: "9",
    title: "Bo mentioned you in #app",
    text: "Hi @Ana *B*, see the plan one two",
    page: "/w/1/c/5/t/m1",
  });
  expect(words({ kind: "direct" }, [])).toMatchObject({
    title: "Bo wrote to you",
    page: "/w/1/c/5",
  });
  const long = words({ message: message({ text: "word ".repeat(100) }) });
  expect(long.text.length).toBeLessThanOrEqual(200);
  expect(long.text).toMatch(/word…$/);
  const files = [{ id: "f", name: "the_plan.pdf", size: 1, type: "x" }];
  const sent = words({ message: message({ text: "", files }) });
  expect(sent.text).toBe("the_plan.pdf");
  expect(withoutText(sent).text).toBe("");
  // Other parts of the page bring a line of their own.
  const line = { kind: "x", text: "Sam gave you APP-12", message: undefined };
  expect(words(line)).toMatchObject({
    title: "Sam gave you APP-12",
    text: "",
    page: "/w/1/inbox",
  });
});

test("without the text, nothing says what it is", () => {
  expect(withoutText({ id: "9", title: "a", text: "b", page: "/w/1" })).toEqual(
    { id: "9", title: "New message in Workngn", text: "", page: "/w/1" },
  );
});

test("a notification says which group it is, even when two people share a name", () => {
  const bo = { id: "8", name: "Bo" };
  const cem = { id: "9", name: "Cem" };
  const dan = { id: "10", name: "Cem" };
  const notice = (kind: string, people: (typeof bo)[]) =>
    noticeFor(
      item("9", { kind }),
      "/w/1",
      [],
      [{ id: "5", closed: false, people }],
    );
  expect(notice("direct", [bo, cem]).title).toBe(
    "Bo wrote to you in your group with Bo, Cem",
  );
  const reply = notice("reply", [bo, cem, dan]);
  expect(reply.title).toBe(
    "Bo replied in a thread in your group with Bo, Cem, Cem",
  );
  expect(withoutText(reply).title).toBe("New message in Workngn");
});

test("what the person is looking at", () => {
  const at = (path: string, change: Partial<InboxItem> = {}) =>
    isAt(`/w/1/${path}`, "/w/1", item("9", change));
  expect(at("c/5")).toBe(true);
  expect(at("c/5/t/m1")).toBe(true);
  expect(at("inbox")).toBe(true);
  expect(at("c/55")).toBe(false);
  expect(at("c/6")).toBe(false);
  const reply = { message: message({ threadId: "m0" }) };
  expect(at("c/5", reply)).toBe(false); // the thread isn't open
  expect(at("c/5/t/m0", reply)).toBe(true);
  for (const kind of ["run_asks", "run_ended"]) {
    const run = { kind, about: "2/7/1", channelId: undefined };
    expect(at("p/2/t/7", { ...run, message: undefined })).toBe(true);
    expect(at("p/2/t/8", { ...run, message: undefined })).toBe(false);
  }
});

test("new mentions on earlier pages count in the same notification", async () => {
  const one = tab(new Set());
  await one.get(item("100"));
  const rows = Array.from({ length: 50 }, (_, i) => item(String(151 - i)));
  one.list.mockImplementation(async (before?: string) =>
    before === "102"
      ? { ok: true, rows: [item("101"), item("100")], earlier: false }
      : { ok: true, rows, earlier: true },
  );
  await one.get(...rows);
  expect(one.shown).toEqual(["51"]);
});

test.each(["ticket_finished", "channel_removed"])(
  "%s stays in the inbox without a system notification",
  async (kind) => {
    const one = tab(new Set());
    await one.get(item("1"));
    await one.get(item("2", { kind, message: undefined }));
    expect(one.shown).toEqual([]);
  },
);

test("a notification keeps the whole file name up to 200 characters", () => {
  const name = `${"a".repeat(195)}🙂.pdf`;
  const files = [{ id: "f", name, size: 1, type: "x" }];
  const row = item("9", { message: message({ text: "", files }) });
  expect(noticeFor(row, "/w/1", [app], []).text).toBe(name);
  const text = `${"a".repeat(198)}🙂bc`;
  const long = item("10", { message: message({ text }) });
  expect(noticeFor(long, "/w/1", [app], []).text).toBe(`${"a".repeat(198)}🙂…`);
});

test("an open notification survives moving below the first page", async () => {
  const one = tab(new Set());
  await one.get(item("1"));
  await one.get(item("2"), item("1"));
  const quiet = (id: string) => item(id, { kind: "reply" });
  one.list.mockImplementation(async (before?: string) =>
    before
      ? { ok: true, rows: [item("2"), item("1")], earlier: false }
      : { ok: true, rows: [quiet("4"), quiet("3")], earlier: true },
  );
  await one.get();
  await one.get();
  expect(one.shown).toEqual(["2"]);
  expect(one.gone).toEqual([]);
  one.teller.stop();
  expect(one.gone).toEqual(["2"]);
});

test("opening an item during the last check silences it", async () => {
  const one = tab(new Set());
  await one.get(item("1"));
  one.list.mockImplementationOnce(async () => ({
    ok: true,
    rows: [item("2")],
    earlier: false,
  }));
  one.list.mockImplementationOnce(async () => {
    one.now.lookingAt = "2";
    return { ok: true, rows: [item("2")], earlier: false };
  });
  await one.get(item("2"));
  expect(one.shown).toEqual([]);
});

test("two sleeping tabs catch up without announcing the paused night", async () => {
  const taken = new Set<string>();
  const tabs = [tab(taken), tab(taken)];
  for (const one of tabs) {
    await one.get(item("1"));
    one.now.wanted = false;
    one.teller.changed("night", "2027-01-03T08:00:00Z");
    await settled();
    one.now.wanted = true;
    one.now.rows = [
      item("4", { createdAt: "2027-01-03T08:00:00Z" }),
      item("3", { kind: "run_asks", createdAt: "2027-01-03T07:59:00Z" }),
      item("2"),
    ];
    one.teller.changed("morning", "2027-01-03T08:00:00Z");
  }
  await settled();
  expect(tabs.flatMap(({ shown }) => shown)).toEqual(["4"]);
});

// Section 5, in order. A question and a command share a kind, as do all run endings.
const run = "p/p/t/t#run-1";
const events: [string, string, boolean, string | undefined][] = [
  ["mention", "mention", true, "c/5/t/m1"],
  ["direct message", "direct", true, "c/5"],
  ["followed reply", "reply", false, "c/5/t/root"],
  ["assignment", "ticket_assigned", true, "p/p/t/t"],
  ["completion", "ticket_finished", false, "p/p/t/t"],
  ["question", "run_asks", true, run],
  ["command", "run_asks", true, run],
  ["run ending", "run_ended", true, run],
  ["external stop", "run_ended", true, run],
  ["accepted files", "run_accepted", false, run],
  ["channel removal", "channel_removed", false, undefined],
  ["departure", "member_left", true, "my-work?left=bo"],
  ["all messages", "message", false, "c/5"],
];

test.each(events)("inbox event: %s", async (_, kind, notify, place) => {
  const one = tab(new Set());
  const row = item("2", {
    kind,
    about: kind === "member_left" ? "bo" : "p/t/1",
    message:
      kind === "reply"
        ? message({ threadId: "root" })
        : ["mention", "direct", "message"].includes(kind)
          ? message()
          : undefined,
  });
  await one.get();
  await one.get(row);
  expect(placeOf(row)).toBe(place);
  expect(one.shown).toEqual(notify ? ["2"] : []);
  await one.get();
  expect(one.gone).toEqual(one.shown);
  one.teller.stop();
});

test("an owner hears when an AI service needs repair, until it works again", async () => {
  const one = tab(new Set());
  await one.get();
  await one.get(item("2", { kind: "ai_needs_owner", message: undefined }));
  expect(one.shown).toEqual(["2"]);
  await one.get();
  expect(one.gone).toEqual(["2"]);
});

test("looking at the channel silences a mention only if the reply appears there", () => {
  const reply = (alsoInChannel: boolean) =>
    item("2", { message: message({ threadId: "root", alsoInChannel }) });
  expect(isAt("/w/1/c/5", "/w/1", reply(true))).toBe(true);
  expect(isAt("/w/1/c/5", "/w/1", reply(false))).toBe(false);
});

test("results that come one by one in the night become one notification, which goes with the first settled one", async () => {
  const one = tab(new Set(), []);
  await one.get();
  const rows: InboxRow[] = [];
  for (const id of ["1", "2", "3", "4", "5"]) {
    rows.unshift(item(id, { kind: "run_ended", message: undefined }));
    await one.get(...rows);
  }
  expect(one.gone).toEqual(["1", "2", "3", "4"]);
  await one.get(...rows.slice(1)); // settled one of them
  expect(one.gone).toEqual(one.shown);
  expect(one.shown.at(-1)).toBe("5");
});

test("a final check overtaken by Done on the phone cannot bring back a notification", async () => {
  const one = tab(new Set());
  await one.get();
  let release = () => {};
  const delayed = new Promise<void>((resolve) => {
    release = resolve;
  });
  one.list.mockImplementationOnce(async () => ({
    ok: true,
    rows: [item("2")],
    earlier: false,
  }));
  one.list.mockImplementationOnce(async () => {
    await delayed;
    return { ok: true, rows: [item("2")], earlier: false };
  });
  await one.get(item("2"));
  expect(one.list).toHaveBeenCalledTimes(3);
  await one.get();
  release();
  await settled();
  expect(one.shown).toEqual([]);
});

test("a busy inbox doesn't lose a notification during its final check", async () => {
  const one = tab(new Set());
  await one.get();
  const rows = [item("9", { kind: "reply" }), item("2")];
  let changes = 0;
  let inside = false;
  // While each answer is on its way, something else happens in the inbox.
  one.list.mockImplementation(async () => {
    if (!inside && changes < 20) {
      inside = true;
      one.teller.changed(`busy ${++changes}`);
      inside = false;
    }
    return { ok: true, rows, earlier: false };
  });
  await one.get(...rows);
  await settled();
  expect(changes).toBe(20);
  expect(one.shown).toEqual(["2"]);
});
