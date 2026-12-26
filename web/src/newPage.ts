import { useEffect } from "react";
import { focusOn } from "./focus";

let shown: string | undefined; // what the last visit showed. Nothing yet on a fresh load

/**
 * Puts the keyboard and screen readers at the title when one kind of page takes the place of another,
 * such as after signing in or out. A fresh load stays as the browser has it.
 */
export function useNewPage(page: string) {
  useEffect(() => {
    const before = shown;
    shown = page;
    if (before === undefined || before === page) return;
    let waits = true;
    const stop = focusOnTitle(() => {
      waits = false;
    });
    return () => {
      stop?.();
      // After signing in, the page can start again before its title is there. Then it's still new. Once the
      // title was reached, it isn't: otherwise the page after this one looks like the one before.
      if (waits && shown === page) shown = before;
    };
  }, [page]);
}

/** Filters and tabs can change the query or fragment without leaving the page. */
export function opensPage(link: { pathname: string } | null, from: string) {
  return link !== null && link.pathname !== from;
}

/** Goes to the title at once, or to the page itself if it has none yet. */
export function skipToPage() {
  focusOn(titleOf() ?? document.querySelector<HTMLElement>("main"));
}

/**
 * Goes to the title of the page that just opened. It can come later, or be out of reach while the menu
 * on a phone closes. Whoever is elsewhere by then stays there. Answers with what ends the waiting.
 * onDone runs when there is nothing left to wait for.
 */
export function focusOnTitle(onDone?: () => void) {
  if (document.activeElement?.closest("main, dialog")) return onDone?.(); // the page chose a better place
  const start = document.activeElement;
  const look = () => {
    if (document.activeElement !== start) return end();
    const title = titleOf();
    if (!title) return;
    focusOn(title);
    if (document.activeElement === title) end();
  };
  const watch = new MutationObserver(look);
  const end = () => {
    watch.disconnect();
    onDone?.();
  };
  watch.observe(document.body, {
    subtree: true,
    childList: true,
    attributeFilter: ["inert"],
  });
  look();
  return () => watch.disconnect();
}

const titleOf = () => document.querySelector<HTMLElement>("main h1");
