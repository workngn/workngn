import { byName } from "./nameOrder";
import type { Priority, Status, Ticket } from "./tickets";
import { nameWithLeft, priorityWords, statusWords } from "./ticketWords";

/** Which tickets of a project to show. An empty text stands for all of them. */
export type Filter = {
  status: Status | "";
  assignee: string; // the person's ID
  priority: Priority | "";
  labels: string[]; // a ticket needs only one of them
  sort: Sort | ""; // only for the list, because the board has an order of its own
  /** What the address asks for and the project doesn't have, in words. */
  missing?: string[];
};

/** Without a choice, the newest tickets come first. */
export const sortWords = { oldest: "Oldest", priority: "Priority" };
type Sort = keyof typeof sortWords;

/** Chosen as the assignee, it finds the tickets that nobody has. */
export const nobody = "nobody";

export const noFilter: Filter = {
  status: "",
  assignee: "",
  priority: "",
  labels: [],
  sort: "",
};

const known = <Word extends string>(
  words: Record<Word, string>,
  value: string | null,
) => (value !== null && Object.hasOwn(words, value) ? (value as Word) : "");

/** Reads the filter from the address of the page. Whatever makes no sense is left out. */
export function readFilter(address: URLSearchParams): Filter {
  return {
    status: known(statusWords, address.get("status")),
    assignee: address.get("assignee") ?? "",
    priority: known(priorityWords, address.get("priority")),
    labels: [...new Set(address.getAll("label"))].filter(Boolean),
    sort: known(sortWords, address.get("sort")),
  };
}

/** The same for a project with these labels. It keeps what still makes sense, and says what doesn't. */
export function filterFor(
  address: URLSearchParams,
  labels: { id: string }[] | undefined,
): Filter {
  const read = readFilter(address);
  // A label that somebody deleted would hide every ticket.
  const there = read.labels.filter(
    (id) => labels?.some((one) => one.id === id) ?? true,
  );
  const lost = (name: "status" | "priority" | "sort") =>
    !read[name] && !!address.get(name);
  // Never the words of the address: whoever sends a link could put any sentence on the page.
  const missing = [
    there.length < read.labels.length && "a label",
    lost("status") && "a status",
    lost("priority") && "a priority",
    lost("sort") && "an order",
  ].filter((one) => one !== false);
  return { ...read, labels: there, missing };
}

/** Puts the filter into an address. The rest of the address stays. */
export function writeFilter(address: URLSearchParams, filter: Filter) {
  const next = new URLSearchParams(address);
  for (const name of ["status", "assignee", "priority", "sort"] as const) {
    if (filter[name]) next.set(name, filter[name]);
    else next.delete(name);
  }
  next.delete("label");
  for (const id of filter.labels) next.append("label", id);
  return next;
}

export const isFiltered = ({ status, assignee, priority, labels }: Filter) =>
  [status, assignee, priority, ...labels].some(Boolean);

export function matches(ticket: Ticket, filter: Filter): boolean {
  const { status, assignee, priority, labels } = filter;
  return (
    (!status || ticket.status === status) &&
    (!priority || ticket.priority === priority) &&
    (!assignee || (ticket.assignee?.id ?? nobody) === assignee) &&
    (labels.length === 0 ||
      labels.some((id) => ticket.labelIds?.includes(id) === true))
  );
}

const levels = Object.keys(priorityWords);

/** Puts tickets into the chosen order. Those of the same priority stay newest first. */
export function sorted(tickets: Ticket[], { sort }: Filter): Ticket[] {
  const level = (one: Ticket) => levels.indexOf(one.priority);
  return tickets.toSorted(
    (a, b) =>
      (sort === "priority" && level(b) - level(a)) ||
      (sort === "oldest" ? a.number - b.number : b.number - a.number),
  );
}

/** Everyone who has one of these tickets, by name. */
export function assigneesOf(tickets: Ticket[]) {
  // Neither the direction marks nor the note about leaving belong in the sort key.
  const people = new Map<
    string,
    { id: string; name: string; label?: string }
  >();
  for (const { assignee } of tickets) {
    if (!assignee) continue;
    const { id, name, left } = assignee;
    people.set(
      id,
      left ? { id, name, label: nameWithLeft(assignee) } : { id, name },
    );
  }
  return [...people.values()].sort(byName);
}

/** Keep the open ticket at its old position, but only while the server still lists it. */
export function listRows(
  tickets: Ticket[],
  filter: Filter,
  open?: { id: string; index: number },
) {
  const rows = sorted(
    tickets.filter((one) => matches(one, filter)),
    filter,
  );
  const ticket = open && tickets.find((one) => one.id === open.id);
  if (!open || !ticket) return { rows, ordered: rows };
  const position = rows.indexOf(ticket);
  const ordered = rows.slice();
  if (position >= 0) rows.splice(position, 1);
  rows.splice(open.index, 0, ticket);
  return {
    rows,
    ordered,
    pinned: { ticket, position, index: rows.indexOf(ticket) },
  };
}
