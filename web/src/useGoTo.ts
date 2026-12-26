import { type RefObject, useEffect, useRef } from "react";
import { focusOn } from "./focus";
import type { Message } from "./messages";

/** A message to show. Every new object asks again. */
export type GoTo = { messageId: string };

type Options = {
  goTo: GoTo | undefined;
  /** In the order of the page. What is still being sent comes after them. */
  messages: Message[] | undefined;
  earlier: boolean; // whether there are more before them
  history: RefObject<HTMLElement | null>;
  loading: boolean;
  problem: string;
  loadEarlier: () => void;
};

/** Shows a message and puts the focus on it. It loads earlier ones until it finds it. */
export function useGoTo(options: Options) {
  const { goTo, messages, earlier, history, loading, problem } = options;
  const done = useRef<GoTo>(undefined);
  const tried = useRef<GoTo>(undefined);
  useEffect(() => {
    if (!goTo || !messages || loading || done.current === goTo) return;
    // An edit can keep a deleted row on screen outside the saved list.
    const rows = history.current?.querySelectorAll<HTMLElement>(".message");
    const row =
      rows && [...rows].find((one) => one.dataset.messageId === goTo.messageId);
    const failed = problem !== "" && tried.current === goTo;
    if (!row && !failed && earlier) {
      tried.current = goTo;
      options.loadEarlier();
      return;
    }
    done.current = goTo;
    // If it failed, the reason is above the first one.
    const shown = row ?? rows?.[0];
    if (!shown) return;
    focusOn(shown);
    // A channel's name and its summary stay on top, and would cover the middle of a small screen.
    const name = shown.closest(".channel")?.querySelector(":scope > header");
    if (name)
      shown.style.scrollMarginTop = `calc(${name.clientHeight}px + var(--w-gap))`;
    // In a thread, the box to write in covers the lower part, and in a low panel also its middle.
    const below = shown.closest(".thread")?.querySelector(".below");
    if (below) shown.style.scrollMarginBottom = `${below.clientHeight}px`;
    shown.scrollIntoView({ block: row && !name ? "center" : "start" });
  });
}
