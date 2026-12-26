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

/** A ref releases the element before React draws its replacement. */
export function onFocusLost(element: HTMLElement | null, move: () => void) {
  if (!element) return;
  return () => {
    const page = element.ownerDocument;
    if (page.activeElement !== element && !element.contains(page.activeElement))
      return;
    queueMicrotask(() => {
      if (!element.isConnected && page.activeElement === page.body) move();
    });
  };
}

/** Continue below the row that goes away, or above it at the end. */
export function neighborOf<T>(rows: T[], row: T) {
  const place = rows.indexOf(row);
  if (place < 0) return;
  return rows[place + 1] ?? rows[place - 1];
}

export function messageNeighbor(row: HTMLElement) {
  const history = row.closest(".history");
  const list = row.closest<HTMLElement>(".messages");
  const rows = (history ?? list)?.querySelectorAll<HTMLElement>(".message");
  return (
    neighborOf([...(rows ?? [])], row) ??
    history?.parentElement?.querySelector<HTMLTextAreaElement>(
      ":scope > .below .write textarea",
    ) ??
    list ??
    undefined
  );
}

/** A refresh can remove a row without a live deletion event. */
export function followMessage(row: HTMLElement) {
  return () => {
    const page = row.ownerDocument;
    if (!row.contains(page.activeElement)) return;
    const next = messageNeighbor(row);
    queueMicrotask(() => {
      if (
        !row.isConnected &&
        next?.isConnected &&
        page.activeElement === page.body
      )
        focusOn(next);
    });
  };
}

/** For the row of a message on its way. Once it's sent, another row stands in its place, and the
 * keyboard goes on at the same link there. */
export function followSent(row: HTMLElement | null) {
  if (!row) return;
  const { messageId } = row.dataset;
  const list = row.closest(".messages");
  return () => {
    const page = row.ownerDocument;
    const link = page.activeElement;
    if (!link?.matches("a[href]") || !row.contains(link)) return;
    const address = link.getAttribute("href");
    const same = (place: Element) =>
      [...place.querySelectorAll<HTMLElement>("a[href]")].filter(
        (one) => one.getAttribute("href") === address,
      );
    const number = same(row).indexOf(link as HTMLElement);
    queueMicrotask(() => {
      if (row.isConnected || page.activeElement !== page.body) return;
      const sent = [...(list?.children ?? [])].find(
        (one) =>
          one instanceof HTMLElement && one.dataset.messageId === messageId,
      );
      if (!(sent instanceof HTMLElement)) return;
      const next = same(sent)[number];
      if (next) next.focus({ preventScroll: true });
      else focusOn(sent);
    });
  };
}

/** Share this ref between controls that replace each other. React detaches the old
 * refs before removing the controls, while we can still tell which had focus. */
export function followFocus() {
  let lost = false;
  return (control: HTMLElement | null) => {
    if (!control) return;
    const page = control.ownerDocument;
    if (lost && page.activeElement === page.body) control.focus();
    lost = false;
    return () => {
      if (page.activeElement === control) lost = true;
    };
  };
}
