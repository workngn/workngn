import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import {
  changeWords,
  outdatedWords,
  type SuggestedChange,
  type Suggestion,
  stopsAgent,
} from "./suggestions";
import { OneSuggestion } from "./TicketSuggestions";
import { createTickets, type Run, type Status } from "./tickets";

const change = (more: Partial<SuggestedChange> = {}): SuggestedChange => ({
  field: "status",
  from: "todo",
  to: "done",
  outdated: false,
  ...more,
});
const suggestion = (...changes: SuggestedChange[]): Suggestion => ({
  id: "s",
  agent: { id: "c", name: "Claude" },
  starter: { id: "a", name: "Ana" },
  run: 2,
  ticket: { id: "t", projectId: "p", name: "APP-1" },
  madeAt: "2026-12-25T10:00:00Z",
  changes,
});

test("suggestions are read, and a decision names only one", async () => {
  const answer = { suggestions: [suggestion(change())] };
  const fetchFn = vi.fn(async (_request: Request) => Response.json(answer));
  const { suggestions } = createTickets(
    "http://test.local",
    "1",
    "a",
    vi.fn(),
    fetchFn as typeof fetch,
  );
  expect(await suggestions.list("t2")).toEqual({ ok: true, ...answer });
  expect(await suggestions.decide("t2", "s", "accept")).toMatchObject({
    ok: false, // this answer is no ticket
  });
  const [read, decided] = fetchFn.mock.calls.map(([request]) => request);
  const all = "http://test.local/api/v1/workspaces/1/tickets/t2/suggestions";
  expect(read?.url).toBe(all);
  expect(decided?.url).toBe(`${all}/s/decision`);
  expect(await decided?.json()).toEqual({ decision: "accept" });
});

test("both values are in words", () => {
  const words = (more: Partial<SuggestedChange>) => changeWords(change(more));
  expect(words({})).toEqual({ name: "Status", now: "Todo", suggested: "Done" });
  expect(words({ field: "priority", from: "none", to: "high" })).toEqual({
    name: "Priority",
    now: "None",
    suggested: "High",
  });
  expect(words({ field: "description", from: "", to: "New" }).now).toBe(
    "Empty",
  );
  expect(words({ field: "labels", from: "", to: "Bug" })).toEqual({
    name: "Label",
    now: "Without Bug",
    suggested: "Bug",
  });
  expect(words({ field: "labels", from: "Bug", to: "" })).toEqual({
    name: "Label",
    now: "Bug",
    suggested: "Without Bug",
  });
});

test("an outdated suggestion says what changed", () => {
  expect(outdatedWords(suggestion(change()))).toBeUndefined();
  expect(
    outdatedWords(
      suggestion(
        change({ outdated: true }),
        change({ field: "title", outdated: true }),
        change({ field: "priority" }),
      ),
    ),
  ).toBe(
    "The status and the title changed after Claude suggested this, so it can't be accepted.",
  );
  expect(
    outdatedWords(
      suggestion(change({ field: "labels", from: "", to: "", outdated: true })),
    ),
  ).toBe("A label in this suggestion was deleted, so it can't be accepted.");
});

test("the card says when accepting also stops the agent that works on the ticket", () => {
  const stops = (
    state: Run["state"],
    one = suggestion(change()),
    status: Status = "in_progress",
    stopping = false,
  ) => stopsAgent(one, status, [{ state, stopping }]);
  const starts = suggestion(change({ to: "in_progress" }));
  expect(
    ["waiting", "working", "paused"].map((one) => stops(one as Run["state"])),
  ).toEqual([true, true, true]);
  expect(stops("working", starts, "todo")).toBe(false); // it belongs there
  expect(stops("waiting", starts, "todo")).toBe(true); // it never starts
  expect(stops("working", suggestion(change({ field: "title" })))).toBe(false);
  expect(stops("working", suggestion(change({ to: "todo" })))).toBe(false);
  expect(stops("finished")).toBe(false);
  expect(stops("working", undefined, undefined, true)).toBe(false); // it stops already
  expect(stops("working", suggestion(change({ outdated: true })))).toBe(false); // nobody can accept it
  expect(stopsAgent(suggestion(change()), "in_progress", [])).toBe(false);

  const card = (stops: boolean) =>
    renderToStaticMarkup(
      createElement(
        MemoryRouter,
        null,
        createElement(OneSuggestion, {
          one: suggestion(change()),
          stops,
          base: "/w/1",
          busy: false,
          decide: () => {},
        }),
      ),
    );
  const words = "This also stops the agent that works on this ticket.";
  expect(card(true)).toContain(words);
  expect(card(false)).not.toContain(words);
});
