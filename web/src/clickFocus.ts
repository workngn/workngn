const pressable = "input:is([type=checkbox], [type=radio])";

function controlOf(target: EventTarget | null) {
  if (!(target instanceof Element)) return null;
  const control = target.closest<HTMLElement>(
    `button, a[href], summary, ${pressable}, label`,
  );
  if (!(control instanceof HTMLLabelElement)) return control;
  return control.control?.matches(pressable) ? control.control : null;
}

/**
 * Safari and the Mac app don't move the keyboard to a button, link or box that somebody clicks. Escape would
 * then go to the page and not to the list that the click opened, and what gives the keyboard back wouldn't
 * know where to. So it's done here, before anything answers the click. Other browsers have done it by then.
 */
export function focusOnClick() {
  let pressed: HTMLElement | null = null;
  // React listens further in, so a part that keeps the keyboard where it is has already said so.
  document.addEventListener("mousedown", (event) => {
    pressed = event.defaultPrevented ? null : controlOf(event.target);
  });
  document.addEventListener(
    "click",
    (event) => {
      const control = pressed;
      pressed = null;
      if (!control || control !== controlOf(event.target)) return;
      const now = document.activeElement;
      // On an iPhone, a tap on a button leaves the keyboard open for the text that somebody writes.
      if (control.contains(now) || now?.matches("textarea, input, select"))
        return;
      control.focus({ preventScroll: true });
    },
    true,
  );
}
