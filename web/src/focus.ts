/** Moves focus to something that people can't reach with Tab. It forgets that afterwards. */
export function focusOn(element: HTMLElement | null | undefined) {
  if (!element) return;
  if (!element.hasAttribute("tabindex")) {
    element.tabIndex = -1;
    const forget = () => element.removeAttribute("tabindex");
    element.addEventListener("blur", forget, { once: true });
  }
  element.focus({ preventScroll: true });
}

/** A ref releases the button before React draws its replacement. */
export function onFocusLost(
  button: HTMLButtonElement | null,
  move: () => void,
) {
  if (!button) return;
  return () => {
    const page = button.ownerDocument;
    if (page.activeElement !== button) return;
    queueMicrotask(() => {
      if (!button.isConnected && page.activeElement === page.body) move();
    });
  };
}
