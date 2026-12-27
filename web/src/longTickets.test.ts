import { type ComponentProps, createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter, Route, Routes } from "react-router";
import { expect, test, vi } from "vitest";
import { BoardPage } from "./BoardPage";
import { type InProject, ProjectTickets } from "./TicketPages";

const tickets = Array.from({ length: 2000 }, (_, i) => ({
  id: String(i + 1),
  number: i + 1,
  version: 1,
  projectId: "p",
  title: "Receipt",
  status: i % 2 ? "todo" : "backlog",
  priority: "none",
  place: String(i).padStart(4, "0"),
}));

vi.mock("./useAnswer", () => ({
  useAnswer: () => [{ ok: true, tickets, labels: [], runs: [] }],
}));
vi.mock("./useNarrow", () => ({ useNarrow: () => false }));

const project = { id: "p", name: "Payments", prefix: "PAY" };

function list(search = "", ticketLimit?: number) {
  const props = { api: {}, base: "", project } as InProject;
  return renderToStaticMarkup(
    createElement(
      MemoryRouter,
      {
        initialEntries: [{ pathname: "/p/p", search, state: { ticketLimit } }],
      },
      createElement(ProjectTickets, props),
    ),
  );
}

test("the list starts with 50 links and keeps the full count", () => {
  const html = list();
  expect(html.match(/<li>/g)?.length).toBe(50);
  expect(html).toContain("2,000 tickets");
  expect(html).toContain("Show more");
  expect(html).toContain('href="/p/p/t/2000"');
  expect(html).not.toContain('href="/p/p/t/1950"');
});

test("going back restores the expanded, filtered list in order", () => {
  const html = list("?status=todo&sort=oldest", 100);
  expect(html.match(/<li>/g)?.length).toBe(100);
  expect(html).toContain("1,000 of 2,000 tickets");
  expect(html).toContain('href="/p/p/t/200"');
  expect(html).not.toContain('href="/p/p/t/202"');
});

test("the board draws 50 cards per column and counts all matches", () => {
  const props = {
    api: {},
    agentApi: { list: () => {} },
    base: "",
    projects: { ok: true, projects: [project] },
    channels: [],
    computerApi: { list: async () => ({ computers: [] }) },
    live: { subscribe: () => () => {} },
    forms: { read: () => ({ draft: { title: "" } }) },
  } as unknown as ComponentProps<typeof BoardPage>;
  const html = renderToStaticMarkup(
    createElement(
      MemoryRouter,
      { initialEntries: ["/p/p/board?priority=none"] },
      createElement(
        Routes,
        null,
        createElement(Route, {
          path: "/p/:projectId/board",
          element: createElement(BoardPage, props),
        }),
      ),
    ),
  );
  expect(html.match(/data-ticket=/g)?.length).toBe(100);
  expect(html.match(/Show more/g)?.length).toBe(2);
  expect(html).toContain("2,000 of 2,000 tickets");
});
