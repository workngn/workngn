import type { AgentUseKind } from "./design";
import type { Lookup } from "./tickets";
import { ticketPath } from "./ticketWords";

/** Whether the agent asked to write something, not only to read. */
export const isWriting = ({ kind }: Lookup) =>
  kind === "comment" || kind === "create-ticket" || kind === "suggest-change";

/** Such as "Claude used the workspace, 12 requests, 1 refused". */
export function lookupsName(agent: string, all: Lookup[]): string {
  const refused = all.filter((one) => !one.done && !one.failed).length;
  const failed = all.filter((one) => one.failed).length;
  const count = all.length === 1 ? "1 request" : `${all.length} requests`;
  const parts = [`${agent} used the workspace`, count];
  if (refused) parts.push(`${refused} refused`);
  if (failed) parts.push(`${failed} failed`);
  for (const { kind, limitReached } of all) {
    if (!limitReached) continue;
    const name =
      kind === "comment"
        ? "comment"
        : kind === "create-ticket"
          ? "new ticket"
          : kind === "suggest-change"
            ? "suggestion"
            : "lookup";
    parts.push(`${name} limit reached`);
  }
  return parts.join(", ");
}

type Line = {
  kind: AgentUseKind;
  what: string;
  result?: string;
  link?: { to: string; about: string }; // only to what this person can see
};

/** How to say one request. "base" is the workspace's address. */
export function lookupLine(one: Lookup, base: string): Line {
  const search =
    one.kind === "search-messages"
      ? `messages for “${one.about}”`
      : `tickets for “${one.about}”`;
  if (!one.done) {
    const wanted = {
      "search-messages": `a search in ${search}`,
      "search-tickets": `a search in ${search}`,
      "read-thread": "a thread", // people can do nothing with its ID
      "read-ticket": `the ticket “${one.about}”`,
      comment: "a comment",
      "create-ticket": `a new ticket “${one.about}”`,
      "suggest-change": `a change to “${one.about}”`,
    };
    return {
      kind: one.failed ? "asked" : "refused",
      what: wanted[one.kind],
      result: one.failed ? "failed" : "not available",
    };
  }
  if (one.kind === "read-thread") {
    const { thread } = one;
    if (!thread) return { kind: "read", what: "a thread" };
    const what = `a thread in #${thread.channelName}`;
    const to = `${base}/c/${thread.channelId}/t/${thread.messageId}`;
    return { kind: "read", what, link: { to, about: what } };
  }
  if (one.kind === "comment") {
    const { thread, ticket } = one;
    const what = ticket ? `on ${ticket.name}` : "on its ticket";
    if (!thread) return { kind: "commented", what };
    const to = `${base}/c/${thread.channelId}/t/${thread.messageId}`;
    return { kind: "commented", what, link: { to, about: `comment ${what}` } };
  }
  if (one.kind === "create-ticket") {
    const { ticket } = one;
    if (!ticket) return { kind: "created", what: "a ticket" };
    const to = `${base}/${ticketPath(ticket.projectId, ticket.id)}`;
    const what = `${ticket.name} ${one.about}`;
    return { kind: "created", what, link: { to, about: ticket.name } };
  }
  if (one.kind === "suggest-change") {
    const { ticket } = one;
    if (!ticket) return { kind: "suggested", what: "a change to a ticket" };
    const to = `${base}/${ticketPath(ticket.projectId, ticket.id)}`;
    const what = `a change to ${ticket.name}`;
    return { kind: "suggested", what, link: { to, about: ticket.name } };
  }
  if (one.kind === "read-ticket") {
    const { ticket } = one;
    if (!ticket) return { kind: "read", what: "a ticket" };
    const to = `${base}/${ticketPath(ticket.projectId, ticket.id)}`;
    return {
      kind: "read",
      what: ticket.name,
      link: { to, about: ticket.name },
    };
  }
  return {
    kind: "searched",
    what: search,
    result: one.found ? `${one.found} found` : "nothing found",
  };
}
