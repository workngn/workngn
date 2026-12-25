import { useCallback, useEffect, useState } from "react";
import type { Live } from "./live";
import { asDeleted, type Message } from "./messages";

/**
 * Remembers the messages that the person is changing. If one is deleted elsewhere meanwhile, the
 * page still shows its row, because what they wrote is only there. See withHeld.
 */
export function useHeld(live: Live) {
  const [held, setHeld] = useState<readonly Message[]>([]);
  const hold = useCallback((message: Message, on: boolean) => {
    setHeld((old) => {
      const others = old.filter(({ id }) => id !== message.id);
      return on ? [...others, message] : others;
    });
  }, []);
  useEffect(() => {
    if (!held.length) return;
    return live.subscribe((news) => {
      if (news.kind === "deleted")
        setHeld((old) => deleteHeld(old, news.messageId));
    });
  }, [live, held.length]);
  return { held, hold };
}

/** If the first loaded row goes away, withHeld can't tell that from a gap. */
export function deleteHeld(held: readonly Message[], id: string) {
  return held.map((message) =>
    message.id === id ? asDeleted(message) : message,
  );
}
