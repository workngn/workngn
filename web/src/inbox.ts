import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { displayMention } from "./formatting";
import { isMessage, type Message } from "./messages";
import { messageWords, type PreviewMessage, shorten } from "./messageWords";
import { failure, hasTexts, limit, done as succeeded } from "./replies";
import { placeOfRun } from "./runWords";
import { ticketPath } from "./ticketWords";
import { leftPath } from "./useLeftOpen";

export { fileNames } from "./messageWords";

export type InboxItem = components["schemas"]["InboxItem"];
/** How many rows of the list wait, and a mark that changes with the list. */
export type InboxState = components["schemas"]["InboxState"];
export type InboxRow = InboxItem & { done: boolean };
type Failure = { ok: false; message: string };
type Page = {
  ok: true;
  rows: InboxRow[]; // newest first
  earlier: boolean; // whether there are more below
};
/** What the page shows. "latest" is the newest answer. What is new in it waits for the person. */
export type InboxView = (Page & { latest?: Page }) | Failure;
export type Inbox = ReturnType<typeof createInbox>;

const all = "/api/v1/workspaces/{workspaceId}/inbox";

/** Everything the page can ask about a person's own inbox. Nothing here throws. */
export function createInbox(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const one = (itemId: string) => ({
    params: { path: { workspaceId, itemId } },
    ...limit(),
  });

  return {
    /** The newest open items, or the done ones, or the ones before an item. */
    async list(before?: string, done = false): Promise<Page | Failure> {
      const query = {
        ...(before !== undefined && { before }),
        ...(done && { done: "true" }),
      };
      try {
        const { data, error } = await client.GET(all, {
          params: { path: { workspaceId }, query },
          ...limit(),
        });
        const items: unknown = data?.items;
        if (
          Array.isArray(items) &&
          items.every(isItem) &&
          typeof data?.earlier === "boolean"
        ) {
          const rows = items.map((item) => ({ ...item, done }));
          return { ok: true, rows, earlier: data.earlier };
        }
        return failure(error);
      } catch {
        return failure();
      }
    },
    setDone: (itemId: string, done: boolean) =>
      succeeded(
        done
          ? client.PUT(`${all}/{itemId}/done`, one(itemId))
          : client.DELETE(`${all}/{itemId}/done`, one(itemId)),
      ),
    /** Marks everything as done, up to an item. What came after it stays. "doneAt" takes it back. */
    async clear(upTo: string): Promise<{ ok: true; doneAt: string } | Failure> {
      try {
        const { data, error } = await client.PUT(`${all}/done`, {
          params: { path: { workspaceId } },
          body: { upTo },
          ...limit(),
        });
        const doneAt: unknown = data?.doneAt;
        return typeof doneAt === "string"
          ? { ok: true, doneAt }
          : failure(error);
      } catch {
        return failure();
      }
    },
    /** Brings back what was marked as done at that moment. */
    unclear: (doneAt: string) =>
      succeeded(
        client.PUT(`${all}/undone`, {
          params: { path: { workspaceId } },
          body: { doneAt },
          ...limit(),
        }),
      ),
  };
}

/**
 * Loads the open items, at least down to the last one that the page shows. Otherwise the page
 * wouldn't learn what was done on another device further down.
 */
export async function listDownTo(
  list: Inbox["list"],
  last: string | undefined,
  keepPartial = false,
): ReturnType<Inbox["list"]> {
  let page = await list();
  while (page.ok && page.earlier && last !== undefined) {
    const lowest = page.rows.at(-1)?.id;
    if (lowest === undefined || lowest <= last) break;
    const next = await list(lowest);
    if (!next.ok) return keepPartial ? page : next;
    page = { ...next, rows: [...page.rows, ...next.rows] };
  }
  return page;
}

function isItem(value: unknown): value is InboxItem {
  if (!hasTexts(value, ["id", "kind", "createdAt"])) return false;
  const { message, group } = value as InboxItem;
  return (
    (message === undefined || isMessage(message)) &&
    (group === undefined ||
      (typeof group.count === "number" &&
        typeof group.mentions === "number" &&
        hasTexts(group, ["oldest", "first"]) &&
        (group.mention === undefined ||
          (hasTexts(group.mention, ["id"]) &&
            isMessage(group.mention.message)))))
  );
}

/** Finds the inbox in the person's own state. */
export function readInbox(state: unknown): InboxState | undefined {
  const inbox = (state as { inbox?: InboxState } | null | undefined)?.inbox;
  return typeof inbox?.open === "number" && typeof inbox.mark === "string"
    ? inbox
    : undefined;
}

// The IDs of items grow with time, so they also give the order.
const newestFirst = (a: InboxRow, b: InboxRow) => (a.id < b.id ? 1 : -1);
const has = (rows: InboxRow[], id: string) => rows.some((row) => row.id === id);

/** The conversation or thread for which an item stands. The server puts them into rows the same way. */
function talkOf({ kind, channelId, message }: InboxRow) {
  if (kind === "direct") return channelId;
  if (kind !== "mention" && kind !== "reply") return undefined;
  return message?.threadId ?? message?.id;
}

/** Whether an item stands for the same conversation or thread as a row, with newer messages. */
const goesOnFrom = (item: InboxRow, row: InboxRow) =>
  item.id > row.id && talkOf(row) !== undefined && talkOf(item) === talkOf(row);

/**
 * Brings the list up to date without moving what the person is reading. New items wait in
 * "latest". Done items stay in their place, so they can be taken back.
 */
export function mergeInbox(old: InboxView, next: InboxView): InboxView {
  const top = old.ok && old.rows[0]?.id;
  if (!old.ok || !next.ok || !top) return next;
  const last = next.rows.at(-1)?.id;
  // The first page says nothing about what is below it.
  const isBelow = (id: string) =>
    next.earlier && last !== undefined && id < last;
  const kept = old.rows.flatMap((row) => {
    const now = next.rows.find(({ id }) => id === row.id);
    if (now || row.done) return now ?? row;
    // Its conversation went on. The row still stands for the messages that the person saw.
    const newer = next.rows.find((one) => goesOnFrom(one, row));
    if (!newer) return isBelow(row.id) ? row : [];
    const { count, oldest } = newer.group ?? { count: 1, oldest: newer.id };
    if (oldest > row.id) return []; // those were read elsewhere
    const group = row.group && {
      ...row.group,
      count: Math.min(row.group.count, count),
      mentions: Math.min(row.group.mentions, newer.group?.mentions ?? 1),
      first: newer.group?.first ?? row.group.first,
    };
    return { ...row, group };
  });
  const back = next.rows.filter(
    ({ id }) => id < top && !has(old.rows, id), // taken back elsewhere
  );
  const rows = [...kept, ...back].sort(newestFirst);
  if (rows.length === 0) return next;
  const end = old.rows.at(-1)?.id ?? top;
  const earlier = next.earlier && (isBelow(end) ? old.earlier : true);
  return { ok: true, rows, earlier, latest: next };
}

/** How many items came since the list was drawn. */
export function newItems(view: InboxView): number {
  if (!view.ok || !view.latest) return 0;
  const top = view.rows[0]?.id ?? "";
  return view.latest.rows.filter(({ id }) => id > top).length;
}

/** Starts again with the newest items. The done ones go. */
export function showNew(view: InboxView): InboxView {
  if (!view.ok || !view.latest) return view;
  const { rows, earlier } = view.latest;
  const isDone = ({ id }: InboxRow) =>
    view.rows.some((row) => row.id === id && row.done);
  return { ok: true, rows: rows.filter((row) => !isDone(row)), earlier };
}

// "Show new" should keep changes made while the new items waited.
function bothPages(
  view: Page & { latest?: Page },
  change: (page: Page) => Page,
) {
  return view.latest
    ? { ...change(view), latest: change(view.latest) }
    : change(view);
}

export function addEarlier(view: InboxView, page: Page): InboxView {
  if (!view.ok) return page;
  return bothPages(view, (old) => {
    const added = page.rows.filter(({ id }) => !has(old.rows, id));
    return { ...old, rows: [...old.rows, ...added], earlier: page.earlier };
  });
}

export function recheckRow(row: InboxRow, source: "tickets" | "messages") {
  return source === "messages"
    ? !!row.message
    : ["ticket_assigned", "ticket_finished", "member_left"].includes(row.kind);
}

/** Recheck rows that stay on screen for Take back, even after a reload. */
export function refreshCompletions(
  old: InboxView,
  next: InboxView,
  done: boolean,
  source: "tickets" | "messages" = "tickets",
): InboxView {
  if (!old.ok || !next.ok) return old;
  const rows = old.rows.flatMap((row) => {
    if (row.done !== done || !recheckRow(row, source)) return row;
    // Deleting the last message can leave the rest of its group under an older ID.
    return (
      next.rows.find(
        (one) =>
          one.id === row.id ||
          (row.group && (one.group?.oldest ?? one.id) === row.group.oldest),
      ) ?? []
    );
  });
  return { ...old, rows };
}

/** Keeps the rows that a person sees already, because they may be working with them. */
export const keepRows = (old: InboxView, next: InboxView) =>
  old.ok && old.rows.length > 0 ? old : next;

/** Marks an item as done or takes it back, also if the list has dropped it in the meantime. */
export function markDone(
  view: InboxView,
  item: InboxRow,
  done: boolean,
): InboxView {
  if (!view.ok) return view;
  const others = view.rows.filter(({ id }) => id !== item.id);
  const restored = { ...item, done };
  const rows = [...others, restored].sort(newestFirst);
  const { latest } = view;
  // Take back can finish before the list behind "Show new" catches up.
  if (
    !done &&
    latest &&
    // Below its end, "Show earlier" brings it. In the list, it would hide what is between them.
    !(latest.earlier && item.id < (latest.rows.at(-1)?.id ?? "")) &&
    !latest.rows.some((row) => row.id === item.id || goesOnFrom(row, item))
  ) {
    return {
      ...view,
      rows,
      latest: { ...latest, rows: [...latest.rows, restored].sort(newestFirst) },
    };
  }
  return { ...view, rows };
}

/**
 * Marks these items as done, and everything below them. The list can load again before the answer. Then
 * these items are gone from it, and newer ones take their place. Those wait again, as they did before.
 */
export function markAllDone(view: InboxView, items: InboxRow[]): InboxView {
  const marked = items.reduce<InboxView>(
    (now, item) => markDone(now, item, true),
    view,
  );
  const top = items[0]?.id;
  if (!marked.ok || !view.ok || top === undefined) return marked;
  const rows = marked.rows.filter(({ id }) => id <= top);
  const latest =
    rows.length < marked.rows.length ? (view.latest ?? view) : view.latest;
  return { ...marked, rows, earlier: false, ...(latest && { latest }) };
}

/** Shows a message as it is after an edit. */
export function updateMessage(view: InboxView, message: Message): InboxView {
  if (!view.ok) return view;
  const update = (row: InboxRow) =>
    row.message?.id === message.id ? { ...row, message } : row;
  return bothPages(view, (page) => ({ ...page, rows: page.rows.map(update) }));
}

/**
 * Where an item is, inside its workspace. A message opens with its thread, so it is in view
 * at once, however old it is. What is news by itself opens the channel, and reading there clears it.
 */
export function placeOf(item: InboxItem) {
  const { kind, channelId, message, group } = item;
  if (kind === "member_left" && item.about) return leftPath(item.about);
  if (kind === "ticket_assigned" || kind === "ticket_finished") {
    const [projectId, ticketId] = item.about?.split("/") ?? [];
    return projectId && ticketId ? ticketPath(projectId, ticketId) : undefined;
  }
  if (kind === "ai_needs_owner") return "ai";
  if (kind === "tool_needs_owner") return "tools";
  if (kind === "agent_sharing")
    return item.about ? `agents/${item.about}` : undefined;
  if (
    ["run_ended", "run_accepted", "run_answered", "run_asks"].includes(kind)
  ) {
    const [projectId, ticketId, number] = item.about?.split("/") ?? [];
    return projectId && ticketId && number
      ? placeOfRun({ projectId, ticketId, number: Number(number) })
      : undefined;
  }
  if (!channelId || !message) return undefined;
  if ((kind === "direct" || kind === "message") && !message.threadId)
    return `c/${channelId}`;
  if (kind === "direct" && group) return `c/${channelId}`; // several messages of a conversation
  return `c/${channelId}/t/${message.threadId ?? message.id}`;
}

/**
 * The message to start with. In a row for several in a thread, it's the first one that the person hasn't
 * read, so that they don't miss what is above the newest. A row for several direct messages has none.
 */
export function firstOf({ kind, message, group }: InboxItem) {
  if (kind === "direct" || kind === "message")
    return group ? undefined : message?.id;
  if (kind !== "mention" && kind !== "reply") return undefined;
  return group?.first || (message?.threadId && message.id) || undefined;
}

const mostLines = 6;
// Blocks of code, a backtick that starts nothing, code inside a line, and mentions. Code without an
// end counts as code only if it's a block, as in FormattedText.
const previewParts = new RegExp(
  [
    /^ {0,3}(?<ticks>`{3,})[^`\n]*$[\s\S]*?(?:^ {0,3}\k<ticks>`*[ \t]*$|(?![\s\S]))/,
    /^ {0,3}(?<waves>~{3,}).*$[\s\S]*?(?:^ {0,3}\k<waves>~*[ \t]*$|(?![\s\S]))/,
    /\\`/,
    /(?<!`)(?<line>`+)(?!`)(?:(?!\n[ \t]*\n)[\s\S])*?(?<!`)\k<line>(?!`)/,
    displayMention,
  ]
    .map((part) => part.source)
    .join("|"),
  "gm",
);

/** The start of a message, with names instead of the IDs in its mentions. */
export const preview = (message: PreviewMessage, longest = 400) =>
  shorten(withNames(message), longest, "…", mostLines);

function withNames({ text, mentions = [] }: PreviewMessage) {
  const names = new Map(mentions.map(({ id, name }) => [id, name]));
  // Code and formatting stay as typed, because FormattedText reads them.
  return text.replace(previewParts, (typed, _block, _other, _code, id) => {
    if (!typed.startsWith("<@")) return typed;
    if (!id) return "@channel";
    const name = names.get(id);
    return name ? `@${name.replace(/[\\`*_~[\]<>]/g, "\\$&")}` : typed;
  });
}

export function inboxPreview(message: Message) {
  const ending = " …"; // outside a complete link
  const words = messageWords(message, { lines: "keep" });
  const named = withNames(message);
  const text = shorten(named, 400, ending, mostLines);
  const start = text === named ? text : text.slice(0, -ending.length);
  // A cut word has no reliable address.
  const cutWord = /\S/.test(named[start.length] ?? "");
  const plainLinks = cutWord || message.answer !== undefined;
  // It keeps its look, unless the cut went through formatting and would show its signs.
  if (words.startsWith(messageWords({ text: start }, { lines: "keep" })))
    return { text, plainLinks };
  return {
    text: shorten(words, 400, ending, mostLines),
    literal: true,
    plainLinks: true,
  };
}

/** A short name for a message button, including messages still in the outbox. */
export function messageStart(message: PreviewMessage) {
  return messageWords(message, { longest: 60 });
}
