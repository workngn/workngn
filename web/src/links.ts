import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import type { Message } from "./messages";
import { createAsking } from "./namedThings";
import { failure, hasTexts, limit } from "./replies";
import { isSameTicket } from "./ticketCards";
import { isTicket, type Ticket } from "./tickets";
import { ticketPath } from "./ticketWords";

/** Where a message is. Its text and its author aren't part of it. */
export type LinkedMessage = components["schemas"]["LinkedMessage"];

/** What an address of this workspace leads to, as far as the address says. */
export type Place =
  | {
      kind: "message";
      id: string;
      channelId: string;
      threadId: string | undefined;
      path: string;
    }
  | { kind: "ticket"; id: string; projectId: string; path: string };

const uuid = "[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}";
const messagePlace = new RegExp(`^c/(${uuid})(?:/t/(${uuid}))?$`);
const ticketPlace = new RegExp(`^p/(${uuid})/(?:board/)?t/(${uuid})$`);
const messageQuery = new RegExp(`^\\?message=(${uuid})$`);

/** The part of a channel's address that says which message to show. */
export const messageParameter = "message";

export const messagePath = (
  channelId: string,
  { id, threadId }: Pick<Message, "id" | "threadId">,
) =>
  `c/${channelId}${threadId ? `/t/${threadId}` : ""}?${messageParameter}=${id}`;

/** The whole address of a place in a workspace, to be pasted anywhere. "base" is such as "/w/123". */
export const addressFor = (base: string, path: string) =>
  `${window.location.origin}${base}/${path}`;

export const ticketAddress = (base: string, projectId: string, id: string) =>
  addressFor(base, ticketPath(projectId, id));

/** Mail can include the end of a sentence in a link. Leave unrelated query values alone. */
export function cleanAddress(path: string) {
  if (!/[.)\]]$/.test(path)) return path;
  if (/^\/(?!\/)[^?#]*$/.test(path)) return path.replace(/[.)\]]+$/, "");
  if (!path.startsWith("/w/")) return path;
  return path.replace(
    /([?&](?:message|status|assignee|priority|label|sort|project|left)=[\w-]+|#[\w-]+)[.)\]]+$/,
    "$1",
  );
}

/** Links from the four local Mac app addresses, and from the address before the server moved, stay in their workspace. */
function workspaceUrl(address: string, origin: string, base: string) {
  const url = URL.parse(address);
  if (!url || url.username || url.password) return undefined;
  const fromMac = /^http:\/\/127\.0\.0\.1:847[0-3]$/.test(url.origin);
  if (url.origin !== origin && !fromMac && url.origin !== previousOrigin())
    return undefined;
  if (url.pathname === base || url.pathname.startsWith(`${base}/`)) return url;
}

export function workspacePath(address: string, origin: string, base: string) {
  const url = workspaceUrl(address, origin, base);
  return url && url.pathname + url.search + url.hash;
}

/** Where the server was before, if whoever runs it has said so in PREVIOUS_PUBLIC_URL. */
export function previousOrigin() {
  if (typeof document === "undefined") return;
  const address = document.querySelector<HTMLMetaElement>(
    'meta[name="previous-public-url"]',
  )?.content;
  return address && URL.parse(address)?.origin;
}

/** Reads an address, if it leads to a message or a ticket of this very workspace. */
export function readPlace(
  address: string,
  origin: string,
  base: string,
): Place | undefined {
  const url = workspaceUrl(address, origin, base);
  if (!url || url.hash) return undefined;
  const inside = url.pathname.slice(base.length + 1);
  const path = url.pathname + url.search;
  const [, projectId, ticketId] = ticketPlace.exec(inside) ?? [];
  if (projectId && ticketId)
    return { kind: "ticket", id: ticketId, projectId, path };
  const [, channelId, threadId] = messagePlace.exec(inside) ?? [];
  if (!channelId) return undefined;
  const id = messageQuery.exec(url.search)?.[1];
  if (id) return { kind: "message", id, channelId, threadId, path };
  // The address of an open thread is the one of its first message.
  return threadId && !url.search
    ? { kind: "message", id: threadId, channelId, threadId, path }
    : undefined;
}

/** Whether the message really is where the address says. */
export const isAt = (
  { id, channelId, threadId }: Omit<LinkedMessage, "deleted">,
  place: { channelId: string; threadId: string | undefined },
) =>
  channelId === place.channelId &&
  (threadId ? threadId === place.threadId : (place.threadId ?? id) === id);

export type Found =
  | { kind: "message"; message: LinkedMessage }
  | { kind: "ticket"; ticket: Ticket };
export type LinkedResult =
  | { ok: true; messages: LinkedMessage[]; tickets: Ticket[] }
  | { ok: false; message: string };
export type Links = ReturnType<typeof createLinks>;

export const keyOf = ({ kind, id }: Pick<Place, "kind" | "id">) =>
  `${kind} ${id}`;

/** Asks which messages and tickets the person can see. Nothing here throws. */
export function createLinked(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  return async (
    messages: string[],
    tickets: string[],
  ): Promise<LinkedResult> => {
    try {
      const { data, error } = await client.POST(
        "/api/v1/workspaces/{workspaceId}/linked",
        {
          params: { path: { workspaceId } },
          body: { messages, tickets },
          ...limit(),
        },
      );
      const [found, seen]: unknown[] = [data?.messages, data?.tickets];
      return Array.isArray(found) &&
        found.every((one) => hasTexts(one, ["id", "channelId"])) &&
        Array.isArray(seen) &&
        seen.every(isTicket)
        ? { ok: true, messages: found, tickets: seen }
        : failure(error);
    } catch {
      return failure();
    }
  };
}

/** Knows what the addresses on the page lead to. */
export function createLinks(ask: ReturnType<typeof createLinked>) {
  const ids = (keys: string[], kind: Place["kind"]) =>
    keys
      .filter((key) => key.startsWith(`${kind} `))
      .map((key) => key.slice(kind.length + 1));
  const asking = createAsking<Found>({
    async ask(keys) {
      const result = await ask(ids(keys, "message"), ids(keys, "ticket"));
      if (!result.ok) return undefined;
      const all: Found[] = [
        ...result.messages.map(
          (message) => ({ kind: "message", message }) as const,
        ),
        ...result.tickets.map(
          (ticket) => ({ kind: "ticket", ticket }) as const,
        ),
      ];
      return new Map(
        all.map((one) => [
          keyOf({
            kind: one.kind,
            id: one.kind === "ticket" ? one.ticket.id : one.message.id,
          }),
          one,
        ]),
      );
    },
    isSame: (a, b) =>
      a.kind === "ticket"
        ? b.kind === "ticket" && isSameTicket(a.ticket, b.ticket)
        : b.kind === "message" && a.message.deleted === b.message.deleted,
  });
  return {
    ...asking,
    reloadTickets: () => asking.again((key) => key.startsWith("ticket ")),
    reloadMessage: (id: string) =>
      asking.again((key) => key === keyOf({ kind: "message", id })),
    /** Asks for one message, for whoever opens its address. */
    async find(id: string) {
      const result = await ask([id], []);
      return result.ok
        ? { ok: true as const, message: result.messages[0] }
        : result;
    },
  };
}
