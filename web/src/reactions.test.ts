import { expect, test } from "vitest";
import type { History, Message } from "./messages";
import {
  reactInHistory,
  whoReacted,
  withReaction,
  withWishes,
} from "./reactions";
import { reactInThread, type Thread } from "./threads";

const ana = { id: "1", name: "Ana" };
const bo = { id: "2", name: "Bo" };
const sam = { id: "3", name: "Sam" };
const message = (reactions?: Message["reactions"]): Message => ({
  id: "m",
  number: 1,
  author: ana,
  text: "Lunch?",
  sentAt: "2027-01-02T09:12:00Z",
  ...(reactions && { reactions }),
});
/** A short text for the reactions of a message, such as "👍 2 1, 🎉 1" with the IDs of the people. */
const short = ({ reactions }: Message) =>
  reactions
    ?.map(({ emoji, people }) => [emoji, ...people.map(({ id }) => id)])
    .map((words) => words.join(" "))
    .join(", ");

test("a new reaction comes last, and joins the same emoji", () => {
  const one = withReaction(message(), "👍", ana.id, true);
  expect(short(one)).toBe("👍 1");
  const two = withReaction(one, "🎉", bo.id, true);
  expect(short(withReaction(two, "👍", bo.id, true))).toBe("👍 1 2, 🎉 2");
});

// The live connection may have brought the same change already.
test("doing it twice changes nothing more", () => {
  const old = message([{ emoji: "👍", people: [bo, ana] }]);
  expect(withReaction(old, "👍", ana.id, true)).toEqual(old);
  const back = withReaction(old, "👍", ana.id, false);
  expect(short(back)).toBe("👍 2");
  expect(withReaction(back, "👍", ana.id, false)).toEqual(back);
  expect(withReaction(message(), "👍", ana.id, false)).toEqual(message());
});

test("the last one to take it back removes the emoji", () => {
  const old = message([
    { emoji: "👍", people: [ana] },
    { emoji: "🎉", people: [bo] },
  ]);
  const left = withReaction(old, "👍", ana.id, false);
  expect(short(left)).toBe("🎉 2");
  // Like the server, which leaves out an empty list.
  expect(withReaction(left, "🎉", bo.id, false)).toStrictEqual(message());
});

test("some keyboards leave out the invisible character of ❤️", () => {
  const old = message([{ emoji: "❤️", people: [bo] }]);
  expect(short(withReaction(old, "\u2764", ana.id, true))).toBe("❤️ 2 1");
  expect(withReaction(old, "\u2764", bo.id, false)).toStrictEqual(message());
});

test("the names, with the person who looks first", () => {
  expect(whoReacted([bo], ana.id)).toBe("Bo");
  expect(whoReacted([ana], ana.id)).toBe("You");
  expect(whoReacted([bo, ana], ana.id)).toBe("You and Bo");
  expect(whoReacted([bo, sam, ana], ana.id)).toBe("You, Bo and Sam");
  expect(whoReacted([bo, sam], ana.id)).toBe("Bo and Sam");
  // Many names would cover the screen.
  const many = (count: number) =>
    Array.from({ length: count }, (_, i) => ({ id: `p${i}`, name: `P${i}` }));
  const text = whoReacted([...many(200), ana], ana.id);
  expect(text).toMatch(/^You, P0, .*, P18 and 181 others$/);
  expect(whoReacted(many(21), ana.id)).toMatch(/, P19 and 1 other$/);
  expect(whoReacted(many(22), ana.id)).toMatch(/, P19 and 2 others$/);
});

test("a reaction finds its message in a channel or a thread", () => {
  const other = { ...message(), id: "other" };
  const list: History = {
    ok: true,
    messages: [message(), other],
    earlier: false,
  };
  const inList = reactInHistory(list, "other", "👍", ana.id, true);
  expect(inList.messages.map(short)).toEqual([undefined, "👍 1"]);
  expect(reactInHistory(list, "gone", "👍", ana.id, true)).toEqual(list);

  const thread: Thread = { ...list, first: message(), following: false };
  const first = { ...thread, first: { ...message(), id: "first" } };
  const onFirst = reactInThread(first, "first", "👍", ana.id, true);
  expect(short(onFirst.first)).toBe("👍 1");
  expect(onFirst.messages).toEqual(list.messages);
  const onReply = reactInThread(first, "other", "👍", ana.id, true);
  expect(onReply.first).toEqual(first.first);
  expect(onReply.messages.map(short)).toEqual([undefined, "👍 1"]);
});

test("a choice on its way shows, unless the server may refuse the emoji", () => {
  const old = message([{ emoji: "🎈", people: [bo] }]);
  const shown = (...wishes: [string, boolean][]) =>
    short(withWishes(old, wishes, ana.id));
  expect(shown(["👍", true], ["🎈", true], ["ok", true])).toBe("🎈 2 1, 👍 1");
  expect(shown(["🎈", false])).toBe("🎈 2");
});

test("nobody reacts to a deleted message", () => {
  const deleted = { ...message(), text: "", deleted: true };
  expect(withReaction(deleted, "👍", ana.id, true)).toEqual(deleted);
});

test("right-to-left names stay in reaction order", () => {
  const people = [{ id: "a1", name: "טל" }, { id: "b1", name: "نور" }, sam];
  expect(whoReacted(people, ana.id)).toBe(
    "\u2068טל\u2069, \u2068نور\u2069 and Sam",
  );
});
