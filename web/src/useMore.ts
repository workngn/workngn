import { useEffect, useRef, useState } from "react";
import { keepStill, showAboveBox } from "./useScrolling";

/**
 * Opens and closes the buttons of one message for a finger. A tap anywhere else closes them, so
 * only one message has them open. What the person tapped stays where it is.
 */
export function useMore() {
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const actions = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const isInside = (target: EventTarget | null) =>
      target instanceof Element &&
      (button.current?.contains(target) ||
        actions.current?.contains(target) ||
        !!target.closest(".reaction-picker"));
    const closeOnClick = ({ target }: MouseEvent) => {
      if (!isInside(target)) keepStill(target, () => setOpen(false));
    };
    const closeOnEscape = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.isComposing) return;
      const { target } = event;
      if (
        target instanceof Element &&
        target.closest(".reaction-picker, dialog")
      )
        return; // it closes itself first
      event.preventDefault(); // so that it doesn't close a thread too
      keepStill(button.current, () => setOpen(false));
      button.current?.focus({ preventScroll: true });
    };
    document.addEventListener("click", closeOnClick);
    document.addEventListener("keydown", closeOnEscape, true);
    return () => {
      document.removeEventListener("click", closeOnClick);
      document.removeEventListener("keydown", closeOnEscape, true);
    };
  }, [open]);

  function toggle() {
    keepStill(button.current, () => setOpen(!open));
    button.current?.focus({ preventScroll: true }); // Safari doesn't do it by itself
    if (!open && actions.current) showAboveBox(actions.current);
  }
  return { open, toggle, close: () => setOpen(false), button, actions };
}
