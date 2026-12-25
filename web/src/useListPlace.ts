import { type MouseEvent, useEffect, useMemo, useRef } from "react";
import { useLocation, useNavigate } from "react-router";
import { type Owner, remembered } from "./remembered";

type Depth = { messages?: number; tickets?: number; last?: string };
type Place = Depth & { row: string };

/** Keep only an ID in history. The rows themselves always come from the server. */
export function useListPlace({ accountId, workspaceId }: Owner) {
  const location = useLocation();
  const navigate = useNavigate();
  const id = location.state?.listPlace;
  const place = useMemo(
    () => remembered.page({ accountId, workspaceId }, id) as Place | null,
    [accountId, workspaceId, id],
  );
  const focused = useRef(false);
  useEffect(() => {
    if (!place?.row || focused.current) return;
    const row = document.querySelector(
      `[data-list-row="${CSS.escape(place.row)}"]`,
    );
    const link =
      row instanceof HTMLAnchorElement ? row : row?.querySelector("a");
    if (!link) return;
    focused.current = true;
    link.focus({ preventScroll: true });
    link.scrollIntoView({ block: "center" });
  });

  // Save this entry before the link pushes the next one.
  const keep = (depth: Depth) => (event: MouseEvent) => {
    if (
      event.button !== 0 ||
      event.ctrlKey ||
      event.metaKey ||
      event.shiftKey ||
      event.altKey
    )
      return;
    if (!(event.target instanceof Element)) return;
    const row = event.target
      .closest("a")
      ?.closest<HTMLElement>("[data-list-row]")?.dataset.listRow;
    if (!row) return;
    const listPlace = remembered.savePage(
      { accountId, workspaceId },
      { ...depth, row },
    );
    navigate(location, {
      replace: true,
      state: { ...location.state, listPlace },
    });
  };
  return [place, keep] as const;
}
