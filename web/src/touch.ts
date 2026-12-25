/**
 * Notes on the page whether somebody uses it with a finger, as "data-touch". A finger can't
 * hover, so a message then has a button that opens its other buttons. A computer can have a mouse
 * and a touch screen, so there it follows whichever was used last. A narrow window has no room for
 * all those buttons beside a name, so it counts as one with a finger.
 */
export function watchTouch() {
  const page = document.documentElement;
  const hovers = window.matchMedia("(hover: hover)");
  const narrow = window.matchMedia("(max-width: 30rem)");
  const note = (touch: boolean) => page.toggleAttribute("data-touch", touch);
  const look = ({ pointerType }: PointerEvent) => {
    if (pointerType === "touch") note(true);
    else if (pointerType === "mouse" && hovers.matches) note(narrow.matches);
  };
  const start = () => note(narrow.matches || !hovers.matches);
  start();
  for (const one of [hovers, narrow]) one.addEventListener("change", start);
  for (const kind of ["pointerdown", "pointermove"] as const)
    window.addEventListener(kind, look, { capture: true, passive: true });
}
