import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { useLocation } from "react-router";

/** The visit in the address bar. A page that is still on its way has it already, before it's drawn. */
export const visitNow = (): unknown => window.history.state?.key;

/**
 * Whether a window over the page is open. Leaving the page closes it, even with Back. But a page that was
 * already on its way when it opened only arrives below it. Otherwise it would close under someone's hands.
 */
export function useOpenOverPage() {
  const [open, setOpen] = useState(false);
  const openedAt = useRef<unknown>(undefined);
  const { key } = useLocation();
  // biome-ignore lint/correctness/useExhaustiveDependencies: every page that arrives is looked at
  useLayoutEffect(() => {
    if (visitNow() !== openedAt.current) setOpen(false);
  }, [key]);
  const change = useCallback((next: boolean) => {
    if (next) openedAt.current = visitNow();
    setOpen(next);
  }, []);
  return [open, change] as const;
}
