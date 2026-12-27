import { expect, test } from "vitest";
import { createIcon } from "./desktopApp";
import { type InboxRow, markDone, mergeInbox, showNew } from "./inbox";

const ticket = (id: string): InboxRow => ({
  id,
  kind: "ticket_assigned",
  createdAt: "2026-12-01T10:00:00Z",
  done: false,
});
const page = (...rows: InboxRow[]) => ({
  ok: true as const,
  rows,
  earlier: false,
});

test("Show new keeps a ticket taken back before the next live update", () => {
  const old = ticket("1");
  const fresh = ticket("2");
  const done = markDone(page(old), old, true);
  const waiting = mergeInbox(done, page(fresh));
  expect(showNew(waiting)).toEqual(page(fresh));
  const restored = markDone(waiting, { ...old, done: true }, false);
  expect(showNew(restored)).toEqual(page(fresh, old));
});

test("a ticket taken back below a list that isn't loaded to its end leaves no gap", () => {
  const old = { ...ticket("1"), done: true };
  const fresh = { ...page(ticket("9"), ticket("5")), earlier: true };
  const waiting = { ...page(old), latest: fresh };
  expect(showNew(markDone(waiting, old, false))).toEqual(fresh);
});

test("taking back a conversation leaves one row when another message waits", () => {
  const old = { ...ticket("1"), kind: "direct", channelId: "c", done: true };
  const fresh = { ...old, id: "2", done: false };
  const waiting = mergeInbox(page(old), page(fresh));
  expect(showNew(markDone(waiting, old, false))).toEqual(page(fresh));
});

test("the icon gets each change once, including a return to the same count", async () => {
  const calls: number[] = [];
  const icon = createIcon(async (count) => calls.push(count));
  for (const count of [0, 1, 2, 1, 2, 0]) {
    icon.show(count);
    icon.show(count);
    await Promise.resolve();
  }
  expect(calls).toEqual([0, 1, 2, 1, 2, 0]);
});
