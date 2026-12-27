import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import type { Agent } from "./agents";
import { createNewTickets } from "./newTickets";
import { TicketChoices } from "./TicketFields";
import { type InProject, ProjectTickets } from "./TicketPages";
import { listRows, noFilter } from "./ticketFilter";
import type { Ticket } from "./tickets";

const tickets = [1, 2, 3].map((number) => ({
  id: String(number),
  number,
  projectId: "p",
  title: "Receipt",
  status: "todo",
  priority: "none",
}));
vi.mock("./useNarrow", () => ({ useNarrow: () => true }));
vi.mock("./useAnswer", () => ({
  useAnswer: () => [
    {
      ok: true,
      tickets,
      labels: [],
      runs: [],
      members: [{ id: "b", name: "Bo" }],
    },
  ],
}));
vi.mock("react", async (load) => ({
  ...(await load<typeof import("react")>()),
  useSyncExternalStore: (_subscribe: unknown, read: () => unknown) => read(),
}));

function list(archived = false) {
  const props = {
    api: {},
    base: "",
    project: { id: "p", prefix: "PAY" },
  } as InProject;
  const create = { forms: createNewTickets(vi.fn()), assignees: vi.fn() };
  return renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(ProjectTickets, {
        ...props,
        create: archived ? undefined : create,
      }),
    ),
  ).match(/<li>.*?<\/li>/g);
}

test("on a phone every ticket names its change button and shows Nobody even when archived", () => {
  const rows = list();
  expect(rows).toHaveLength(3);
  for (const [index, row] of (rows ?? []).entries()) {
    expect(row).toContain(`aria-label="Change PAY-${3 - index}"`);
    expect(row).toContain('aria-expanded="false"');
    expect(row).toContain(">Nobody<");
  }
  expect(list(true)?.join("")).not.toContain("Change PAY-");
  expect(
    list(true)
      ?.join("")
      .match(/>Nobody</g),
  ).toHaveLength(3);
});

test("a saved choice stays in place until close, but lost access removes it at once", () => {
  const open = { id: "1", index: 2 };
  const changed = tickets.map((t) =>
    t.id === "1" ? { ...t, priority: "urgent", status: "done" } : t,
  ) as Ticket[];
  for (const filter of [
    { ...noFilter, status: "todo" },
    { ...noFilter, sort: "priority" },
  ] as const) {
    const { rows, pinned } = listRows(changed, filter, open);
    expect(rows.map((t) => t.number)).toEqual([3, 2, 1]);
    expect(rows[2]?.priority).toBe("urgent");
    expect(pinned?.position).toBe(filter.status ? -1 : 0);
    expect(listRows(changed, filter).rows.map((t) => t.number)).toEqual(
      filter.status ? [3, 2] : [1, 3, 2],
    );
    expect(
      listRows(changed.slice(1), filter, open).rows.map((t) => t.number),
    ).toEqual([3, 2]);
  }
});

test("only people are offered in a row, and only priority for an agent's ticket", () => {
  const choices = (assignee?: Ticket["assignee"]) =>
    renderToStaticMarkup(
      createElement(TicketChoices, {
        inList: true,
        ticket: { ...tickets[0], assignee } as Ticket,
        send: vi.fn(),
        latest: { get: vi.fn(), show: vi.fn() },
        agentLink: "Open PAY-1",
        assignees: vi.fn(),
        live: {} as InProject["live"],
      }),
    );
  expect(choices()).toContain("Choose an agent on the ticket");
  expect(choices()).toContain('value="person:b"');
  expect(choices().match(/<select/g)).toHaveLength(3);
  const agent = choices({ kind: "agent", id: "a", name: "Finch" });
  expect(agent.match(/<select/g)).toHaveLength(1);
  expect(agent).toContain(">Priority<");
  expect(agent).toContain("Open PAY-1");
  expect(agent).not.toMatch(/Status|Assignee|agent:a/);
});

test("only an available agent on an unblocked Backlog ticket gets a start shortcut", () => {
  const agent = { kind: "agent", id: "a", name: "Finch" } as const;
  const choices = (changes: Partial<Ticket>) =>
    renderToStaticMarkup(
      createElement(TicketChoices, {
        ticket: {
          ...tickets[0],
          status: "backlog",
          assignee: agent,
          ...changes,
        } as Ticket,
        agents: [{ id: agent.id, name: agent.name } as Agent],
        accountId: "b",
        defaultId: undefined,
        hasOtherAgents: false,
        question: null,
        send: vi.fn(),
        latest: { get: vi.fn(), show: vi.fn() },
        assignees: vi.fn(),
        live: {} as InProject["live"],
      }),
    );
  const button = "Start agent…";
  expect(choices({})).toContain(button);
  expect(choices({ blocked: true })).not.toContain(button);
  expect(choices({ assignee: { ...agent, left: true } })).not.toContain(button);
  expect(choices({ assignee: { ...agent, id: "other" } })).not.toContain(
    button,
  );
  expect(choices({ status: "in_review" })).not.toContain(button);
  expect(choices({ status: "todo" })).not.toContain(button);
});
