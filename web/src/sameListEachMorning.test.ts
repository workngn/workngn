import { createElement as h } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import type { TicketLabel } from "./labels";
import { TicketFilters, useFilter } from "./TicketFilters";
import { listRows, readFilter } from "./ticketFilter";
import type { Ticket } from "./tickets";

vi.mock("./useNarrow", () => ({ useNarrow: () => true }));

const customer: TicketLabel = { id: "c", name: "Client", color: "blue" };
const tickets = Array.from(
  { length: 400 },
  (_, i) =>
    ({
      id: String(i + 1),
      number: i + 1,
      status: "todo",
      priority: "high",
      labelIds: i < 60 ? ["c"] : [],
      assignee: { kind: "person", id: "b", name: "Bo", left: true },
    }) as Ticket,
);

type Morning = { labels: TicketLabel[]; all: Ticket[]; open?: string };

function List({ labels, all, open }: Morning) {
  const [filter, onChange] = useFilter(labels);
  const pinned = open ? { id: open, index: 0 } : undefined;
  const shown = listRows(all, filter, pinned).rows.length;
  const props = { filter, onChange, tickets: all, shown, labels };
  return h(TicketFilters, { ...props, withStatus: true });
}

/** The words above the list. */
function morning(search: string, change: Partial<Morning> = {}) {
  const list = h(List, { labels: [customer], all: tickets, ...change });
  const page = h(MemoryRouter, { initialEntries: [`/?${search}`] }, list);
  return renderToStaticMarkup(page)
    .replace(/<!-- -->/g, "")
    .replace(/&#x27;/g, "'")
    .replace(/<[^>]+>/g, " ");
}

const says = "that this project doesn't have";

test("a deleted label is named, and the other filters still count", () => {
  const page = morning("label=c&assignee=b", { labels: [] });
  expect(page).toContain(`a label ${says}`);
  expect(page).toContain("400 of 400 tickets");
  expect(morning("label=c", { labels: [] })).toContain("Clear filters");
  expect(morning("label=c")).not.toContain(says);
});

test("what the address asks for and nobody knows is named, but never repeated", () => {
  const page = morning("status=toString&priority=huge&sort=best&source=mail");
  expect(page).toContain(`a status, a priority, and an order ${says}`);
  for (const word of ["toString", "huge", "best", "mail"])
    expect(page).not.toContain(word);
  expect(morning("status=&source=mail")).not.toContain(says);
});

test("an open ticket that no longer fits doesn't count", () => {
  const changed = tickets.map((t) =>
    t.number === 60 ? { ...t, labelIds: [] } : t,
  );
  const page = morning("label=c&sort=priority", { all: changed, open: "60" });
  expect(page).toContain("59 of 400 tickets");
});

test("priority ties survive a reload and live changes reach the next list", () => {
  const filter = readFilter(
    new URLSearchParams("label=c&sort=priority&status=todo"),
  );
  const ids = (all: Ticket[]) =>
    listRows(all, filter).rows.map((t) => t.number);
  expect(ids(tickets.toReversed())).toEqual(ids(tickets));
  const updated = tickets.map((t) => {
    if (t.number === 61) return { ...t, labelIds: ["c"] };
    if (t.number === 59 || t.number === 60)
      return { ...t, status: "done" as const };
    return t;
  });
  expect(ids(updated)).toEqual([61, ...ids(tickets).slice(2)]);
});
