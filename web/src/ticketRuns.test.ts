import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { describe, expect, test, vi } from "vitest";
import type { Agent } from "./agents";
import { createLastSeen, type Kept, type LastSeen } from "./lastSeen";
import type { Live } from "./live";
import { sentWhen } from "./sentWhen";
import { TicketRuns } from "./TicketRuns";
import type { RunList, Tickets } from "./tickets";
import { LastSeenContext } from "./useKept";

const answer = vi.hoisted(() => vi.fn());
vi.mock("./useAnswer", () => ({ useAnswer: answer }));

/** "since" is up to when a copy from memory was right. */
function render(
  result: unknown,
  agents: Agent[] = [],
  since?: number,
  seen?: LastSeen,
) {
  answer.mockReturnValue([result, undefined, undefined, undefined, since]);
  return renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(
        LastSeenContext,
        { value: seen },
        createElement(TicketRuns, {
          ticketId: "1",
          projectId: "4",
          channelId: "2",
          address: "/tickets/1",
          status: "todo",
          assignee: undefined,
          name: "APP-1",
          base: "/",
          home: "2",
          agents,
          computers: [],
          accountId: "3",
          api: {} as Tickets,
          live: {} as Live,
        }),
      ),
    ),
  );
}

test("only a successful, empty run list leaves the ticket without a notice", () => {
  expect(render(undefined)).toContain("w-state");
  expect(render({ ok: true, runs: [] })).not.toContain("w-state");
});

test("the ticket says why its runs are missing", () => {
  const html = render({ ok: false, message: "Offline." });
  expect(html).toContain('role="alert"');
  expect(html).toContain("Offline.");
});

const runForToday = {
  id: "1",
  number: 1,
  agent: { id: "2", name: "Claude" },
  starter: { name: "Ana" },
  createdAt: new Date().toISOString(),
};

test("a waiting run explains the daily limit and says when it goes on", () => {
  const until = new Date(2027, 0, 1);
  const run = {
    ...runForToday,
    state: "waiting",
    pausedUntil: until.toISOString(),
  };
  const agent: Agent = {
    ...run.agent,
    instructions: "",
    tool: "claude",
    model: "",
    level: "",
    ownerId: "3",
    ownerName: "Ana",
    computerId: "4",
    status: "online",
    computerName: "Laptop",
    lastSeenAt: run.createdAt,
    archived: false,
    users: [],
  };
  expect(render({ ok: true, runs: [run] }, [agent])).toContain(
    `It waits because the maximum cost of this run would put Laptop over its cost limit for today. It goes on after ${sentWhen(until)}, or once you raise the limits there.`,
  );
});

test("a run that didn't start explains why the daily limit mattered", () => {
  const run = { ...runForToday, state: "failed", reason: "day-limit" };
  expect(render({ ok: true, runs: [run] })).toContain(
    "It didn&#x27;t start. This run&#x27;s maximum cost was more than its computer had left for the day.",
  );
});

test.each([
  ["today", new Date(2026, 11, 25, 8, 5)],
  ["earlier this year", new Date(2026, 11, 24, 8, 5)],
  ["last year", new Date(2025, 11, 25, 8, 5)],
] as const)("a folded run shows when it ended %s", (_, at) => {
  const now = new Date(2026, 11, 25, 9);
  vi.useFakeTimers({ now });
  try {
    const run = {
      agent: { name: "Claude" },
      starter: { name: "Ana" },
      state: "stopped",
      reason: "person",
      stoppedBy: "Ana",
      createdAt: new Date(2025, 11, 24).toISOString(),
    };
    const endedAt = at.toISOString();
    const html = render({
      ok: true,
      runs: [
        { ...run, id: "2", number: 2, endedAt: now.toISOString() },
        { ...run, id: "1", number: 1, endedAt },
      ],
    });
    expect(html).toContain(
      `<time dateTime="${endedAt}">${sentWhen(at, now)}</time>`,
    );
  } finally {
    vi.useRealTimers();
  }
});

describe("runs from memory, while the server can't be reached", () => {
  // The person owns the agent and the computer, so with the server they could do everything.
  const agent = {
    ...runForToday.agent,
    ownerId: "3",
    ownerName: "Ana",
    status: "online",
    computerName: "Laptop",
    users: [],
  } as unknown as Agent;
  const run = {
    ...runForToday,
    computerName: "Laptop",
    computerOwner: { id: "3", name: "Ana" },
    takenAt: runForToday.createdAt,
    workingSince: runForToday.createdAt,
  };
  const question = {
    number: 1,
    kind: "question",
    text: "Which one?",
    choices: ["The older one"],
    askedAt: run.createdAt,
  };
  const command = { ...question, kind: "command", text: "make", choices: [] };
  const message = {
    number: 1,
    messageId: "m",
    author: "Ana",
    text: "Use blue",
    state: "late",
  };
  const ended = { ...run, endedAt: run.createdAt };

  test.each([
    ["works", { ...run, state: "working" }, "It was working on this ticket."],
    ["waits", { ...run, state: "waiting" }, "It was waiting to start."],
    [
      "was asked to stop",
      { ...run, state: "working", stopping: true },
      "It had been asked to stop.",
    ],
    [
      "asks",
      { ...run, state: "paused", question },
      "It was waiting for an answer.",
    ],
    [
      "wants a yes",
      { ...run, state: "paused", question: command },
      "It was waiting for an answer.",
    ],
  ])(
    "one that %s isn't followed, and nobody can act on it",
    (_, one, words) => {
      const now = render({ ok: true, runs: [one] }, [agent]);
      const old = render({ ok: true, runs: [one] }, [agent], Date.now());
      expect(now).not.toContain("Unknown");
      expect(old).toContain("There may be newer runs.");
      expect(old).toContain("Unknown");
      expect(old).toContain(words);
      for (const gone of [
        "Working",
        "Waiting",
        "Needs you",
        "<button",
        "<form",
      ])
        expect(old).not.toContain(gone);
      if ("question" in one) {
        expect(now).toContain("<button");
        expect(old).toContain(one.question.text);
        expect(old).toContain("Nobody can answer it here");
      }
    },
  );

  test("one that ended says how, without anything to press", () => {
    const one = {
      ...ended,
      state: "failed",
      reason: "time-limit",
      messages: [message],
    };
    const now = render({ ok: true, runs: [one] }, [agent]);
    const old = render({ ok: true, runs: [one] }, [agent], Date.now());
    expect(now).toContain("Add as a comment");
    expect(old).toContain("Failed");
    expect(old).toContain("It reached the time limit.");
    expect(old).toContain("Use blue");
    expect(old).not.toContain("<button");
  });
});

test.each([
  ["channels", "2"], // the ticket's channel, and the project's home
  ["projects", "4"],
] as const)("runs leave the memory with a lost one of the %s", (kind, id) => {
  const owner = { accountId: "3", workspaceId: "1" };
  const seen = createLastSeen(Date.now, new EventTarget()).of(owner);
  seen.sees(kind, [{ id }]);
  render({ ok: true, runs: [] }, [], undefined, seen);
  const kept: Kept<RunList> = answer.mock.lastCall?.[4];
  kept.keep({ ok: true, runs: [] });
  expect(kept.find()).toBeDefined();
  seen.sees(kind, []);
  expect(kept.find()).toBeUndefined();
});

const lostAt = vi.hoisted(() => vi.fn());
vi.mock("./useRunConnection", () => ({ useRunConnection: lostAt }));

test("an open run shows the last contact and keeps its controls while offline", () => {
  const at = new Date();
  const run = {
    ...runForToday,
    state: "working",
    takenAt: at.toISOString(),
    workingSince: at.toISOString(),
  };
  const agent = {
    ...run.agent,
    ownerId: "3",
    status: "online",
    users: [],
  } as unknown as Agent;
  const list = { ok: true, runs: [run] };
  lostAt.mockReturnValueOnce(at.getTime());
  const html = render(list, [agent]);
  expect(html).toContain(`As it was at the last contact, ${sentWhen(at)}.`);
  expect(html).toContain("Unknown");
  expect(html).toContain("It was working on this ticket.");
  expect(html).not.toContain("Working");
  expect(html).not.toContain("It works on this ticket now.");
  expect(html).not.toContain("for less than 1 min");
  expect(html).toContain("Stop");
  expect(render(list, [agent])).toContain("It works on this ticket now.");
});
