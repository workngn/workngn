import { useCallback, useEffect } from "react";
import type { Live } from "./live";
import type { TicketList, Tickets } from "./tickets";
import { useAnswer } from "./useAnswer";

const failed = (result: TicketList) => !result.ok;

export function useLeftOpen(api: Tickets, live: Live, person: string) {
  const ask = useCallback(() => api.mine(person), [api, person]);
  const [result, , reload] = useAnswer(ask, failed);
  useEffect(
    () =>
      live.subscribe(({ kind }) => {
        if (
          [
            "tickets",
            "projects",
            "channels",
            "agents",
            "members",
            "reload",
          ].includes(kind)
        )
          reload();
      }),
    [live, reload],
  );
  return result;
}

export function leftPath(person: string) {
  return `my-work?left=${encodeURIComponent(person)}`;
}
