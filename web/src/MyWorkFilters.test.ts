import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import type { Live } from "./live";
import { MyWorkRoute } from "./MyWorkPage";
import type { Members } from "./members";
import type { Project } from "./projects";
import { remembered } from "./remembered";
import { step, workOrder } from "./ticketOrder";
import type { Tickets } from "./tickets";
import type { Workspace } from "./workspaces";

const projects = ["PAY", "CAT", "EMPTY"].map(
  (id) => ({ id, name: id, prefix: id }) as Project,
);
const tickets = Array.from({ length: 9 }, (_, i) => ({
  id: String(i),
  projectId: i ? "CAT" : "PAY",
  number: i + 1,
  title: i ? "Other" : "Café",
  status: i ? "todo" : "backlog",
  priority: i ? "low" : "urgent",
}));
const runs = [
  {
    ticket: { ...tickets[0], id: "run", number: 12 },
    number: 1,
    question: "Ready?",
  },
];
const api = { mine: () => {}, myRuns: () => {} } as unknown as Tickets;
const waiting = vi.fn(() => runs);
const keep = vi.fn();
vi.mock("./useListPlace", () => ({
  useSavedList: () => [null, keep],
  useReturnToRow: () => {},
}));
vi.mock("./useAnswer", () => ({
  useAnswer: (ask: unknown) => [
    ask === api.mine ? { ok: true, tickets } : { ok: true, runs: waiting() },
  ],
}));
const me = { accountId: "me", workspaceId: "1" };
function page(query: string, words?: string) {
  const find = words && remembered.savePage(me, words);
  return renderToStaticMarkup(
    createElement(
      MemoryRouter,
      {
        initialEntries: [
          { pathname: "/my-work", search: query, state: { find } },
        ],
      },
      createElement(MyWorkRoute, {
        base: "/w/1",
        workspace: { role: "owner" } as Workspace,
        members: {} as Members,
        inside: vi.fn(),
        channels: [],
        ...me,
        live: {} as Live,
        api,
        projects: { ok: true, projects },
      }),
    ),
  );
}
test("nine tickets stay visible even if an old filter is kept", () => {
  waiting.mockReturnValueOnce([]);
  const html = page("", "missing");
  expect(html).not.toContain("Find a ticket");
  expect(html).not.toContain("Clear filters");
  expect(html).toContain("Todo (8)");
  expect(html).toContain("Backlog (1)");
});
test("My work counts waiting runs with tickets and filters both by project, priority and folded text", () => {
  const html = page("?project=PAY&priority=urgent", "CAFE");
  expect(html).toContain("Find a ticket");
  expect(html).toContain("PAY (2)");
  expect(html).toContain("CAT (8)");
  expect(html).not.toContain("EMPTY");
  expect(html).toContain("Backlog (1)");
  expect(html).toContain("Ready?");
  expect(html).toContain("Change PAY-1");
  expect(html).not.toContain("Change PAY-12");
  expect(html).not.toContain("Other");
  expect(page("", "pay-12")).not.toContain("Backlog");
  expect(page("?project=CAT")).not.toContain("Ready?");
  expect(page("?priority=low")).toContain("Todo (8)");
  expect(page("?priority=low")).not.toContain("Ready?");
  expect(page("", "missing")).toContain("Clear filters");
});
test("My work saves only the filtered tickets, in group order across projects", () => {
  page("");
  const work = keep.mock.lastCall?.[0].work;
  if (!work) throw new Error("Missing ticket order");
  expect(work.map((one: { id: string }) => one.id)).toEqual([
    "1",
    "2",
    "3",
    "4",
    "5",
    "6",
    "7",
    "8",
    "0",
  ]);
  page("", "CAFE");
  expect(keep.mock.lastCall?.[0].work).toEqual([tickets[0]]);
  const order = workOrder(work.slice(-3), "7");
  const middle = step(order, 1);
  if (!middle) throw new Error("Missing second ticket");
  const last = step(middle, 1, true);
  if (!last) throw new Error("Missing last ticket");
  expect(last.projects?.[last.row]).toBe("PAY");
  const first = step(last, -1);
  if (!first) throw new Error("Missing first ticket");
  expect(first.projects?.[first.row]).toBe("CAT");
  expect(first.ids).toEqual(["7", "0"]);
});

test("a selected project stays named after its last ticket leaves My work", () => {
  const html = page("?project=EMPTY");
  expect(html).toContain("EMPTY (0)");
  expect(html).not.toContain("Change PAY-1");
  expect(html).toContain("Clear filters");
  const missing = page("?project=gone");
  expect(missing).toContain("Unavailable project");
  expect(missing).not.toContain("Change PAY-1");
});

vi.mock("./useLeftOpen", () => ({
  useLeftOpen: () => ({ ok: true, tickets }),
}));

test("each ticket to reassign has a place to return to across projects", () => {
  const html = page("?left=bo");
  expect(html).toContain("Tickets to reassign");
  expect(html.match(/data-list-row="\d+"/g)).toEqual(
    tickets.map(({ id }) => `data-list-row="${id}"`),
  );
});

test("a queued run says why it cannot start instead of claiming a result", () => {
  const queued = {
    ...runs[0],
    question: undefined,
    waiting: "folder",
    since: "2026-12-25T21:00:00Z",
  };
  waiting.mockReturnValueOnce([queued] as unknown as typeof runs);
  const html = page("");
  expect(html).toContain("Waiting to start");
  expect(html).toContain("No folder is approved");
  expect(html).not.toContain("Finished by");
});

test("an overnight stop gives the reason, local end and active time", () => {
  const stopped = {
    ...runs[0],
    question: undefined,
    ended: "failed",
    reason: "cost-limit",
    since: "2025-12-25T23:10:00Z",
    workedSeconds: 780,
  };
  waiting.mockReturnValueOnce([stopped] as unknown as typeof runs);
  const html = page("");
  expect(html).toContain("It reached the cost limit.");
  expect(html).toContain('dateTime="2025-12-25T23:10:00Z"');
  expect(html).toContain("13 min");
});
