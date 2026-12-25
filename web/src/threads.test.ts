import { expect, test } from "vitest";
import {
  addEarlier,
  deleteMessage,
  type Message,
  type MessageNews,
  refresh,
  withHeld,
} from "./messages";
import {
  addReply,
  applyThreadNews,
  deleteInThread,
  editInThread,
  isGone,
  mayStartFollowing,
  replySummary,
  type Thread,
} from "./threads";

const ana = { id: "1", name: "Ana" };
const bo = { id: "2", name: "Bo" };
const first: Message = {
  id: "first",
  number: 1,
  author: ana,
  text: "Question",
  sentAt: "2027-01-02T09:12:00Z",
};
const reply = (number: number, author = bo): Message => ({
  ...first,
  id: `id-${number}`,
  number,
  author,
  text: `reply ${number}`,
  threadId: "first",
});
const thread = (numbers: number[], more: Partial<Thread> = {}): Thread => ({
  ok: true,
  first,
  messages: numbers.map((number) => reply(number)),
  earlier: false,
  following: false,
  ...more,
});
const news = (kind: "sent" | "changed", message: Message): MessageNews => ({
  kind,
  channelId: "7",
  message,
});
const deleted = (messageId: string, message?: Message): MessageNews => ({
  kind: "deleted",
  channelId: "7",
  messageId,
  ...(message && { message }),
});
test("a thread takes only its own replies, each once and in order", () => {
  const old = thread([2, 5]);
  const added = applyThreadNews(old, news("sent", reply(4)));
  expect(added).toEqual(thread([2, 4, 5]));
  expect(applyThreadNews(added, news("sent", reply(4)))).toEqual(added);
  const other = { ...reply(6), threadId: "other" };
  expect(applyThreadNews(old, news("sent", other))).toEqual(old);
  const { threadId: _, ...plain } = reply(6);
  expect(applyThreadNews(old, news("sent", plain))).toEqual(old);
});

test("replies change and disappear", () => {
  const old = thread([2, 3]);
  const edited = { ...reply(2), text: "new" };
  expect(applyThreadNews(old, news("changed", edited)).messages).toEqual([
    edited,
    reply(3),
  ]);
  expect(applyThreadNews(old, deleted("id-3"))).toEqual(thread([2]));
});

test("the first message changes too", () => {
  const old = thread([2]);
  const counted = { ...first, replyCount: 1 };
  expect(applyThreadNews(old, news("changed", counted))).toEqual(
    thread([2], { first: counted }),
  );
  const gone = { ...first, text: "", deleted: true, replyCount: 1 };
  const kept = applyThreadNews(old, deleted("first", gone));
  expect(kept).toEqual(thread([2], { first: gone }));
  expect(isGone(kept)).toBe(false);
});

test("a thread without its first message and replies is gone", () => {
  expect(isGone(thread([]))).toBe(false);
  const empty = applyThreadNews(thread([]), deleted("first"));
  expect(empty.first).toMatchObject({ text: "", deleted: true });
  expect(isGone(empty)).toBe(true);
  expect(isGone({ ...empty, earlier: true })).toBe(false);
});

test("an edited ticket comment keeps its row even when the last reply goes", () => {
  const comment = reply(2);
  const old = thread([2]);
  const next = applyThreadNews(old, deleted(comment.id));
  expect(withHeld(next, [comment]).messages).toEqual([
    { ...comment, text: "", deleted: true },
  ]);
  const gone = applyThreadNews(next, deleted(first.id));
  expect(isGone(gone)).toBe(true);
  expect(isGone(withHeld(gone, [comment]))).toBe(false);
});

test("the page asks the server when a reply may make somebody follow", () => {
  const sam = "3"; // wrote nothing
  const asks = (old: Thread, author: typeof ana, me: string) =>
    mayStartFollowing(old, news("sent", reply(9, author)), me);
  expect(asks(thread([]), bo, sam)).toBe(false);
  expect(asks(thread([]), bo, ana.id)).toBe(true); // to her message
  expect(asks(thread([2]), bo, bo.id)).toBe(true); // written on another device
  expect(asks(thread([2]), bo, ana.id)).toBe(false); // she decided already
  expect(asks(thread([9]), bo, bo.id)).toBe(false); // the page has it already
  expect(asks(thread([], { following: true }), bo, ana.id)).toBe(false);
  expect(asks(thread([], { earlier: true }), bo, ana.id)).toBe(false);
  const { threadId: _, ...elsewhere } = reply(9);
  expect(mayStartFollowing(thread([]), news("sent", elsewhere), bo.id)).toBe(
    false,
  );
  expect(mayStartFollowing(thread([]), news("changed", reply(9)), bo.id)).toBe(
    false,
  );
  // It never guesses.
  const added = applyThreadNews(thread([]), news("sent", reply(9)));
  expect(added.following).toBe(false);
});

test("an own reply that was just saved is added once, and starts following", () => {
  const following = { following: true };
  expect(addReply(thread([2]), reply(3))).toEqual(thread([2, 3], following));
  expect(addReply(thread([2, 3]), reply(3))).toEqual(thread([2, 3], following));
});

test("own changes reach the first message and the replies", () => {
  const old = thread([2], { first: { ...first, replyCount: 1 } });
  const editedAt = "2027-01-02T10:00:00Z";
  expect(editInThread(old, { ...first, text: "new", editedAt }).first).toEqual({
    ...old.first,
    text: "new",
    editedAt,
  });
  expect(
    editInThread(old, { ...reply(2), text: "new", editedAt }).messages[0],
  ).toMatchObject({ text: "new", editedAt });
  expect(deleteInThread(old, "id-2").messages).toEqual([]);
  expect(deleteInThread(old, "first").first).toMatchObject({
    text: "",
    deleted: true,
  });
});

test("loading again and loading earlier replies keep the rest of the thread", () => {
  const newer = { ...first, text: "new" };
  const old = thread([2, 5, 6], { first: newer, following: true });
  const answer = thread([6, 7], { earlier: true });
  expect(refresh(old, answer)).toEqual(
    thread([2, 5, 6, 7], { earlier: false }),
  );
  // An answer about earlier replies may be older than live news about the first message.
  const page = thread([2, 3], { earlier: true });
  const partly = { ...old, messages: [reply(5)], earlier: true };
  expect(addEarlier(partly, 5, page)).toEqual({
    ...partly,
    messages: [reply(2), reply(3), reply(5)],
  });
  expect(deleteMessage(old, "id-5").following).toBe(true);
});

test("the channel shows how many replies there are, and when the last one came", () => {
  const now = new Date(2027, 0, 2, 12);
  const at = (date: Date, replyCount: number) =>
    replySummary(
      { ...first, replyCount, lastReplyAt: date.toISOString() },
      now,
    );
  const time = new Intl.DateTimeFormat(undefined, { timeStyle: "short" });
  const day = new Intl.DateTimeFormat(undefined, { dateStyle: "medium" });
  const today = new Date(2027, 0, 2, 9, 20);
  const yesterday = new Date(2027, 0, 1, 12);
  expect(at(today, 1)).toBe(`1 reply, ${time.format(today)}`);
  expect(at(today, 3)).toBe(`3 replies, last ${time.format(today)}`);
  expect(at(yesterday, 3)).toBe(`3 replies, last ${day.format(yesterday)}`);
  expect(replySummary({ ...first, replyCount: 2 }, now)).toBe("2 replies");
  expect(replySummary({ ...first, replyCount: 0 }, now)).toBe("");
  expect(replySummary(first, now)).toBe("");
});
