import { type MouseEvent, useEffect, useMemo, useRef } from "react";
import { useLocation, useNavigate } from "react-router";
import { focusOn } from "./focus";
import type { InboxOrder } from "./inboxOrder";
import { type Owner, remembered } from "./remembered";
import { type TicketOrder, ticketOrder, workOrder } from "./ticketOrder";

type Depth = {
  skills?: { search: string; recent: boolean; showArchived: boolean };
  directSearch?: string;
  directChoice?: string;
  keptNew?: string[];
  agentSearch?: string;
  agentChoice?: string;
  agentOrder?: string[];
  showArchived?: boolean;
  labelSearch?: string;
  channelSearch?: string;
  membership?: string;
  reassign?: boolean;
  entries?: InboxOrder["entries"];
  messages?: number;
  tickets?: number;
  last?: string;
  find?: string;
};
type Place = Depth & {
  row: string;
  archived?: boolean;
  sectionIndex?: number;
  top?: number;
  index?: number;
  limit?: number;
  older?: boolean;
};
type List =
  | Depth
  | ProjectList
  | { work: { id: string; projectId: string }[]; find: string };
type ProjectList = {
  rows: { id: string }[];
  limit: number;
  older: boolean;
};

export function sectionPlace(
  place: Place | null,
  active: { id: string }[],
  archived: { id: string }[],
) {
  if (place?.sectionIndex === undefined) return place;
  const rows = place.archived ? archived : active;
  if (rows.some((one) => one.id === place.row)) return place;
  const next = rows[place.sectionIndex] ?? rows.at(-1);
  return next ? { ...place, row: next.id } : place;
}

export function useListPlace(owner: Owner) {
  const saved = useSavedList(owner);
  useReturnToRow(saved[0]);
  return saved;
}

/** Only choose a replacement once all groups have arrived. */
export function useReturnToRow(
  place: Place | null,
  ready?: boolean,
  onMissing?: (id: string) => void,
) {
  const focused = useRef(false);
  useEffect(() => {
    if (!place?.row || focused.current || ready === false) return;
    let row = document.querySelector(
      `[data-list-row="${CSS.escape(place.row)}"]`,
    );
    if (!row && ready && place.index !== undefined) {
      onMissing?.(place.row);
      const rows = document.querySelectorAll(
        "projects" in place
          ? 'main [data-list-row]:not([data-list-row^="run-"])'
          : "main [data-list-row]",
      );
      row = rows[Math.min(place.index, rows.length - 1)] ?? null;
    }
    const link =
      row instanceof HTMLAnchorElement
        ? row
        : row?.querySelector<HTMLElement>("a, button[data-start]");
    const target =
      link ?? (ready && document.querySelector<HTMLElement>("main h1"));
    if (!target) return;
    focused.current = true;
    if (link) link.focus({ preventScroll: true });
    else focusOn(target);
    if (
      row &&
      place.top !== undefined &&
      place.top >= 0 &&
      place.top + row.getBoundingClientRect().height <= window.innerHeight
    )
      window.scrollBy(0, row.getBoundingClientRect().top - place.top);
    else target.scrollIntoView({ block: "center" });
  });
}

/** Keep only an ID in history. The rows themselves always come from the server. */
export function useSavedList({ accountId, workspaceId }: Owner) {
  const location = useLocation();
  const navigate = useNavigate();
  const id = location.state?.listPlace;
  const place = useMemo(
    () =>
      id
        ? (remembered.page({ accountId, workspaceId }, id) as Place | null)
        : null,
    [accountId, workspaceId, id],
  );

  function save(saved: Place | TicketOrder) {
    const listPlace = remembered.savePage({ accountId, workspaceId }, saved);
    navigate(location, {
      replace: true,
      state: { ...location.state, listPlace },
    });
    return listPlace;
  }

  // Save this entry before the link pushes the next one.
  const keep = (depth: List) => (event: MouseEvent) => {
    if (
      event.button !== 0 ||
      event.ctrlKey ||
      event.metaKey ||
      event.shiftKey ||
      event.altKey
    )
      return;
    if (!(event.target instanceof Element)) return;
    const link = event.target.closest("a");
    const item = link?.closest<HTMLElement>("[data-list-row]");
    const row = item?.dataset.listRow;
    if (!link || !item || !row) return;
    if ("work" in depth && !row.startsWith("run-")) {
      const ticketList = save({
        ...workOrder(depth.work, row),
        search: location.search,
        find: depth.find,
      });
      event.preventDefault();
      navigate(link.pathname, { state: { ticketList } });
      return;
    }
    const saved =
      "rows" in depth
        ? ({
            ...ticketOrder(depth.rows, row),
            limit: depth.limit,
            older: depth.older,
            search: location.search,
          } satisfies TicketOrder)
        : {
            ...("work" in depth ? {} : depth),
            row,
            ...((item.dataset.archived !== undefined ||
              "reassign" in depth) && {
              top: item.getBoundingClientRect().top,
            }),
            ...(item.dataset.archived !== undefined && {
              archived: item.dataset.archived === "true",
              sectionIndex: [...(item.parentElement?.children ?? [])].indexOf(
                item,
              ),
            }),
            index: [
              ...event.currentTarget.querySelectorAll("[data-list-row]"),
            ].indexOf(item),
          };
    const listPlace = save(saved);
    if ("skills" in depth) {
      event.preventDefault();
      navigate(link.pathname, { state: { listPlace } });
    } else if ("entries" in depth) {
      const entry = depth.entries?.find((one) => one.id === row);
      if (!entry) return;
      event.preventDefault();
      navigate(link.pathname + link.search + link.hash, {
        state: { inboxOrder: listPlace, goTo: entry.goTo },
      });
    } else if ("agentSearch" in depth && link.pathname.endsWith(`/${row}`)) {
      event.preventDefault();
      navigate(link.pathname, { state: { listPlace } });
    } else if ("rows" in depth) {
      event.preventDefault();
      navigate(link.pathname, { state: { ticketList: listPlace } });
    }
  };
  return [place, keep, save] as const;
}
