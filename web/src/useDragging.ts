import { type DragEvent, useEffect, useRef, useState } from "react";
import { type Columns, type Spot, spotAt, statuses } from "./board";

/** The browser's own dragging. "columns" is what the board shows, and "drop" gets the new spot. */
export function useDragging(
  columns: Columns,
  drop: (id: string, spot: Spot) => void,
  release: (value: undefined) => void,
) {
  // What the board shows. A quick drag can be over before the first redraw, so the card's ID is also kept here.
  const [drag, setDrag] = useState<{ id: string; spot?: Spot }>();
  const held = useRef<string>(undefined);
  const start = useRef<number>(undefined);
  // A native drag cancels the pointer but keeps the card until drop or dragend.
  useEffect(() => {
    let timer: number | undefined;
    const clear = () => window.clearTimeout(timer);
    const cancel = () => {
      if (!held.current) release(undefined);
    };
    // Keep the target through the click that follows pointerup.
    const up = () => {
      timer = window.setTimeout(cancel);
    };
    window.addEventListener("pointerdown", clear);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", cancel);
    window.addEventListener("blur", cancel);
    return () => {
      clear();
      window.removeEventListener("pointerdown", clear);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", cancel);
      window.removeEventListener("blur", cancel);
    };
  }, [release]);
  function end() {
    release(undefined);
    held.current = undefined;
    window.clearTimeout(start.current);
    setDrag(undefined);
  }
  // The browser reports the end only to the card. If someone else moved that card meanwhile, it may
  // be gone from its column. But the pointer moves again only when nothing is being dragged.
  const dragging = drag !== undefined;
  useEffect(() => {
    if (!dragging) return;
    const stop = () => {
      release(undefined);
      held.current = undefined;
      setDrag(undefined);
    };
    window.addEventListener("pointermove", stop);
    return () => window.removeEventListener("pointermove", stop);
  }, [dragging, release]);

  function over(event: DragEvent<HTMLElement>) {
    const id = held.current;
    if (!id) return; // a file, or something else that isn't a card
    event.preventDefault();
    event.dataTransfer.dropEffect = "move";
    const spot = spotUnder(event, columns, id);
    if (JSON.stringify(spot) !== JSON.stringify(drag?.spot))
      setDrag({ id, spot });
  }

  return {
    drag,
    card: (id: string, name: string) => ({
      draggable: true,
      onDragStart(event: DragEvent<HTMLElement>) {
        const card = event.currentTarget;
        const { left, top } = card.getBoundingClientRect();
        const { dataTransfer, clientX, clientY } = event;
        dataTransfer.effectAllowed = "move";
        dataTransfer.setData("text/plain", name);
        dataTransfer.setDragImage(card, clientX - left, clientY - top);
        // The browser takes the picture of the card first. A change right now would end the drag.
        held.current = id;
        start.current = window.setTimeout(() =>
          setDrag((old) => old ?? { id }),
        );
      },
      onDragEnd: end,
    }),
    board: {
      // The line that shows the spot moves the cards, so another one can be under the pointer at once.
      onDragEnter: over,
      onDragOver: over,
      onDragLeave(event: DragEvent<HTMLElement>) {
        const { currentTarget, relatedTarget } = event;
        if (!currentTarget.contains(relatedTarget as Node | null))
          setDrag((old) => old && { id: old.id });
      },
      onDrop(event: DragEvent<HTMLElement>) {
        const id = held.current;
        if (!id) return;
        event.preventDefault();
        end();
        drop(id, spotUnder(event, columns, id));
      },
    },
  };
}

/** The nearest column counts, so nobody has to hit it exactly, and in it the nearest gap between two cards. */
function spotUnder(
  event: DragEvent<HTMLElement>,
  columns: Columns,
  id: string,
): Spot {
  const { currentTarget, clientX, clientY } = event;
  let nearest = { away: Infinity, index: 0, column: currentTarget as Element };
  currentTarget.querySelectorAll("section").forEach((column, index) => {
    const { left, right, width } = column.getBoundingClientRect();
    if (width === 0) return; // a narrow screen shows only one
    const away = Math.max(left - clientX, clientX - right, 0);
    if (away < nearest.away) nearest = { away, index, column };
  });
  const above = [...nearest.column.querySelectorAll("[data-ticket]")].filter(
    (card) => {
      const { top, height } = card.getBoundingClientRect();
      return (
        card.getAttribute("data-ticket") !== id && top + height / 2 < clientY
      );
    },
  );
  return spotAt(columns, id, statuses[nearest.index] ?? "todo", above.length);
}
