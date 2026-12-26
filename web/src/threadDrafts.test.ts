import { expect, test } from "vitest";
import type { AIDraft, DraftAnswer } from "./ai";
import type { Message } from "./messages";
import { createThreadDrafts } from "./threadDrafts";

const thread = { channelId: "app", messageId: "1" };
const start = { id: "7", title: "The app closes", projectId: "web" };
const openAI = { serviceId: "1", service: "OpenAI", model: "small" };
const draft: AIDraft = {
  service: "OpenAI",
  model: "small",
  title: "Fix the crash",
  description: "It closes.",
  priority: "high",
  labelIds: ["bug"],
  messageIds: ["1", "2"],
  messages: 2,
  sentMessages: 2,
  outdated: false,
};

/** Answers when the test says so. */
function setup() {
  const asked: string[] = [];
  let answer = (_: DraftAnswer) => {};
  const drafts = createThreadDrafts((channelId, threadId, projectId, to) => {
    asked.push(`${channelId} ${threadId} ${projectId} ${to.service}`);
    return new Promise((done) => {
      answer = done;
    });
  });
  return {
    drafts,
    asked,
    answer: async (with_: DraftAnswer) => {
      answer(with_);
      await Promise.resolve();
      await Promise.resolve();
    },
  };
}

test("a draft fills in the ticket, and nobody pays twice", async () => {
  const { drafts, asked, answer } = setup();
  expect(drafts.mayAsk(openAI)).toBe(false);
  drafts.ask(thread, start, openAI, "2 messages", []);
  drafts.ask(thread, start, openAI, "2 messages", []);
  expect(asked).toEqual(["app 1 web OpenAI"]);
  expect(drafts.of("1").waiting).toEqual({
    service: "OpenAI",
    messages: "2 messages",
  });
  await answer({ ok: true, draft });
  expect(drafts.of("1")).toEqual({ arrived: true });
  expect(drafts.ticket("1")).toEqual({
    ...start,
    title: "Fix the crash",
    drafted: {
      description: "It closes.",
      priority: "high",
      labelIds: ["bug"],
      from: { service: "OpenAI", model: "small", messages: 2, sentMessages: 2 },
    },
  });
  expect(drafts.mayAsk({ ...openAI, model: "other" })).toBe(true);
  expect(drafts.mayAsk({ ...openAI, service: "example.com/v2" })).toBe(false);
  drafts.forget("1");
  expect(drafts.ticket("1")).toBeUndefined();
});

test("a title that somebody typed stays, also after a failure", async () => {
  const { drafts, answer } = setup();
  const own = { ...start, title: "Mine", ownTitle: true };
  drafts.ask(thread, own, openAI, "2 messages", []);
  await answer({ ok: false, message: "OpenAI is overloaded." });
  expect(drafts.of("1")).toEqual({ problem: "OpenAI is overloaded." });
  expect(drafts.ticket("1")).toEqual(own);
  drafts.ask(thread, own, openAI, "2 messages", []);
  await answer({ ok: true, draft });
  expect(drafts.ticket("1")?.title).toBe("Mine");
});

test("what somebody chose before stays, and the draft fills in the rest", async () => {
  const { drafts, answer } = setup();
  const chosen = { ...start, assigneeId: "cem", labelIds: ["pay"] };
  drafts.ask(
    thread,
    { ...chosen, priority: "urgent" },
    openAI,
    "2 messages",
    [],
  );
  await answer({ ok: true, draft });
  // The draft holds them now, and not the ticket beside it.
  expect(drafts.ticket("1")?.priority).toBeUndefined();
  expect(drafts.ticket("1")?.labelIds).toBeUndefined();
  expect(drafts.ticket("1")).toMatchObject({
    assigneeId: "cem",
    title: "Fix the crash",
    drafted: { priority: "urgent", labelIds: ["pay"] },
  });

  const nothing = setup();
  const none = { ...start, priority: "none" as const, labelIds: [] };
  nothing.drafts.ask(thread, none, openAI, "2 messages", []);
  await nothing.answer({ ok: true, draft });
  expect(nothing.drafts.ticket("1")).toMatchObject({
    drafted: { priority: "high", labelIds: ["bug"] },
  });
});

test("a draft says that its thread changed, and stays as it is", async () => {
  const message = (id: string, more: Partial<Message> = {}): Message => ({
    id,
    number: Number(id),
    author: { id: "9", name: "Ana" },
    text: "Hi",
    sentAt: "2027-01-01T00:00:00Z",
    ...(id !== "1" && { threadId: "1" }),
    ...more,
  });
  const loaded = [message("1"), message("2", { editedAt: "before" })];
  const about = (kind: "sent" | "changed", one: Message) =>
    ({ kind, channelId: "app", message: one }) as const;
  const started = () => {
    const all = setup();
    all.drafts.ask(thread, start, openAI, "2 messages", loaded);
    return all;
  };

  // None of these changes what the AI read.
  const { drafts, answer } = started();
  await answer({ ok: true, draft });
  drafts.apply(about("changed", message("2", { editedAt: "before" }))); // a reaction
  drafts.apply(about("sent", message("5", { threadId: "4" })));
  drafts.apply(about("sent", message("6", { notice: true })));
  drafts.apply({ kind: "deleted", channelId: "app", messageId: "5" });
  expect(drafts.warning("1")).toBeUndefined();

  const own = { ...start, title: "Mine", ownTitle: true };
  drafts.keep("1", own);
  drafts.apply({ kind: "deleted", channelId: "app", messageId: "2" });
  expect(drafts.warning("1")).toMatch(/^The thread has changed/);
  expect(drafts.ticket("1")).toEqual(own);
  drafts.forget("1");
  expect(drafts.warning("1")).toBeUndefined();

  // An edit while the AI writes. Until there is a draft, there is nothing to warn of.
  const early = started();
  early.drafts.apply(about("changed", message("1", { editedAt: "now" })));
  expect(early.drafts.warning("1")).toBeUndefined();
  await early.answer({ ok: true, draft });
  expect(early.drafts.warning("1")).toMatch(/^The thread has changed/);

  const reply = started();
  await reply.answer({ ok: true, draft });
  reply.drafts.apply(about("sent", message("3")));
  expect(reply.drafts.warning("1")).toMatch(/^The thread has changed/);

  // The server noticed it, and the page didn't.
  const server = started();
  await server.answer({ ok: true, draft: { ...draft, outdated: true } });
  expect(server.drafts.warning("1")).toMatch(/^The thread has changed/);

  const offline = started();
  await offline.answer({ ok: true, draft });
  offline.drafts.apply({ kind: "reload" });
  expect(offline.drafts.warning("1")).toMatch(/may have changed/);
});

test("a draft suggests nobody, so without a choice the ticket stays unassigned", async () => {
  const { drafts, answer } = setup();
  drafts.ask(thread, start, openAI, "2 messages", []);
  await answer({ ok: true, draft });
  expect(drafts.ticket("1")?.assigneeId).toBeUndefined();
});

test("reconnecting a service under the same name needs a new yes for drafts", async () => {
  const { drafts, answer } = setup();
  drafts.ask(thread, start, openAI, "2 messages", []);
  await answer({ ok: true, draft });
  expect(drafts.mayAsk(openAI)).toBe(true);
  expect(drafts.mayAsk({ ...openAI, serviceId: "2" })).toBe(false);
});
