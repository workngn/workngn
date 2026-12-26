import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import type { Agent } from "./agents";
import type { Live } from "./live";
import { sentWhen } from "./sentWhen";
import { TicketRuns } from "./TicketRuns";
import type { Tickets } from "./tickets";

const answer = vi.hoisted(() => vi.fn());
vi.mock("./useAnswer", () => ({ useAnswer: answer }));

function render(result: unknown, agents: Agent[] = []) {
  answer.mockReturnValue([result]);
  return renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(TicketRuns, {
        ticketId: "1",
        address: "/tickets/1",
        status: "todo",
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
    `It waits because the maximum cost of this run would put Laptop over its cost limit for today. It goes on after ${sentWhen(until)}.`,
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
