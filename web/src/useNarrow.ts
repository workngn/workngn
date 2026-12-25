import { useSyncExternalStore } from "react";

const query = "(max-width: 48rem)"; // as in design/parts.css, where the menu goes behind a button

function subscribe(listener: () => void) {
  const screen = window.matchMedia(query);
  screen.addEventListener("change", listener);
  return () => screen.removeEventListener("change", listener);
}

/** Whether the screen is as narrow as a phone. */
export const useNarrow = () =>
  useSyncExternalStore(subscribe, () => window.matchMedia(query).matches);
