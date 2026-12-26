import type { Status } from "./tickets";

export function ticketOrder(rows: { id: string }[], row: string) {
  const ids = rows.map(({ id }) => id);
  return { ids, row, index: ids.indexOf(row) };
}

export type TicketOrder = ReturnType<typeof ticketOrder> & {
  projects?: Record<string, string>; // My work spans projects
  read?: string; // the ticket that is open, which stays open even if it leaves My work
  column?: Status;
  search?: string;
  find?: string; // what was typed on My work, which never stands in an address
  older?: boolean;
  limit?: number;
};

/** If the last ticket in this direction is gone, return to the nearest one left. */
export function step(order: TicketOrder, direction: 1 | -1, missing = false) {
  const ids = missing ? order.ids.toSpliced(order.index, 1) : order.ids;
  const index = missing
    ? Math.max(
        0,
        Math.min(ids.length - 1, order.index + (direction === 1 ? 0 : -1)),
      )
    : order.index + direction;
  const row = ids[index];
  return row ? { ...order, ids, row, index } : undefined;
}

export function workOrder(
  rows: { id: string; projectId: string }[],
  row: string,
): TicketOrder {
  return {
    ...ticketOrder(rows, row),
    read: row,
    projects: Object.fromEntries(rows.map((one) => [one.id, one.projectId])),
  };
}
