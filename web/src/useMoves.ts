import { useEffect, useRef, useState } from "react";
import { type MoveResult, moveNotice, type Spot } from "./board";
import type { Ticket, TicketResult } from "./tickets";

type Waiting = { spot: Spot; slow: boolean };

/** "told" is a move that somebody else replaced, and "over" one that nobody has to hear about any more. */
type Result = { reply: MoveResult; state?: "told" | "over" };

// Only a move at about the same moment replaces mine. Later ones are ordinary work on the board.
const sameMoment = 10_000; // milliseconds
const timeToRead = 30_000;
const slowAfter = 500; // milliseconds before a card says that it is being saved

/**
 * The moves on their way to the server. The board already shows them. They are sent one after the
 * other, because a card can go below another one that was moved just before.
 */
export function useMoves(
  tickets: ReadonlyMap<string, Ticket>,
  change: (ticket: Ticket, spot: Spot) => Promise<TicketResult>,
  onSaved: (ticket: Ticket) => void,
  onRefused: () => void,
) {
  // The order of a Map is the order in which things were added.
  const [waiting, setWaiting] = useState<ReadonlyMap<string, Waiting>>(
    new Map(),
  );
  const [results, setResults] = useState<ReadonlyMap<string, Result>>(
    new Map(),
  );
  const last = useRef<Promise<unknown>>(Promise.resolve());
  // A correction may be queued before the first move gives the card a new version.
  const pending = useRef(new Map<string, { spot: Spot; version: number }>());

  function mark(reply: MoveResult, from: Result["state"], to: Result["state"]) {
    setResults((all) => {
      const found = [...all].find(([, one]) => one.reply === reply);
      return found && found[1].state === from
        ? new Map(all).set(found[0], { reply, state: to })
        : all;
    });
  }
  useEffect(() => {
    for (const [id, { reply, state }] of results) {
      const ticket = tickets.get(id);
      if (state || !ticket || ticket.version <= reply.version) continue;
      if (!moveNotice(reply, ticket)) continue;
      mark(reply, undefined, "told");
      window.setTimeout(() => mark(reply, "told", "over"), timeToRead);
    }
  });

  function move(ticket: Ticket, spot: Spot) {
    const { id } = ticket;
    const queue = pending.current.get(id) ?? { spot, version: ticket.version };
    queue.spot = spot;
    pending.current.set(id, queue);
    const mine: Waiting = { spot, slow: false };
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
      // Only the last of several quick moves has something to explain.
      if (queue.spot === spot) {
        pending.current.delete(id);
        const reply: MoveResult = result.ok
          ? {
              version: result.ticket.version,
              place: result.ticket.place,
              status: result.ticket.status,
            }
          : {
              message: result.message,
              decision: result.decision,
              version: Math.max(ticket.version, queue.version),
            };
        setResults((all) => new Map(all).set(id, { reply }));
        if (result.ok)
          window.setTimeout(() => mark(reply, undefined, "over"), sameMoment);
      }
      // If the card was moved again meanwhile, that move is still waiting.
      setWaiting((all) =>
        all.get(id)?.spot === spot ? without(all, id) : all,
      );
      if (!result.ok) onRefused();
    });
  }

  return {
    move,
    spots: [...waiting].map(([id, { spot }]) => [id, spot] as const),
    isSlow: (id: string) => waiting.get(id)?.slow === true,
    feedback(ticket: Ticket) {
      const { reply, state } = results.get(ticket.id) ?? {};
      if (!reply || waiting.has(ticket.id)) return {};
      if (state === "over") return { over: true };
      const message = moveNotice(reply, ticket);
      // A newer version may have moved too. Don't label it "Not moved".
      return "message" in reply &&
        !reply.decision &&
        reply.version === ticket.version
        ? { problem: message }
        : { notice: message };
    },
  };
}

function without<T>(all: ReadonlyMap<string, T>, id: string) {
  if (!all.has(id)) return all;
  const rest = new Map(all);
  rest.delete(id);
  return rest;
}
