import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { failure, limit } from "./replies";
import { createSearch, readSearch, type TicketsView } from "./search";
import { isTicket, type Ticket } from "./tickets";

/** What another ticket is to this one. */
export type LinkKind = components["schemas"]["TicketLinkKind"];
export type TicketLink = components["schemas"]["TicketLink"];
/** "unseenBlocks" says that a ticket blocks this one that the person can't see. */
export type LinksResult =
  | { ok: true; links: TicketLink[]; unseenBlocks: boolean }
  | { ok: false; message: string };
export type TicketLinks = ReturnType<typeof createTicketLinks>;

const links =
  "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/links" as const;

/** Everything the page can ask about the links of a ticket. Nothing here throws. */
export function createTicketLinks(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const search = createSearch(
    baseUrl,
    workspaceId,
    accountId,
    onSignedOut,
    fetchFn,
  );
  return {
    list: (ticketId: string) =>
      linksFrom(
        client.GET(links, {
          params: { path: { workspaceId, ticketId } },
          ...limit(),
        }),
      ),
    add: (ticketId: string, kind: LinkKind, otherId: string) =>
      linksFrom(
        client.POST(links, {
          params: { path: { workspaceId, ticketId } },
          body: { kind, ticketId: otherId },
          ...limit(),
        }),
      ),
    remove: (ticketId: string, kind: LinkKind, otherId: string) =>
      linksFrom(
        client.DELETE(`${links}/{kind}/{otherId}`, {
          params: { path: { workspaceId, ticketId, kind, otherId } },
          ...limit(),
        }),
      ),
    /** Finds tickets by their number or by words, as the search page does. */
    find: (words: string): Promise<TicketsView> =>
      search.findTickets(readSearch({ words })),
  };
}

/** The tickets among those found that can get this link. The server knows a few more reasons to refuse. */
export const linkable = (
  ticket: Ticket,
  kind: LinkKind,
  links: TicketLink[],
  found: Ticket[],
) =>
  found.filter(
    (one) =>
      one.id !== ticket.id &&
      !links.some((link) => link.kind === kind && link.ticket.id === one.id) &&
      (one.projectId === ticket.projectId ||
        (kind !== "parent" && kind !== "sub_ticket")),
  );

async function linksFrom(
  request: Promise<{ data?: unknown; error?: unknown }>,
): Promise<LinksResult> {
  try {
    const { data, error } = await request;
    const { links, unseenBlocks } = (data ?? {}) as Record<string, unknown>;
    return Array.isArray(links) &&
      links.every(isLink) &&
      typeof unseenBlocks === "boolean"
      ? { ok: true, links, unseenBlocks }
      : failure(error);
  } catch {
    return failure();
  }
}

function isLink(value: unknown): value is TicketLink {
  const link = value as Partial<TicketLink> | null;
  return typeof link?.kind === "string" && isTicket(link.ticket);
}
