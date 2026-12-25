import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import type { Live } from "./live";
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
