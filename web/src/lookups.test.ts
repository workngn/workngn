import { expect, test } from "vitest";
import { lookupLine, lookupsName } from "./lookups";
import type { Lookup } from "./tickets";

const one = (change: Partial<Lookup>): Lookup => ({
  number: 1,
  kind: "search-messages",
  about: "login",
  askedAt: "2026-12-25T10:00:00Z",
  done: true,
  found: 2,
  ...change,
});

test("the name says how many, and how many were refused", () => {
  expect(lookupsName("Claude", [one({})])).toBe(
    "Claude used the workspace, 1 request",
  );
  expect(lookupsName("Claude", [one({}), one({ done: false })])).toBe(
    "Claude used the workspace, 2 requests, 1 refused",
  );
});

test("a search says what it found", () => {
  expect(lookupLine(one({}), "/w/1")).toEqual({
    kind: "searched",
    what: "messages for “login”",
    result: "2 found",
  });
  expect(
    lookupLine(one({ kind: "search-tickets", found: 0 }), "/w/1"),
  ).toMatchObject({ what: "tickets for “login”", result: "nothing found" });
});

test("only what this person can see has a link", () => {
  const thread = { channelId: "c", channelName: "support", messageId: "m" };
  const ticket = { id: "t", projectId: "p", name: "APP-1" };
  expect(lookupLine(one({ kind: "read-thread", thread }), "/w/1")).toEqual({
    kind: "read",
    what: "a thread in #support",
    link: { to: "/w/1/c/c/t/m", about: "a thread in #support" },
  });
  expect(lookupLine(one({ kind: "read-ticket", ticket }), "/w/1")).toEqual({
    kind: "read",
    what: "APP-1",
    link: { to: "/w/1/p/p/t/t", about: "APP-1" },
  });
  expect(lookupLine(one({ kind: "read-thread" }), "/w/1")).toEqual({
    kind: "read",
    what: "a thread",
  });
  // Not even the name, because the person may not know that it exists.
  expect(
    lookupLine(one({ kind: "read-ticket", about: "SEC-1" }), "/w/1"),
  ).toEqual({ kind: "read", what: "a ticket" });
});

test("a refused one says what it wanted", () => {
  const refused = (kind: Lookup["kind"], about: string) =>
    lookupLine(one({ kind, about, done: false, found: 0 }), "/w/1");
  expect(refused("read-ticket", "SEC-1")).toEqual({
    kind: "refused",
    what: "the ticket “SEC-1”",
    result: "not available",
  });
  expect(refused("read-thread", "0-1-2").what).toBe("a thread");
  expect(refused("search-messages", "login").what).toBe(
    "a search in messages for “login”",
  );
});

test("what the agent wrote leads to it", () => {
  const thread = { channelId: "c", channelName: "support", messageId: "m" };
  const ticket = { id: "t", projectId: "p", name: "APP-1" };
  expect(
    lookupLine(one({ kind: "comment", about: "", thread, ticket }), "/w/1"),
  ).toEqual({
    kind: "commented",
    what: "on APP-1",
    link: { to: "/w/1/c/c/t/m", about: "comment on APP-1" },
  });
  const created = one({ kind: "create-ticket", about: "Twice" });
  expect(lookupLine({ ...created, ticket }, "/w/1")).toEqual({
    kind: "created",
    what: "APP-1 Twice",
    link: { to: "/w/1/p/p/t/t", about: "APP-1" },
  });
  expect(lookupLine(created, "/w/1").what).toBe("a ticket");
  expect(lookupLine({ ...created, done: false }, "/w/1").what).toBe(
    "a new ticket “Twice”",
  );
});

test("a suggestion leads to the other ticket", () => {
  const ticket = { id: "t", projectId: "p", name: "APP-2" };
  const suggested = one({ kind: "suggest-change", about: "APP-2" });
  expect(lookupLine({ ...suggested, ticket }, "/w/1")).toEqual({
    kind: "suggested",
    what: "a change to APP-2",
    link: { to: "/w/1/p/p/t/t", about: "APP-2" },
  });
  expect(lookupLine(suggested, "/w/1").what).toBe("a change to a ticket");
  expect(lookupLine({ ...suggested, done: false }, "/w/1").what).toBe(
    "a change to “APP-2”",
  );
});

test("a failed request is separate from a refusal and has no link", () => {
  const failed = one({
    kind: "read-thread",
    about: "private-id",
    done: false,
    failed: true,
    found: 0,
  });
  expect(lookupsName("Claude", [failed, one({ done: false })])).toBe(
    "Claude used the workspace, 2 requests, 1 refused, 1 failed",
  );
  expect(lookupLine(failed, "/w/1")).toEqual({
    kind: "asked",
    what: "a thread",
    result: "failed",
  });
});

test("the summary names each exhausted limit once", () => {
  const requests = [
    one({ kind: "read-thread" }),
    one({ kind: "search-tickets", limitReached: true }),
    one({ kind: "comment", limitReached: true }),
    one({ kind: "create-ticket", limitReached: true }),
    one({ kind: "suggest-change", limitReached: true }),
  ];
  expect(lookupsName("Claude", requests)).toBe(
    "Claude used the workspace, 5 requests, lookup limit reached, comment limit reached, new ticket limit reached, suggestion limit reached",
  );
});
