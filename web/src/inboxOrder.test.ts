import { expect, test } from "vitest";
import type { Inbox, InboxRow } from "./inbox";
import {
  checkInbox,
  inboxEntries,
  inboxPosition,
  isInboxPlace,
} from "./inboxOrder";

test("only the changes of the run in the inbox keep its place", () => {
  const ticket = "/w/a/p/p/t/t";
  const run = `${ticket}#run-2`;
  expect(isInboxPlace(run, ticket, "#run-2")).toBe(true);
  expect(isInboxPlace(run, `${ticket}/changes/2`, "")).toBe(true);
  expect(isInboxPlace(run, `${ticket}/changes/2`, "#decide")).toBe(true);
  expect(isInboxPlace(run, `${ticket}/changes/1`, "")).toBe(false);
  expect(isInboxPlace(run, "/w/a/p/p/t/other/changes/2", "")).toBe(false);
  expect(isInboxPlace(ticket, `${ticket}/changes/2`, "")).toBe(false);
  const left = "/w/a/my-work?left=bo";
  expect(isInboxPlace(left, "/w/a/my-work", "", "?left=bo")).toBe(true);
  expect(isInboxPlace(left, "/w/a/my-work", "", "?left=cem")).toBe(false);
});

const entries = ["5", "4", "3", "2", "1"].map((id) => ({
  id,
  place: `c/${id}`,
}));

test("new arrivals and a different server order leave the walk alone", () => {
  const position = inboxPosition(
    entries,
    "5",
    ["7", "6", "1", "5", "2"],
    ["4"],
  );
  expect(position).toMatchObject({
    number: 1,
    total: 4,
    done: false,
    next: entries[3],
    fresh: 2,
  });
  expect(position.previous).toBeUndefined();
});

test("Previous can return to a finished entry and skips lost ones", () => {
  const position = inboxPosition(entries, "2", ["5"], ["4", "2", "1"]);
  expect(position).toMatchObject({
    number: 3,
    total: 4,
    done: true,
    previous: entries[1],
    fresh: 0,
  });
  expect(position.next).toBeUndefined();
});

test("a lost current entry has no number and an older page is not new", () => {
  const position = inboxPosition(entries, "3", ["2", "0"], []);
  expect(position.number).toBe(0);
  expect(position.total).toBe(1);
  expect(position.next?.id).toBe("2");
  expect(position.fresh).toBe(0);
});

const row = (id: string, kind: InboxRow["kind"]): InboxRow => ({
  id,
  kind,
  channelId: "c",
  done: false,
  about: "p/t/2",
  text: "Private title",
  createdAt: "2026-01-01",
  message: {
    id: "m",
    number: 1,
    author: { id: "a", name: "Private name" },
    text: "Private message",
    sentAt: "2026-01-01",
  },
});

test("the tab remembers only IDs and destinations, including the run anchor", () => {
  const saved = inboxEntries([
    row("5", "ticket_assigned"),
    row("4", "run_asks"),
    row("3", "mention"),
    row("2", "direct"),
    row("1", "message"),
  ]);
  expect(JSON.parse(JSON.stringify(saved))).toEqual([
    { id: "5", place: "p/p/t/t" },
    { id: "4", place: "p/p/t/t#run-2" },
    { id: "3", place: "c/c/t/m", goTo: "m" },
    { id: "2", place: "c/c", goTo: "m" },
    { id: "1", place: "c/c", goTo: "m" },
  ]);
});

test("check both lists below the first page before skipping a row", async () => {
  const order = { entries, row: "5", last: "1", index: 0 };
  const list: Inbox["list"] = async (before, done) => ({
    ok: true,
    earlier: !before,
    rows: [row(done ? (before ? "3" : "6") : before ? "1" : "5", "mention")],
  });
  const result = await checkInbox({ list } as Inbox, order);
  expect(result).toMatchObject({
    ok: true,
    position: { total: 3, next: entries[4], fresh: 0 },
  });
});

test("an older question comes first without making later results look new", async () => {
  const saved = [entries[4], entries[0], entries[1]].filter(
    (entry) => entry !== undefined,
  );
  const list: Inbox["list"] = async (before, done) => ({
    ok: true,
    earlier: !!done && !before,
    rows: [row(done ? (before ? "1" : "4") : "5", "run_ended")],
  });
  const result = await checkInbox({ list } as Inbox, {
    entries: saved,
    row: "1",
    last: "1",
    index: 0,
  });
  expect(result).toMatchObject({
    ok: true,
    position: { number: 1, total: 3, fresh: 0, next: entries[0] },
  });
});
