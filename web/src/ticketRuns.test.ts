import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import type { Live } from "./live";
import { sentWhen } from "./sentWhen";
import { TicketRuns } from "./TicketRuns";
import type { Tickets } from "./tickets";

const answer = vi.hoisted(() => vi.fn());
vi.mock("./useAnswer", () => ({ useAnswer: answer }));

function render(result: unknown) {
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
        agents: [],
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
