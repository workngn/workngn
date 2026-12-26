import type { components } from "./api/schema.gen";
import { type TicketOrder, ticketOrder } from "./ticketOrder";
import type { Status, Ticket } from "./tickets";
import { statusWords } from "./ticketWords";

/** The cards of each status, from top to bottom. */
export type Columns = Record<Status, Ticket[]>;
/** Where a card should go, in words that stay true while others move cards: see TicketPlace in the API. */
export type Spot = {
  status: Status;
  place: components["schemas"]["TicketPlace"];
};

export const statuses = Object.keys(statusWords) as Status[];

/** The board as the server knows it, with the moves on top that it hasn't confirmed yet. */
export function inColumns(
  tickets: Ticket[],
  moves: Iterable<readonly [string, Spot]>,
  menu?: { id: string; status: Status; index: number },
): Columns {
  const columns = Object.fromEntries(
    statuses.map((status) => [status, [] as Ticket[]]),
  ) as Columns;
  // Places are compared letter by letter, as in the database.
  const sorted = [...tickets].sort((a, b) =>
    a.place < b.place ? -1 : a.place > b.place ? 1 : 0,
  );
  for (const ticket of sorted) columns[ticket.status].push(ticket);
  let all = columns;
  for (const [id, spot] of moves) all = withMove(all, id, spot);
  // Keep the menu mounted while live updates move the ticket, but never restore a missing ticket.
  if (menu) {
    const at = findCard(all, menu.id);
    if (at && (at.status !== menu.status || at.index !== menu.index))
      return withMove(
        all,
        menu.id,
        spotAt(all, menu.id, menu.status, menu.index),
      );
  }
  return all;
}

/** The column that a phone opens on: the first with something in it, and what is to do before what is over. */
export function firstFilled(columns: Columns): Status {
  const order: Status[] = [
    "todo",
    "in_progress",
    "in_review",
    "backlog",
    "done",
    "cancelled",
  ];
  return order.find((status) => columns[status].length > 0) ?? "todo";
}

export function findCard(columns: Columns, id: string) {
  for (const status of statuses) {
    const index = columns[status].findIndex((one) => one.id === id);
    if (index >= 0) return { status, index };
  }
  return undefined;
}

/** Take the whole filtered column before Show more limits the cards on screen. */
export function cardOrder(columns: Columns, id: string) {
  const column = findCard(columns, id)?.status;
  return { ...ticketOrder(column ? columns[column] : [], id), column };
}

export function returnCard(columns: Columns, id: string, order?: TicketOrder) {
  if (findCard(columns, id)) return id;
  if (!order?.column) return;
  const remaining = new Set(columns[order.column].map((card) => card.id));
  const index = order.ids.indexOf(id);
  return (
    order.ids.slice(index + 1).find((row) => remaining.has(row)) ??
    order.ids.slice(0, index).findLast((row) => remaining.has(row))
  );
}

/** Moves a card by the same rule as the server, see place.go. */
export function withMove(columns: Columns, id: string, spot: Spot): Columns {
  const from = findCard(columns, id);
  const ticket = from && columns[from.status][from.index];
  if (!ticket) return columns;
  const { status, place } = spot;
  const moved = { ...ticket, status };
  if (status !== "in_review") moved.awaitingDecision = undefined;
  const rest = columns[from.status].filter((one) => one !== ticket);
  const others = status === from.status ? rest : columns[status];
  const below = others.findIndex((one) => one.id === place.below);
  const above = others.findIndex((one) => one.id === place.above);
  const index = below >= 0 ? below + 1 : Math.max(above, 0);
  return {
    ...columns,
    [from.status]: rest,
    [status]: others.toSpliced(index, 0, moved),
  };
}

/** The spot of a card that should have so many others above it in this column. */
export function spotAt(
  columns: Columns,
  id: string,
  status: Status,
  index: number,
): Spot {
  const others = columns[status].filter((one) => one.id !== id);
  const at = Math.min(Math.max(index, 0), others.length);
  const below = others[at - 1]?.id;
  const above = others[at]?.id;
  return {
    status,
    place: { ...(below && { below }), ...(above && { above }) },
  };
}

const sideways: Record<string, number> = { ArrowLeft: -1, ArrowRight: 1 };
const upAndDown: Record<string, number> = { ArrowUp: -1, ArrowDown: 1 };

/** Where a key moves a picked card. Nothing for other keys, and at the last column. */
export function step(
  columns: Columns,
  id: string,
  key: string,
): Spot | undefined {
  const from = findCard(columns, id);
  if (!from) return undefined;
  const { status, index } = from;
  if (key === "Home") return spotAt(columns, id, status, 0);
  if (key === "End") return spotAt(columns, id, status, Infinity);
  const rows = upAndDown[key];
  if (rows) return spotAt(columns, id, status, index + rows);
  const next = statuses[statuses.indexOf(status) + (sideways[key] ?? NaN)];
  return next && spotAt(columns, id, next, index);
}

/** The card that a key goes to. */
export function neighbour(
  columns: Columns,
  id: string,
  key: string,
): string | undefined {
  const from = findCard(columns, id);
  if (!from) return undefined;
  if (key === "Home") return columns[from.status][0]?.id;
  if (key === "End") return columns[from.status].at(-1)?.id;
  const rows = upAndDown[key];
  if (rows) return columns[from.status][from.index + rows]?.id;
  const side = sideways[key];
  if (!side) return undefined;
  for (let at = statuses.indexOf(from.status) + side; ; at += side) {
    const status = statuses[at];
    if (!status) return undefined;
    const cards = columns[status];
    if (cards.length > 0)
      return cards[Math.min(from.index, cards.length - 1)]?.id;
  }
}

/** Puts a newer version of a ticket into the list. One that isn't there is only added if "add" says so. */
export function putTicket(
  tickets: Ticket[],
  ticket: Ticket,
  add = false,
): Ticket[] {
  const old = tickets.find((one) => one.id === ticket.id);
  if (!old) return add ? [ticket, ...tickets] : tickets;
  if (old.version >= ticket.version) return tickets;
  return tickets.map((one) => (one === old ? ticket : one));
}
