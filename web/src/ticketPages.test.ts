import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import { AgentSign, PersonSign } from "./design";
import { type InProject, ProjectTickets } from "./TicketPages";

vi.mock("./useAnswer", () => ({
  useAnswer: () => {
    const ticket = {
      projectId: "p",
      title: "Receipt",
      status: "todo",
      priority: "none",
    };
    const tickets = [
      { kind: "person", id: "b", name: "Bo" },
      { kind: "agent", id: "a", name: "Finch" },
      undefined,
    ].map((assignee, id) => ({
      ...ticket,
      id: String(id),
      number: id + 1,
      assignee,
    }));
    return [{ ok: true, tickets, labels: [], runs: [] }];
  },
}));

test("only assigned ticket links show a sign and a name", () => {
  const props = {
    api: {},
    base: "",
    project: { prefix: "PAY" },
  } as InProject;
  const html = renderToStaticMarkup(
    createElement(MemoryRouter, null, createElement(ProjectTickets, props)),
  );
  const rows = html.match(/<a .*?<\/a>/g) ?? [];
  const row = (number: number) =>
    rows.find((link) => link.includes(`PAY-${number}`));
  expect(row(1)).toContain(
    renderToStaticMarkup(
      createElement(PersonSign, { name: "Bo", small: true }),
    ),
  );
  expect(row(1)).toContain(">Bo<");
  expect(row(2)).toContain(
    renderToStaticMarkup(
      createElement(AgentSign, { name: "Finch", small: true }),
    ),
  );
  expect(row(2)).toContain(">Finch<");
  expect(row(3)).toContain(">Nobody<");
  expect(row(3)).not.toMatch(/w-sign|ticket-assignee|\bBo\b|Finch/);
});

vi.mock("./useNarrow", () => ({ useNarrow: () => false }));
