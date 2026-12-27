import { useLayoutEffect, useRef, useState } from "react";
import { useLocation } from "react-router";

type Place = {
  /** The oldest line of the history that was there, or 0 if the history was closed. */
  oldest: number;
  /** A link of the page, and how far down it stood. */
  link?: { href: string; nth: number; top: number; pressed: boolean };
};

// Only for recent visits in this tab. What stands on the page always comes from the server.
const visits = new Map<string, Place>();

const linksTo = (body: Element, href: string) =>
  [...body.querySelectorAll("a")].filter((one) => one.href === href);

/**
 * Whoever follows a link on a ticket's page and comes back finds the page as it was: the history open as
 * far as before, and the same link under the same finger. The browser can't do that by itself, because the
 * parts of the page arrive one after the other.
 */
export function useTicketPlace(id: string) {
  const visit = `${useLocation().key}/${id}`;
  const [back] = useState(() => visits.get(visit));
  const history = useRef<HTMLDetailsElement>(null);

  useLayoutEffect(() => {
    const section = history.current;
    const ticket = section?.closest(".ticket");
    const body = ticket?.querySelector(".projects");
    if (!section || !ticket || !body) return;
    const leave = (event: Event) => {
      const target =
        event.target instanceof Element && event.target.closest("a");
      if (!target) return;
      // The thread scrolls by itself. Then the first link in view says where the page stood.
      const pressed = body.contains(target);
      const link = pressed
        ? target
        : [...body.querySelectorAll("a")].find(
            (one) => one.getBoundingClientRect().top >= 0,
          );
      const loaded = section.querySelector<HTMLElement>("[data-oldest]");
      visits.delete(visit); // so that it counts as the newest
      visits.set(visit, {
        oldest: section.open ? Number(loaded?.dataset.oldest) || Infinity : 0,
        link: link && {
          href: link.href,
          nth: linksTo(body, link.href).indexOf(link),
          top: link.getBoundingClientRect().top,
          pressed,
        },
      });
      if (visits.size > 20) visits.delete(visits.keys().next().value ?? "");
    };
    ticket.addEventListener("click", leave, true);
    return () => ticket.removeEventListener("click", leave, true);
  }, [visit]);

  // Until the person does something, the link stays in its place while the rest arrives above it.
  useLayoutEffect(() => {
    const body = history.current
      ?.closest(".ticket")
      ?.querySelector(".projects");
    const from = back?.link;
    if (!body || !from) return;
    let found: HTMLElement | undefined;
    const watch = new ResizeObserver(() => {
      const link = linksTo(body, from.href)[from.nth];
      if (!link) return;
      if (link !== found && from.pressed) link.focus({ preventScroll: true });
      found = link;
      const box = body.closest(".w-panel-body") ?? window;
      box.scrollBy(0, link.getBoundingClientRect().top - from.top);
    });
    const acts = ["wheel", "touchstart", "pointerdown", "keydown"];
    const stop = () => {
      watch.disconnect();
      for (const act of acts) window.removeEventListener(act, stop, true);
    };
    for (const act of acts) window.addEventListener(act, stop, true);
    watch.observe(body);
    return stop;
  }, [back]);
  return { history, oldest: back?.oldest ?? 0 };
}
