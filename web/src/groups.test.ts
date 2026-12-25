import { expect, test } from "vitest";
import { firstOfGroups } from "./groups";
import type { Message } from "./messages";

const at = (minute: number, change: Partial<Message> = {}): Message => ({
  id: `m${minute}`,
  number: minute + 1,
  author: { id: "1", name: "Ana" },
  text: "Hello",
  sentAt: new Date(2027, 0, 2, 9, minute).toISOString(),
  ...change,
});
const bo = { author: { id: "2", name: "Bo" } };

/** The minutes at which a group starts. */
const starts = (messages: Message[], line?: string) =>
  [...firstOfGroups(messages, line).entries()]
    .filter(([id, first]) => id === first.id)
    .map(([id]) => Number(id.slice(1)));

test("messages of one person within five minutes stand together", () => {
  expect(starts([at(0), at(1), at(4)])).toEqual([0]);
  // It counts from the first one, whose time speaks for all on a phone.
  expect(starts([at(0), at(3), at(6), at(8)])).toEqual([0, 6]);
  expect(starts([at(0), at(1, bo), at(2)])).toEqual([0, 1, 2]);
});

test("the line for new messages and a new day end a group", () => {
  expect(starts([at(0), at(1), at(2)], "m1")).toEqual([0, 1]);
  const late = new Date(2027, 0, 1, 23, 58).toISOString();
  const early = new Date(2027, 0, 2, 0, 1).toISOString();
  expect(starts([at(0, { sentAt: late }), at(1, { sentAt: early })])).toEqual([
    0, 1,
  ]);
});

test("notices, deleted messages and replies stand alone", () => {
  for (const change of [
    { notice: true },
    { deleted: true },
    { threadId: "t", alsoInChannel: true },
  ])
    expect(starts([at(0), at(1, change), at(2)])).toEqual([0, 1, 2]);
});

test("in a thread, replies stand together", () => {
  const reply = { threadId: "t" };
  const replies = [at(0, reply), at(1, reply), at(2, reply)];
  const groups = firstOfGroups(replies, undefined, true);
  expect([...groups.values()].map(({ id }) => id)).toEqual(["m0", "m0", "m0"]);
});
