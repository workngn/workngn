import { useRef, useState } from "react";
import type { Spot } from "./board";
import type { Ticket, TicketResult } from "./tickets";

type Waiting = { spot: Spot; slow: boolean };
type Refused = { message: string; version: number };

const slowAfter = 500; // milliseconds before a card says that it is being saved

/**
 * The moves on their way to the server. The board already shows them. They are sent one after the
 * other, because a card can go below another one that was moved just before.
 */
export function useMoves(
  change: (ticket: Ticket, spot: Spot) => Promise<TicketResult>,
  onSaved: (ticket: Ticket) => void,
  onRefused: () => void,
) {
  // The order of a Map is the order in which things were added.
  const [waiting, setWaiting] = useState<ReadonlyMap<string, Waiting>>(
    new Map(),
  );
  const [refused, setRefused] = useState<ReadonlyMap<string, Refused>>(
    new Map(),
  );
  const last = useRef<Promise<unknown>>(Promise.resolve());
  // A correction may be queued before the first move gives the card a new version.
  const pending = useRef(new Map<string, { spot: Spot; version: number }>());

  function move(ticket: Ticket, spot: Spot) {
    const { id } = ticket;
    const queue = pending.current.get(id) ?? { spot, version: ticket.version };
    queue.spot = spot;
    pending.current.set(id, queue);
    const mine: Waiting = { spot, slow: false };
    setRefused((all) => without(all, id));
    setWaiting((all) => new Map(without(all, id)).set(id, mine));
    const timer = window.setTimeout(
      () =>
        setWaiting((all) =>
          all.get(id)?.spot === spot
            ? new Map(all).set(id, { spot, slow: true })
            : all,
        ),
      slowAfter,
    );
    last.current = last.current.then(async () => {
      const result: TicketResult = await change(ticket, spot);
      window.clearTimeout(timer);
      if (result.ok) {
        queue.version = result.ticket.version;
        onSaved(result.ticket);
      }
      if (queue.spot === spot) pending.current.delete(id);
      // If the card was moved again meanwhile, that move is still waiting.
      setWaiting((all) =>
        all.get(id)?.spot === spot ? without(all, id) : all,
      );
      if (result.ok) return;
      if (queue.spot === spot) {
        const version = Math.max(ticket.version, queue.version);
        setRefused((all) =>
          new Map(all).set(id, { message: result.message, version }),
        );
      }
      onRefused();
    });
  }

  return {
    move,
    spots: [...waiting].map(([id, { spot }]) => [id, spot] as const),
    isSlow: (id: string) => waiting.get(id)?.slow === true,
    /** Why the last move of this card failed. A newer version means that it wasn't lost, or no longer matters. */
    problem(ticket: Ticket) {
      const no = refused.get(ticket.id);
      return no?.version === ticket.version && !waiting.has(ticket.id)
        ? no.message
        : undefined;
    },
  };
}

function without<T>(all: ReadonlyMap<string, T>, id: string) {
  if (!all.has(id)) return all;
  const rest = new Map(all);
  rest.delete(id);
  return rest;
}
