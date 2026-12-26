import { type RefObject, useCallback, useEffect, useRef } from "react";
import { Link, useLocation, useMatch, useNavigate } from "react-router";
import type { RowLinkProps } from "./design";
import { focusOn } from "./focus";

const inPanel = /\/board\/t\/[^/]+$/;

/** How to go to the ticket of a card. Another card takes the place of the one that is open. */
function useWay() {
  const { pathname, state } = useLocation();
  const replace = inPanel.test(pathname);
  return {
    replace,
    state: { fromBoard: !replace || state?.fromBoard === true },
  };
}

/**
 * The title of a card. It opens the ticket beside the board. A drag that starts here moves the whole
 * card. Otherwise the browser would drag the link, which goes away while the card moves.
 */
export function CardLink({ href, ...rest }: RowLinkProps) {
  return <Link to={href} draggable={false} {...useWay()} {...rest} />;
}

/**
 * The open ticket is part of the address, so it can be shared. Closing it goes back if it was
 * opened from the board. So the back button of a phone closes it too, and isn't in the way later.
 */
export function useOpenCard(
  board: string,
  heading: RefObject<HTMLHeadingElement | null>,
) {
  const id = useMatch(`${board}/t/:ticketId`)?.params.ticketId;
  const { key, search, state } = useLocation();
  const way = useWay();
  const { fromBoard } = way.state;
  const navigate = useNavigate();
  const closing = useRef(false); // going back takes a moment, and a second click can come first
  // biome-ignore lint/correctness/useExhaustiveDependencies: every new address starts afresh
  useEffect(() => {
    closing.current = false;
  }, [key]);
  const close = useCallback(() => {
    if (closing.current) return;
    closing.current = true;
    if (fromBoard) navigate(-1);
    else navigate(board + search, { replace: true });
  }, [fromBoard, navigate, board, search]);

  // However it closes, focus returns to the card, unless the person is already elsewhere.
  const last = useRef<string>(undefined);
  const panelBody = useCallback(
    (body: HTMLDivElement | null) => {
      if (!body) return;
      const panel = body.closest(".board-ticket");
      return () => {
        last.current = panel?.contains(document.activeElement) ? id : undefined;
      };
    },
    [id],
  );
  useEffect(() => {
    if (last.current && !id && document.activeElement === document.body) {
      const card = cardOf(last.current);
      if (card?.checkVisibility()) card.focus();
      else focusOn(heading.current);
    }
    last.current = undefined;
  }, [id, heading]);

  return {
    id,
    panelBody,
    // Another filter is another address, but nobody opened anything then. See useFilter.
    opened: (state?.opened as string | undefined) ?? key,
    close,
    addressOf: (ticketId: string) => `${board}/t/${ticketId}${search}`,
    show: (ticketId: string) =>
      navigate(`${board}/t/${ticketId}${search}`, way),
  };
}

/** The card of a ticket, if the board shows it. */
export const cardOf = (id: string) =>
  document.querySelector<HTMLElement>(`[data-ticket="${CSS.escape(id)}"]`);
