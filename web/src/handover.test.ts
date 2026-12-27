import { expect, test } from "vitest";
import type { Agent } from "./agents";
import * as words from "./confirmationWords";
import { offlineTicket } from "./offlineAgent";
import type { Ticket } from "./tickets";

test("only active equipment of the departing person and known links count", () => {
  expect(
    words.departureCounts(
      "ana",
      [
        { ownerId: "ana", status: "offline" },
        { ownerId: "ana", status: "disconnected" },
        { ownerId: "bo", status: "online" },
      ],
      [
        { ownerId: "ana", archived: false },
        { ownerId: "ana", archived: false },
        { ownerId: "ana", archived: true },
        { ownerId: "bo", archived: false },
      ],
      1,
    ),
  ).toBe(
    "1 computer disconnects. 2 agents stop taking work. 1 invite link stops working.",
  );
  expect(words.departureCounts("ana", undefined, [], undefined)).toBe("");
});

test("both questions explain what stays with the agent and the workspace", () => {
  for (const me of [true, false]) {
    const text = words.removeMember("Acme", "Ana", me, true);
    expect(text).toContain("agents keep their tickets");
    expect(text).toContain("Connected tools");
    expect(text).toContain("AI help");
  }
});

test("only a known departure explains why an owner cannot bring equipment back", () => {
  const members = new Set(["bo"]);
  expect(words.departedOwner("agent", "ana", members)).toContain(
    "Give its tickets to somebody else",
  );
  expect(words.departedOwner("computer", "ana", members)).toContain(
    "Connect your own computer",
  );
});

test("missing member data and a manual archive do not imply departure", () => {
  expect(words.departedOwner("agent", "ana", undefined)).toBe("");
  expect(words.departedOwner("computer", "ana", new Set(["ana"]))).toBe("");
});

test("owners know to replace old invitations after someone leaves", () => {
  expect(words.inviteLifetime).toContain("all links stop working");
  expect(words.inviteLifetime).toContain("Create a new link");
});

test("a leaver's own open tickets are separate from their agents' work", () => {
  expect(words.departureCounts("ana", [], [], undefined, 2)).toBe(
    "2 open tickets in My work need somebody else.",
  );
  expect(words.removeMember("Acme", "Ana", false, true)).toContain(
    "A private channel with no members left can't be opened",
  );
});

test("the ticket names the departure without guessing from channel access", () => {
  expect(words.departedOwner("ticket", "ana", new Set(["bo"]))).toContain(
    "The agent's owner left the workspace.",
  );
  expect(words.departedOwner("ticket", "ana", new Set(["ana"]))).toBe("");
});

test("an archived agent whose owner left never promises to wait for a computer", () => {
  const ticket = {
    status: "todo",
    assignee: { kind: "agent", id: "scout" },
  } as Ticket;
  const agent = {
    id: "scout",
    ownerId: "ana",
    archived: true,
    status: "offline",
  } as Agent;
  expect(offlineTicket(ticket, [agent])).toBe("");
  expect(
    words.departedOwner("ticket", agent.ownerId, new Set(["bo"])),
  ).toContain("This agent can't continue.");
});
