import { expect, test } from "vitest";
import type { AISummary, SummaryAnswer } from "./ai";
import type { News } from "./live";
import type { Message, Thread } from "./messages";
import {
  type Asked,
  countOf,
  createSummaries,
  hasReplies,
  newMessages,
  partOf,
} from "./summaries";

const at = "2027-01-01T00:00:00Z";
const message = (id: string, more: Partial<Message> = {}): Message => ({
  id,
  number: Number(id),
  author: { id: "ana-1", name: "Ana" },
  text: "Hello",
  sentAt: at,
  ...more,
});
const reply = (id: string, more: Partial<Message> = {}) =>
  message(id, { threadId: "1", ...more });
const thread = (more: Partial<Thread> = {}): Thread => ({
  ok: true,
  first: message("1", { replyCount: 2 }),
  messages: [reply("2"), reply("3", { editedAt: at })],
  earlier: false,
  following: false,
  ...more,
});
const summary: AISummary = {
  service: "Anthropic",
  model: "small",
  about: [],
  decided: [],
  open: [],
  messageIds: ["1", "2", "3"],
  replies: 2,
  sentReplies: 2,
  outdated: false,
};
const service = { serviceId: "7", service: "Anthropic", model: "small" };

const what: Asked = {
  id: "1",
  channelId: "general",
  messages: [thread().first, ...thread().messages],
  count: "3 messages",
};

/** Answers only when the test says so. */
function setup(what_: Asked = what) {
  let answer = (_: SummaryAnswer) => {};
  const summaries = createSummaries(
    () =>
      new Promise((done) => {
        answer = done;
      }),
  );
  const ask = () => summaries.ask(what_, service);
  return {
    summaries,
    ask,
    view: () => summaries.of(what_.id),
    async get(reply: SummaryAnswer = { ok: true, summary }) {
      const asked = ask();
      answer(reply);
      await asked;
    },
    answer: (reply: SummaryAnswer) => answer(reply),
  };
}
const news = (
  kind: "sent" | "changed",
  changed: Message,
  channelId = "general",
): News => ({ kind, channelId, message: changed });
const deleted = (messageId: string): News => ({
  kind: "deleted",
  channelId: "general",
  messageId,
});

test("a summary waits, arrives, and can be hidden and shown", async () => {
  const { summaries, ask, view, answer } = setup();
  const asked = ask();
  expect(view()).toEqual({
    waiting: { service: "Anthropic", messages: "3 messages" },
  });
  answer({ ok: true, summary });
  await asked;
  expect(view()).toEqual({ summary, outdated: false });
  summaries.hide("1", true);
  expect(view().hidden).toBe(true);
  expect(summaries.of("2")).toEqual({});
});

test("a yes counts for one service only", () => {
  const { summaries, ask } = setup();
  expect(summaries.mayAsk(service)).toBe(false);
  ask();
  expect(summaries.mayAsk(service)).toBe(true);
  expect(summaries.mayAsk({ ...service, model: "large" })).toBe(true);
  expect(summaries.mayAsk({ ...service, serviceId: "8" })).toBe(false);
  expect(summaries.mayAsk({ ...service, service: "a.example.com" })).toBe(
    false,
  );
});

test("a failure keeps the summary from before", async () => {
  const { summaries, get, view } = setup();
  await get();
  await get({ ok: false, message: "Overloaded." });
  expect(view()).toEqual({ summary, outdated: false, problem: "Overloaded." });
  summaries.closeProblem("1");
  expect(view()).toEqual({ summary, outdated: false });
});

test("a deleted message takes the summary away, also a hidden one", async () => {
  for (const id of ["1", "3"]) {
    const { summaries, get, view } = setup();
    await get();
    summaries.apply(deleted("9"));
    expect(view().summary).toBeDefined();
    summaries.hide("1", true);
    summaries.apply(deleted(id));
    expect(view()).toEqual({
      problem: expect.stringContaining("deleted a message"),
    });
  }
});

test("a message deleted just before the answer arrives counts too", async () => {
  const { summaries, ask, view, answer } = setup();
  const asked = ask();
  summaries.apply(deleted("2"));
  answer({ ok: true, summary });
  await asked;
  expect(view().summary).toBeUndefined();
  expect(view().problem).toContain("deleted a message");
});

test("a new reply or an edit makes a summary old, and a reaction doesn't", async () => {
  const later = "2027-01-01T00:01:00Z";
  for (const [change, old] of [
    [news("sent", reply("4")), true],
    [news("sent", reply("2")), false], // it was sent to the service already
    [news("sent", reply("4", { notice: true })), false],
    [news("sent", message("4")), false], // in the channel
    [news("sent", reply("4", { threadId: "9" })), false],
    [news("sent", reply("4"), "other"), false],
    [news("changed", reply("2", { editedAt: later })), true],
    [news("changed", message("1", { editedAt: later })), true],
    [news("changed", reply("2")), false], // a reaction
    [news("changed", reply("3", { editedAt: at })), false], // a reaction after an older edit
  ] as const) {
    const { summaries, get, view } = setup();
    await get();
    summaries.apply(change);
    expect(view().outdated, JSON.stringify(change)).toBe(old);
  }
  const { get, view } = setup();
  await get({ ok: true, summary: { ...summary, outdated: true } });
  expect(view().outdated).toBe(true);
  await get();
  expect(view().outdated).toBe(false);
});

test("after missed changes, nobody knows whether a message was deleted", async () => {
  const { summaries, get, view, ask, answer } = setup();
  await get();
  summaries.apply({ kind: "reload" });
  expect(view()).toEqual({ problem: expect.stringContaining("offline") });
  // The same for one that was on its way. The next one is fine.
  const asked = ask();
  summaries.apply({ kind: "reload" });
  answer({ ok: true, summary });
  await asked;
  expect(view()).toEqual({ problem: expect.stringContaining("offline") });
  await get();
  expect(view().summary).toBeDefined();
});

test("the number of messages, and what is left out", () => {
  expect(countOf(thread())).toBe(`${(3).toLocaleString()} messages`);
  const gone = message("1", { deleted: true, replyCount: 1 });
  expect(countOf(thread({ first: gone, messages: [reply("2")] }))).toBe(
    "1 message",
  );
  expect(
    countOf(thread({ messages: [reply("2"), reply("3", { notice: true })] })),
  ).toBe(`${(2).toLocaleString()} messages`);
  const long = message("1", { replyCount: 900 });
  expect(countOf(thread({ first: long, earlier: true }))).toBe(
    `up to ${(901).toLocaleString()} messages`,
  );
  expect(hasReplies(thread())).toBe(true);
  expect(hasReplies(thread({ messages: [] }))).toBe(false);
  expect(partOf(summary)).toBe("");
  const part = { ...summary, replies: 900 };
  expect(partOf(part)).toBe(
    `This covers the first message and the newest ${(2).toLocaleString()} of ${(900).toLocaleString()} replies.`,
  );
  expect(partOf({ ...part, messageIds: ["2", "3"] })).toBe(
    `This covers the newest ${(2).toLocaleString()} of ${(900).toLocaleString()} replies.`,
  );
});

test("a channel's summary hears about what the channel shows", async () => {
  const inChannel = { ...what, id: "general", after: 0 };
  const { summaries, view, get } = setup(inChannel);
  await get();
  summaries.apply(news("sent", reply("9"))); // only its thread shows it
  expect(view().outdated).toBe(false);
  summaries.apply(news("sent", reply("10", { alsoInChannel: true })));
  expect(view().outdated).toBe(true);
  summaries.apply(deleted("2"));
  expect(view().summary).toBeUndefined();
});

test("how many messages are new in a channel", () => {
  const messages = ["3", "4", "5", "6", "7", "8"].map((id) => message(id));
  const history = { ok: true as const, messages, earlier: true };
  expect(newMessages({ from: 4, history })).toMatchObject({
    count: `${(5).toLocaleString()} messages`,
    isMuch: true,
  });
  expect(newMessages({ from: 5, history }).isMuch).toBe(false);
  // The page hasn't loaded the first new ones.
  expect(newMessages({ from: 2, history }).count).toBe("all new messages");
});

test("a second click while a summary is coming sends only one paid request", async () => {
  let calls = 0;
  const summaries = createSummaries(async () => {
    calls++;
    return { ok: true, summary };
  });
  await Promise.all([
    summaries.ask(what, service),
    summaries.ask(what, service),
  ]);
  expect(calls).toBe(1);
  expect(summaries.of(what.id).summary).toEqual(summary);
});

test("a failed first request still counts as consent until reload", async () => {
  const { get, summaries } = setup();
  await get({ ok: false, message: "Overloaded." });
  expect(summaries.mayAsk(service)).toBe(true);
  expect(setup().summaries.mayAsk(service)).toBe(false);
});

test("only eligible messages count toward five unless some are still loading", () => {
  const messages = ["2", "3", "4", "5", "6"].map((id) =>
    message(id, { deleted: id === "4" }),
  );
  const history = { ok: true as const, messages, earlier: true };
  expect(newMessages({ from: 2, history }).isMuch).toBe(false);
  expect(newMessages({ from: 1, history }).isMuch).toBe(true);
});
