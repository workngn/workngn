import { useMemo, useSyncExternalStore } from "react";
import { type Outbox, unsentPlaces } from "./outbox";

/** The channels and conversations with a message that couldn't be sent, also in a thread. */
export function useUnsentPlaces(outbox: Outbox) {
  const entries = useSyncExternalStore(
    outbox.subscribe,
    outbox.entries,
    outbox.entries, // for tests, which draw without a page
  );
  return useMemo(() => unsentPlaces(entries), [entries]);
}

/** Stands beside such a place in the menu. The bar on a phone looks for it there, see Frame.tsx. */
export const NotSent = () => <span className="not-sent">Not sent</span>;
