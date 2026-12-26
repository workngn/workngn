import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test } from "vitest";
import type { Agent } from "./agents";
import { RunDecision } from "./RunDecision";
import { goOnWords, leavesWords, leftBehind, placeOfWork } from "./runWords";
import type { Preview, Run, Status, Tickets } from "./tickets";

const preview = {
  agentName: "Rex",
  computerName: "Laptop",
  ownerName: "Ana",
  start: { minutes: 10, cost: 2 },
  leaves: { agentName: "Claude", branch: "agent/PAY-1-1", run: 1 },
} as Preview;

const run = {
  id: "r",
  state: "finished",
  agent: { id: "c", name: "Claude" },
  computerName: "Laptop",
  computerOwner: { id: "ana", name: "Ana" },
  endedAt: "2026-12-26T10:00:00Z",
  work: { folder: "PAY-1-1", saved: true, files: 1, branch: "agent/PAY-1-1" },
} as Run;

const agent = {
  id: "c",
  name: "Claude",
  ownerId: "ana",
  computerName: "Laptop",
  users: [],
} as unknown as Agent;

test("the question says whether people's commits come along", () => {
  expect(leavesWords(preview)).toContain("without what people added to them");
  const words = goOnWords(preview, "PAY-1", "agent/PAY-1-1");
  expect(words).toContain(
    "everything that is committed on the branch agent/PAY-1-1, also by people",
  );
  expect(words).toContain("changes without a commit, it doesn't start");
});

test("after a takeover, everybody reads where the work is", () => {
  const place = (assignee: string | undefined, me: string, more = {}) =>
    placeOfWork({ ...run, ...more } as Run, assignee, me, []);
  expect(place("bo", "bo")).toBe(" Ask Ana for the work on Laptop.");
  expect(place("ana", "ana")).toMatch(/on Laptop: workngn-runner copies$/);
  expect(place("c", "bo")).toBe("");
  expect(place("bo", "bo", { accepted: {} })).toBe("");
});

test("a result that was taken over says how its agent can go on", () => {
  const words = (assignee: string, status: Status = "in_progress") =>
    leftBehind(run, agent, status, "ana", assignee);
  expect(words("ana")).toBe(
    " To let Claude go on with this work, make Claude the assignee, move the ticket to In review and send it back with a comment.",
  );
  expect(words("c", "backlog")).not.toContain("the assignee");
  expect(words("ana", "in_review")).toBe("");
  expect(words("ana", "done")).toBe("");
});

test.each([
  ["stopped", "in_progress", "Continue with Claude"],
  ["failed", "backlog", "Continue with Claude"],
  ["finished", "in_review", "Send back to Claude"],
] as const)(
  "only the agent that has the ticket can go on after a %s run",
  (state, status, button) => {
    const shown = (assignee: string) =>
      renderToStaticMarkup(
        createElement(
          MemoryRouter,
          null,
          createElement(RunDecision, {
            run: { ...run, state } as Run,
            status,
            assignee,
            newest: true,
            latest: state === "finished",
            hasComments: true,
            next: undefined,
            know: [],
            ticketId: "t",
            address: "/t",
            name: "PAY-1",
            agents: [agent],
            computers: [],
            accountId: "ana",
            api: {} as Tickets,
            onChange: () => {},
          }),
        ),
      );
    expect(shown("c")).toContain(button);
    expect(shown("ana")).not.toContain(button);
    expect(shown("ana")).toContain("make Claude the assignee first");
  },
);
