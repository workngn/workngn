import { useEffect, useRef } from "react";

/**
 * What lies over the page and closes with Back: the menu of a phone and the windows. While anything
 * is open, the history has one step more, with the same address. Back then takes this step away
 * instead of the page.
 */
const open = new Set<() => void>();
let goingBack = false; // because the last one closed, and not because the person pressed Back

const onStep = () => window.history.state?.overPage === true;

function addStep() {
  // Keep the router's address and visit key, so that the page stays as it is.
  const { history } = window;
  history.pushState({ ...history.state, overPage: true }, "");
}

/** Call this once, before the router starts. */
export function watchBack() {
  const { history } = window;
  // Reloading closes everything. Remove its step too.
  if (onStep()) history.back();

  // Whoever chooses a place in the menu leaves the page below it. The new page takes the place of
  // the step. Otherwise Back would need two presses.
  const push = history.pushState.bind(history);
  const replace = history.replaceState.bind(history);
  history.pushState = (state, title, url) =>
    (onStep() ? replace : push)(state, title, url);
  // A page can change its address while the menu is open. The step stays, until the menu closes.
  history.replaceState = (state, title, url) =>
    replace(
      onStep() && state ? { ...state, overPage: true } : state,
      title,
      url,
    );

  window.addEventListener("popstate", () => {
    // Forward can land on the step of a window or picture that is already closed.
    // Its contents aren't saved, so Back should still lead to the previous page.
    if (onStep() || history.state?.largePicture) {
      history.back();
      return;
    }
    if (goingBack) {
      goingBack = false;
      if (open.size > 0) addStep(); // opened again meanwhile
      return;
    }
    // Keep one step for the menu underneath, just as after Escape.
    const close = [...open].at(-1);
    if (!close) return;
    open.delete(close);
    if (open.size) addStep();
    close();
  });
}

/** Lets Back close this instead of leaving the page. */
export function useCloseWithBack(isOpen: boolean, close: () => void) {
  const latest = useRef(close);
  useEffect(() => {
    latest.current = close;
  });
  useEffect(() => {
    if (!isOpen) return;
    const closeThis = () => latest.current();
    open.add(closeThis);
    if (!onStep()) addStep();
    return () => {
      open.delete(closeThis);
      // Not at once: another one can open in its place, or a chosen page can still take the step.
      setTimeout(() => {
        if (open.size > 0 || goingBack || !onStep()) return;
        goingBack = true;
        window.history.back();
      });
    };
  }, [isOpen]);
}
