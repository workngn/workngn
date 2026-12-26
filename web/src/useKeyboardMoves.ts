import { type KeyboardEvent, useEffect, useRef, useState } from "react";
import {
  type Columns,
  findCard,
  neighbour,
  type Spot,
  spotAt,
  step,
  withMove,
} from "./board";
import { cardOf } from "./useOpenCard";

type Props = {
  columns: Columns;
  /** The part of it that is on the page, with this card in any case. */
  visible: (all: Columns, keep: string) => Columns;
  /** Says a line for screen readers. */
  say: (line: string) => void;
  nameOf: (id: string) => string;
  /** Such as "Todo, 2 of 5". */
  whereIs: (columns: Columns, id: string) => string;
  drop: (id: string, spot: Spot) => void;
  /** Focuses a card after the next redraw. A card in another column is a new element. */
  focus: (id: string, destination?: Spot["status"]) => void;
  open: (id: string) => void;
  readOnly: boolean;
};

/**
 * The arrows go from card to card. Space picks a card up, the arrows then move it, Space puts it
 * down and Escape cancels. Only the end of it is a change that others see.
 */
export function useKeyboardMoves(props: Props) {
  const { columns, visible, say, nameOf, whereIs, drop } = props;
  const { focus, open, readOnly } = props;
  const [picked, setPicked] = useState<{ id: string; spot: Spot }>();
  // Someone else may have taken the card away meanwhile.
  const held = picked && findCard(columns, picked.id) ? picked : undefined;
  const shown = held ? withMove(columns, held.id, held.spot) : columns;

  function cancel() {
    if (!held) return;
    setPicked(undefined);
    const { id } = held;
    say(`Cancelled. ${nameOf(id)} is back in ${whereIs(columns, id)}.`);
  }
  // Whoever goes elsewhere lets go of the card.
  const latest = useRef(cancel);
  useEffect(() => {
    latest.current = cancel;
  });
  const heldId = held?.id;
  useEffect(() => {
    if (!heldId) return;
    // The link and the menu in the card count as elsewhere too, because they have their own keys.
    const elsewhere = ({ target }: Event) => {
      if (target !== cardOf(heldId)) latest.current();
    };
    document.addEventListener("focusin", elsewhere);
    document.addEventListener("pointerdown", elsewhere);
    return () => {
      document.removeEventListener("focusin", elsewhere);
      document.removeEventListener("pointerdown", elsewhere);
    };
  }, [heldId]);

  function onKeyDown(event: KeyboardEvent<HTMLElement>, id: string) {
    // Not the keys of the link and the menu inside the card.
    if (event.target !== event.currentTarget) return;
    if (event.ctrlKey || event.metaKey || event.altKey) return;
    const { key } = event;
    const move = key.startsWith("Arrow") || key === "Home" || key === "End";
    if (held && (key === " " || key === "Enter")) {
      setPicked(undefined);
      drop(id, held.spot);
    } else if (held && key === "Escape") {
      cancel();
      focus(id, findCard(columns, id)?.status);
    } else if (held && move) {
      const spot = step(visible(shown, id), id, key);
      if (spot) {
        setPicked({ id, spot });
        say(`${whereIs(withMove(columns, id, spot), id)}.`);
        focus(id, spot.status);
      }
    } else if (key === " " && !readOnly) {
      const from = findCard(columns, id);
      if (!from) return;
      setPicked({ id, spot: spotAt(columns, id, from.status, from.index) });
      say(
        `Picked up ${nameOf(id)} in ${whereIs(columns, id)}. The arrows move it, Space puts it down, Escape cancels.`,
      );
    } else if (key === "Enter") {
      open(id);
    } else if (move) {
      const cards = visible(columns, id);
      const next = neighbour(cards, id, key);
      if (next) {
        if (key === "ArrowUp" || key === "ArrowDown") say("");
        else say(`${whereIs(columns, next)}.`);
        focus(next, findCard(cards, next)?.status);
      }
    } else {
      return;
    }
    event.preventDefault(); // Space and the arrows would scroll the page
  }
  return { shown, heldId, onKeyDown };
}
