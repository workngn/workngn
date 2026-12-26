import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import { createNewTickets } from "./newTickets";
import { type InProject, ProjectTickets } from "./TicketPages";

vi.mock("./useNarrow", () => ({ useNarrow: () => false }));
vi.mock("./useAnswer", () => ({
  useAnswer: () => [
    {
      ok: true,
      tickets: [],
      runs: [],
      members: [{ id: "b", name: "Bo" }],
      labels: [{ id: "bug", name: "Bug" }],
    },
  ],
}));

function form(assigneeId: string, label: string) {
  const forms = createNewTickets(vi.fn());
  forms.edit("p", "title", "Login");
  forms.choose("p", { assigneeId, priority: "urgent", labelIds: [label] });
  const props = { api: {}, base: "", project: { id: "p" } } as InProject;
  return renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(ProjectTickets, {
        ...props,
        create: { forms, assignees: vi.fn() },
      }),
    ),
  );
}

test("More starts closed with a summary", () => {
  const html = form("b", "bug");
  expect(html).toContain("More · Bo, Urgent, Bug");
  expect(html).not.toContain("<select");
});

test("a missing person and label are explained beside the kept title", () => {
  const html = form("gone", "deleted");
  expect(html).toContain("Login");
  expect(html).toContain("can no longer see");
  expect(html).toContain("A label was deleted");
});

vi.mock("react", async (load) => ({
  ...(await load<typeof import("react")>()),
  useSyncExternalStore: (_subscribe: unknown, read: () => unknown) => read(),
}));
