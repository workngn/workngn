import { createContext, useContext, useMemo } from "react";
import type { Kept, LastSeen } from "./lastSeen";

/** What this tab showed last in the open workspace. */
export const LastSeenContext = createContext<LastSeen | undefined>(undefined);

/** The copy of one place, for "useAnswer". "needs" must stay the same function between redraws. */
export function useKept<T>(
  key: string,
  needs: (value: T) => readonly string[] | undefined,
): Kept<T> | undefined {
  const seen = useContext(LastSeenContext);
  return useMemo(() => seen?.place(key, needs), [seen, key, needs]);
}
