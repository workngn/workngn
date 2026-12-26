import { type RefObject, useCallback, useEffect, useRef } from "react";
import { useLocation, useMatch, useNavigate } from "react-router";
import type { RowLinkProps } from "./design";
import { focusOn } from "./focus";
import { type Owner, remembered } from "./remembered";
import type { TicketOrder } from "./ticketOrder";

/**
 * The title of a card. It opens the ticket beside the board. A drag that starts here moves the whole
 * card. Otherwise the browser would drag the link, which goes away while the card moves.
 */
export function CardLink({ href, ...rest }: RowLinkProps) {
  return <a href={href} draggable={false} {...rest} />;
}

/**
 * The open ticket is part of the address, so it can be shared. Closing it goes back if it was
 * opened from the board. So the back button of a phone closes it too, and isn't in the way later.
 */
export function useOpenCard(
  board: string,
  { accountId, workspaceId }: Owner,
  heading: RefObject<HTMLHeadingElement | null>,
) {
  const id = useMatch(`${board}/t/:ticketId`)?.params.ticketId;
  const { key, search, state } = useLocation();
  const fromBoard = !id || state?.fromBoard === true;
  const ticketList = state?.ticketList;
  const restore =
    useRef<(id: string, order?: TicketOrder) => boolean>(undefined);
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
  const last = useRef<{ id: string; key?: string }>(undefined);
  const panelBody = useCallback(
    (body: HTMLDivElement | null) => {
      if (!body) return;
      body.scrollTop = 0;
      const panel = body.closest(".board-ticket");
      return () => {
        last.current =
          id &&
          (panel?.contains(document.activeElement) ||
            document.activeElement === document.body)
            ? { id, key: ticketList }
            : undefined;
      };
    },
    [id, ticketList],
  );
  useEffect(() => {
    if (last.current && !id && document.activeElement === document.body) {
      const order = remembered.page(
        { accountId, workspaceId },
        last.current.key,
      ) as TicketOrder | null;
      if (!restore.current?.(last.current.id, order ?? undefined))
        focusOn(heading.current);
    }
    last.current = undefined;
  }, [id, heading, accountId, workspaceId]);

  return {
    id,
    panelBody,
    restore,
    // Another filter is another address, but nobody opened anything then. See useFilter.
    opened: (state?.opened as string | undefined) ?? key,
    close,
    addressOf: (ticketId: string) => `${board}/t/${ticketId}${search}`,
    show: (order: TicketOrder) =>
      navigate(`${board}/t/${order.row}${search}`, {
        replace: !!id,
        state: {
          fromBoard,
          ticketList: remembered.savePage({ accountId, workspaceId }, order),
        },
      }),
  };
}

/** The card of a ticket, if the board shows it. */
export const cardOf = (id: string) =>
  document.querySelector<HTMLElement>(`[data-ticket="${CSS.escape(id)}"]`);
