import type { AISummary, ChosenService, SummaryAnswer } from "./ai";
import type { Fresh } from "./ChannelMessages";
import type { News } from "./live";
import type { Message, Thread } from "./messages";
import { changeFrom, nothingYet, type Since } from "./sinceAsked";
import { nameOf } from "./threadDrafts";

/** What somebody wants a summary of: a thread, or what is new in a channel. */
export type Asked = {
  id: string; // of the thread's first message, or of the channel
  channelId: string;
  /** For a channel: the number of the last message that isn't new. */
  after?: number;
  messages: Message[]; // those that the page has
  count: string; // how many the service gets, in words
};
/** What one of them shows. Without a field, there is nothing to say about it. */
export type SummaryView = {
  summary?: AISummary;
  /** Whether the thread changed after it was read. */
  outdated?: boolean;
  hidden?: boolean;
  waiting?: { service: string; messages: string };
  problem?: string;
};
export type Summaries = ReturnType<typeof createSummaries>;

type Ask = (what: Asked, service: ChosenService) => Promise<SummaryAnswer>;
type Entry = {
  channelId: string;
  inChannel: boolean; // about the channel itself, and not a thread
  view: SummaryView;
  edits: Map<string, string | undefined>; // when each message was last edited, as far as we know
  since: Since; // for the summary that is there
  asked?: Since; // for the one that is on its way
};

const nothing: SummaryView = {};

const deletedWords =
  "Someone deleted a message that this summary was made from, so the summary is gone too.";
const missedWords =
  "This page was offline for too long to know whether a message was deleted, so the summary is gone.";

/**
 * Keeps the summaries that this person asked for, in this page's memory and nowhere else. They
 * stay while the person looks elsewhere, until the page is loaded again. Any point may come from
 * a message that is deleted later, so then the whole summary goes.
 */
export function createSummaries(ask: Ask) {
  const entries = new Map<string, Entry>(); // for each thread or channel
  const listeners = new Set<() => void>();
  let agreed: string | undefined;

  function show(entry: Entry, view: SummaryView) {
    entry.view = view;
    for (const listener of listeners) listener();
  }
  /** Shows a summary, unless a message in it is gone by now. */
  function check(entry: Entry, view: SummaryView) {
    const { summary, outdated, hidden, problem, ...rest } = view;
    if (!summary) return view;
    const { deleted, sent, edited, missed } = entry.since;
    if (missed) return { ...rest, problem: missedWords };
    const isIn = (id: string) => summary.messageIds.includes(id);
    if (deleted.some(isIn)) return { ...rest, problem: deletedWords };
    const changed = edited.some(isIn) || sent.some((id) => !isIn(id));
    return { ...view, outdated: outdated || summary.outdated || changed };
  }

  return {
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    of: (id: string) => entries.get(id)?.view ?? nothing,
    /** Whether the person said yes to this service. A yes to another one doesn't count. */
    mayAsk: (service: ChosenService) => agreed === nameOf(service),

    /** Sends the messages to the service. The person has agreed to that. */
    async ask(what: Asked, service: ChosenService) {
      agreed = nameOf(service);
      const { id, channelId } = what;
      const entry: Entry = entries.get(id) ?? {
        channelId,
        inChannel: what.after !== undefined,
        view: nothing,
        edits: new Map(),
        since: nothingYet(),
      };
      if (entry.asked) return;
      entries.set(id, entry);
      for (const message of what.messages)
        entry.edits.set(message.id, message.editedAt);
      entry.asked = nothingYet();
      const { problem: _, ...before } = entry.view;
      show(entry, {
        ...before,
        waiting: { service: service.service, messages: what.count },
      });
      const answer = await ask(what, service);
      const { waiting: __, ...rest } = entry.view;
      const since = entry.asked;
      delete entry.asked;
      if (!answer.ok) {
        show(entry, { ...rest, problem: answer.message });
        return;
      }
      entry.since = since;
      show(entry, check(entry, { summary: answer.summary }));
    },

    /** Hides a summary, or shows it again. It was paid, so it stays. */
    hide(id: string, hidden: boolean) {
      const entry = entries.get(id);
      if (entry) show(entry, { ...entry.view, hidden });
    },
    closeProblem(id: string) {
      const entry = entries.get(id);
      if (!entry) return;
      const { problem: _, ...rest } = entry.view;
      show(entry, rest);
    },

    /** Takes in what the live connection says, also about places that aren't open. */
    apply(news: News) {
      for (const [placeId, entry] of entries) {
        if (news.kind === "reload") {
          entry.since.missed = true;
          if (entry.asked) entry.asked.missed = true;
          if (entry.view.summary) show(entry, check(entry, entry.view));
          continue;
        }
        if (!("channelId" in news) || news.channelId !== entry.channelId)
          continue;
        const change = changeFrom(news, placeId, entry);
        if (!change) continue;
        const [kind, id] = change;
        entry.since[kind].push(id);
        entry.asked?.[kind].push(id);
        if (entry.view.summary) show(entry, check(entry, entry.view));
      }
    },
  };
}

const isSent = (message: Message) => !message.deleted && !message.notice;

/** Whether there is anything to summarize. */
export const hasReplies = ({ messages, earlier }: Thread) =>
  earlier || messages.some(isSent);

/**
 * How many messages the service gets, in words. The page may not have all of them, and of a very
 * long thread the server leaves some out. So then it is only the most that it can be.
 */
export function countOf({ first, messages, earlier }: Thread): string {
  const start = isSent(first) ? 1 : 0;
  const loaded = messages.filter(isSent).length;
  if (!earlier) return messagesWord(start + loaded);
  const all = Math.max(first.replyCount ?? 0, loaded);
  return `up to ${messagesWord(start + all)}`;
}

/** How many messages are new, in words. The page may not have loaded all of them. */
export function newMessages({ from, history }: Fresh) {
  const messages = history.messages.filter(({ number }) => number >= from);
  const start = history.messages[0]?.number ?? 0;
  const complete = !history.earlier || start <= from;
  const count = messages.filter(isSent).length;
  return {
    messages,
    count: complete ? messagesWord(count) : "all new messages",
    isMuch: !complete || count >= few,
  };
}
const few = 5; // whoever has fewer reads them faster than a summary

const numbers = new Intl.NumberFormat();
export const messagesWord = (count: number) =>
  count === 1 ? "1 message" : `${numbers.format(count)} messages`;

/** Says which part was sent if it was too long. Otherwise nothing. */
export function partOf(summary: AISummary, things = "replies"): string {
  const { replies, sentReplies, messageIds } = summary;
  if (sentReplies >= replies) return "";
  const first = messageIds.length > sentReplies ? "the first message and " : "";
  return `This covers ${first}the newest ${numbers.format(sentReplies)} of ${numbers.format(replies)} ${things}.`;
}
