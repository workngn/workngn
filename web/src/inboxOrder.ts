import {
  firstOf,
  type Inbox,
  type InboxRow,
  listDownTo,
  placeOf,
} from "./inbox";

export function isInboxPlace(
  address: string,
  pathname: string,
  hash: string,
  search = "",
) {
  // The tickets of somebody who left are at "my-work?left=…".
  if (address === pathname + hash || address === pathname + search + hash)
    return true;
  const run = /^(.*)#run-(\d+)$/.exec(address);
  return !!run && pathname === `${run[1]}/changes/${run[2]}`;
}

export function inboxEntries(rows: InboxRow[]) {
  return rows.flatMap((row) => {
    const place = placeOf(row);
    if (!place) return [];
    // A mention can point to the opening message itself.
    const goTo =
      firstOf(row) ??
      (place.startsWith("c/") && place.includes("/t/")
        ? row.message?.id
        : undefined);
    return [{ id: row.id, place, goTo }];
  });
}

type Entry = { id: string; place: string; goTo?: string | undefined };
export type InboxOrder = {
  entries: Entry[];
  row: string;
  last: string;
  index: number;
};

export function inboxPosition(
  entries: Entry[],
  row: string,
  open: string[],
  done: string[],
) {
  const waiting = new Set(open);
  const known = new Set([...open, ...done]);
  const visible = entries.filter((entry) => known.has(entry.id));
  const index = entries.findIndex((entry) => entry.id === row);
  return {
    number: visible.findIndex((entry) => entry.id === row) + 1,
    total: visible.length,
    done: !waiting.has(row),
    fresh: open.filter((id) => id > (entries[0]?.id ?? "")).length,
    previous: entries.slice(0, index).findLast((entry) => known.has(entry.id)),
    next: entries.slice(index + 1).find((entry) => waiting.has(entry.id)),
  };
}

// Only the server can distinguish a finished entry from a lost one.
export async function checkInbox(api: Inbox, order: InboxOrder) {
  const open = await listDownTo(api.list, order.last);
  if (!open.ok) return open;
  const ids = open.rows.map((row) => row.id);
  // A newer message can now stand for the whole conversation or thread.
  for (const row of open.rows) {
    const { group } = row;
    if (!group) continue;
    const place = placeOf(row);
    const entry = order.entries.find(
      (entry) =>
        entry.place === place && entry.id >= group.oldest && entry.id < row.id,
    );
    if (entry) ids.push(entry.id);
  }
  const missing = order.entries.findLast((entry) => !ids.includes(entry.id));
  const done = missing
    ? await listDownTo((before) => api.list(before, true), missing.id)
    : undefined;
  if (done && !done.ok) return done;
  return {
    ok: true as const,
    position: inboxPosition(
      order.entries,
      order.row,
      ids,
      done?.rows.map((row) => row.id) ?? [],
    ),
    empty: !open.rows.length && !open.earlier,
  };
}
