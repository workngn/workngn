import type { AIDraft, ChosenService, DraftAnswer } from "./ai";
import type { KeptTickets } from "./keptTickets";
import type { News } from "./live";
import type { Message } from "./messages";
import { changeFrom, nothingYet, type Since } from "./sinceAsked";
import type { Choices, ThreadPlace } from "./tickets";

/** A ticket that isn't created yet. Trying again with the same ID never creates a second one. */
export type Unfinished = Choices & {
  id: string;
  title: string;
  projectId: string;
  /** Whether the person typed the title. Then a draft doesn't replace it. */
  ownTitle?: boolean;
  /** Only after an AI wrote a draft. The person may have changed all of it since. */
  drafted?: Pick<AIDraft, "description" | "priority" | "labelIds"> & {
    from: Pick<AIDraft, "service" | "model" | "messages" | "sentMessages">;
  };
};
/** Labels belong to one project, even when the project changes just before asking for a draft. */
export function inProject(ticket: Unfinished, projectId: string): Unfinished {
  if (ticket.projectId === projectId) return ticket;
  const { drafted } = ticket;
  return drafted
    ? { ...ticket, projectId, drafted: { ...drafted, labelIds: [] } }
    : { ...ticket, projectId, labelIds: [] };
}

/** What one thread shows. Without a field, there is nothing to say about it. */
export type DraftView = {
  waiting?: { service: string; messages: string };
  problem?: string;
  /** A draft arrived, and nobody has seen it yet. */
  arrived?: boolean;
};
export type ThreadDrafts = ReturnType<typeof createThreadDrafts>;

type Ask = (
  channelId: string,
  threadId: string,
  projectId: string,
  service: ChosenService,
) => Promise<DraftAnswer>;

/** What the AI read for a draft, and what happened to the thread since. */
type Read = {
  channelId: string;
  edits: Map<string, string | undefined>;
  since: Since;
  messageIds?: string[]; // only once the draft is there
  outdated?: boolean; // it changed while the AI read it
};

const nothing: DraftView = {};

const changedWords =
  "The thread has changed since this draft. Check it before you create the ticket.";
const missedWords =
  "This page was offline, so the thread may have changed since this draft. Check it before you create the ticket.";
const reloadedWords =
  "This page was loaded again, so the thread may have changed since this draft. Check it before you create the ticket.";

/**
 * Keeps the tickets that somebody started from threads.
 * They stay while the person looks elsewhere. A draft costs money, so it isn't lost either if the
 * thread is closed while the AI writes.
 */
export function createThreadDrafts(ask: Ask, kept?: KeptTickets) {
  const tickets = kept?.threads ?? new Map<string, Unfinished>(); // by the ID of the first message, like the views
  const views = new Map<string, DraftView>();
  const reads = new Map<string, Read>();
  const listeners = new Set<() => void>();
  let agreed: string | undefined;

  function keep(threadId: string, ticket: Unfinished) {
    tickets.set(threadId, ticket);
    kept?.save();
  }

  function show(threadId: string, view: DraftView) {
    views.set(threadId, view);
    for (const listener of listeners) listener();
  }

  return {
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    of: (threadId: string) => views.get(threadId) ?? nothing,
    ticket: (threadId: string) => tickets.get(threadId),
    keep,
    /** Says that a draft may no longer fit its thread. The draft stays, because the person may have changed it. */
    warning(threadId: string): string | undefined {
      const read = reads.get(threadId);
      if (!read?.messageIds)
        return tickets.get(threadId)?.drafted ? reloadedWords : undefined;
      const { deleted, edited, sent, missed } = read.since;
      const isIn = (id: string) => read.messageIds?.includes(id);
      const changed =
        read.outdated ||
        deleted.some(isIn) ||
        edited.some(isIn) ||
        sent.some((id) => !isIn(id));
      if (changed) return changedWords;
      return missed ? missedWords : undefined;
    },
    /** Takes in what the live connection says, also about threads that aren't open. */
    apply(news: News) {
      for (const [threadId, read] of reads) {
        if (news.kind === "reload") read.since.missed = true;
        else if ("channelId" in news && news.channelId === read.channelId) {
          const change = changeFrom(news, threadId, read);
          if (change) read.since[change[0]].push(change[1]);
        }
      }
      for (const listener of listeners) listener();
    },
    /** The ticket is created, or nobody wants it. */
    forget(threadId: string) {
      tickets.delete(threadId);
      kept?.save();
      reads.delete(threadId);
      show(threadId, nothing);
    },
    /** The person has seen the draft, or what went wrong. */
    seen: (threadId: string) => show(threadId, nothing),

    /** Whether the person said yes to this service, for drafts. A yes to another one doesn't count. */
    mayAsk: (service: ChosenService) => agreed === nameOf(service),

    /** Sends a thread to the service. The person has agreed to that. */
    async ask(
      { channelId, messageId }: ThreadPlace,
      start: Unfinished,
      service: ChosenService,
      messages: string, // how many, in words
      loaded: Message[], // those that the page has
    ) {
      agreed = nameOf(service);
      if (views.get(messageId)?.waiting) return;
      keep(messageId, start);
      const read: Read = {
        channelId,
        edits: new Map(loaded.map(({ id, editedAt }) => [id, editedAt])),
        since: nothingYet(),
      };
      reads.set(messageId, read);
      show(messageId, { waiting: { service: service.service, messages } });
      const answer = await ask(channelId, messageId, start.projectId, service);
      // The workspace may have reopened and the person changed or discarded the form.
      if (tickets.get(messageId) !== start) return show(messageId, nothing);
      if (!answer.ok) return show(messageId, { problem: answer.message });
      const { messageIds, outdated, ...draft } = answer.draft;
      read.messageIds = messageIds;
      read.outdated = outdated;
      const { title, description, priority, labelIds, ...from } = draft;
      // What the person chose before stays. The AI only fills in the rest.
      const { priority: ownPriority, labelIds: ownLabels, ...own } = start;
      keep(messageId, {
        ...own,
        title: start.ownTitle ? start.title : title,
        drafted: {
          description,
          priority:
            ownPriority && ownPriority !== "none" ? ownPriority : priority,
          labelIds: ownLabels?.length ? ownLabels : labelIds,
          from,
        },
      });
      show(messageId, { arrived: true });
    },
  };
}

/** Two of them are the same if a yes to one is a yes to the other. The model doesn't count. */
export const nameOf = ({ serviceId, service }: ChosenService) =>
  `${serviceId} ${service}`;
