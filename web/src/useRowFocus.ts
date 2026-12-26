import { useLayoutEffect, useRef } from "react";
import { focusOn, onFocusLost } from "./focus";

/** Look up the old neighbors in the new list, even across section headings. */
export function useRowFocus(
  ids: string[],
  focus: (row: HTMLElement) => void = focusOn,
  onLost?: (id: string, next: string | undefined) => void,
) {
  const heading = useRef<HTMLHeadingElement>(null);
  const rows = useRef(new Map<string, HTMLElement>());

  // The order belongs to the old list, the announcement to the new one.
  const report = useRef(onLost);
  useLayoutEffect(() => {
    report.current = onLost;
  });

  function rowRef(id: string) {
    return (row: HTMLElement | null) => {
      if (!row) return;
      const current = rows.current;
      current.set(id, row);
      const lost = onFocusLost(row, () => {
        const index = ids.indexOf(id);
        const next =
          ids.slice(index).find((key) => current.has(key)) ??
          ids.slice(0, index).findLast((key) => current.has(key));
        report.current?.(id, next);
        const target = next && current.get(next);
        if (target) focus(target);
        else focusOn(heading.current);
      });
      return () => {
        current.delete(id);
        lost?.();
      };
    };
  }
  return { heading, rowRef };
}
