import { useCallback, useState } from "react";
import type { Message } from "./messages";

/**
 * Remembers the messages that the person is changing. If one is deleted elsewhere meanwhile, the
 * page still shows its row, because what they wrote is only there. See withHeld.
 */
export function useHeld() {
  const [held, setHeld] = useState<readonly Message[]>([]);
  const hold = useCallback((message: Message, on: boolean) => {
    setHeld((old) => {
      const others = old.filter(({ id }) => id !== message.id);
      return on ? [...others, message] : others;
    });
  }, []);
  return { held, hold };
}
