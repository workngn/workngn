import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { type Block, displayMention, readMessage, textOf } from "./formatting";
import type { News } from "./live";
import { isMessage, type Message, type MessageNews } from "./messages";
import { failure, hasTexts, limit } from "./replies";
import { showHidden } from "./showHidden";
import { isTicket, type Ticket } from "./tickets";

/** What somebody looks for. An empty text doesn't matter, and all of the rest must fit. */
export type Search = {
  words: string;
  person: string; // the ID of who wrote the message, or created the ticket
  channel: string; // the ID of a channel or a conversation
  from: string; // the first day, such as "2027-01-31"
  until: string; // the last day
};
export type Found = components["schemas"]["FoundMessage"];
type Failure = { ok: false; message: string };
type Page = {
  ok: true;
  results: Found[]; // newest first
  earlier: boolean; // whether there are more below
};
export type SearchView = Page | Failure;
export type TicketsView =
  | {
      ok: true;
      tickets: Ticket[]; // the one whose number was typed, then newest first
      earlier: boolean;
    }
  | Failure;
export type MessageSearch = ReturnType<typeof createSearch>;

export const mostSigns = 200; // the server refuses longer searches

/** Reads a search from a form, or from what the browser kept with the page. */
export function readSearch(kept: unknown): Search {
  const all = (kept ?? {}) as Record<string, unknown>;
  const text = (name: keyof Search) => {
    const value = all[name];
    return typeof value === "string" ? value.trim() : "";
  };
  const day = (name: keyof Search) => (startOf(text(name)) ? text(name) : "");
  return {
    words: text("words"),
    person: text("person"),
    channel: text("channel"),
    from: day("from"),
    until: day("until"),
  };
}

export const isEmpty = (search: Search) =>
  Object.values(search).every((text) => text === "");

/** Whether there are only signs. The search looks for words, so it can't find them. */
export const onlySigns = (words: string) =>
  !!words.trim() && !/[\p{L}\p{N}]/u.test(words);

export const emptyTitle = (words: string) =>
  onlySigns(words) ? "Enter a letter or number" : "Nothing found";

// Keep the original text in the field. Quotes separate words, even around a ticket number.
export const unquoted = (words: string) => words.replace(/["“”]/g, " ").trim();

export function refreshMessages(search: Search, news: News, view?: SearchView) {
  if (news.kind === "members") return true;
  // Refill the list before deletions can leave no row to page from.
  if (news.kind === "deleted")
    return (
      !!view?.ok &&
      view.earlier &&
      view.results.some(({ message }) => message.id === news.messageId)
    );
  // Only the server can tell whether the new text matches. A reaction or a reply changes a message too, but not its words.
  return (
    news.kind === "changed" &&
    !!news.message.editedAt &&
    !!search.words &&
    (!search.channel || search.channel === news.channelId)
  );
}

export const daysReversed = ({ from, until }: Search) =>
  !!until && from > until;

type Named = { id: string; name: string };

const dayFormat = new Intl.DateTimeFormat(undefined, { dateStyle: "long" });
const dayName = (day: string) => {
  const start = startOf(day);
  return start ? dayFormat.format(start) : day;
};

/** Says what narrows the search, because a filter is easy to forget. */
export function filterSentence(
  { person, channel, from, until }: Search,
  people: Named[],
  places: Named[],
) {
  const writer = people.find((one) => one.id === person);
  const place = places.find((one) => one.id === channel);
  const parts = [
    person && `by ${writer?.name ?? "someone no longer listed"}`,
    channel && `in ${place?.name ?? "a place no longer listed"}`,
    from && from === until
      ? `on ${dayName(from)}`
      : [from && `from ${dayName(from)}`, until && `until ${dayName(until)}`]
          .filter(Boolean)
          .join(" "),
  ].filter(Boolean);
  return parts.length ? `Only messages and tickets ${parts.join(", ")}.` : "";
}

/** When a day starts where the person is, or some days later. */
function startOf(day: string, later = 0): Date | undefined {
  const [, year, month, date] = /^(\d{4})-(\d\d)-(\d\d)$/.exec(day) ?? [];
  if (!year) return undefined;
  const start = new Date(Number(year), Number(month) - 1, Number(date));
  if (start.getDate() !== Number(date)) return undefined; // there is no such day
  // Midnight can be skipped. Don't carry that day's first hour into the next day.
  return later
    ? new Date(Number(year), Number(month) - 1, Number(date) + later)
    : start;
}

/** Everything the page can ask about searching. Nothing here throws. */
export function createSearch(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const path = { workspaceId };
  const pages = {
    /** The newest messages that fit, or the ones before a number. */
    async find(search: Search, before?: number): Promise<SearchView> {
      try {
        const { data, error } = await client.POST(
          "/api/v1/workspaces/{workspaceId}/search/messages",
          {
            params: { path },
            body: { ...conditionsOf(search), ...(before && { before }) },
            ...limit(),
          },
        );
        const results: unknown = data?.results;
        return Array.isArray(results) &&
          results.every(isFound) &&
          typeof data?.earlier === "boolean"
          ? { ok: true, results, earlier: data.earlier }
          : failure(error);
      } catch {
        return failure();
      }
    },
    /** The first tickets that fit, or the ones below a ticket. */
    async findTickets(search: Search, before?: string): Promise<TicketsView> {
      try {
        const { data, error } = await client.POST(
          "/api/v1/workspaces/{workspaceId}/search/tickets",
          {
            params: { path },
            body: { ...conditionsOf(search), ...(before && { before }) },
            ...limit(),
          },
        );
        const tickets: unknown = data?.tickets;
        return Array.isArray(tickets) &&
          tickets.every(isTicket) &&
          typeof data?.earlier === "boolean"
          ? { ok: true, tickets, earlier: data.earlier }
          : failure(error);
      } catch {
        return failure();
      }
    },
  };
  // On Back, ask for fresh pages up to the previous counts. If one fails,
  // the last good page still offers the button to load more.
  return {
    async find(
      search: Search,
      before?: number,
      count = 0,
    ): Promise<SearchView> {
      let view = await pages.find(search, before);
      while (view.ok && view.earlier && view.results.length < count) {
        const last = view.results.at(-1)?.message.number;
        if (last === undefined) break;
        const next = await pages.find(search, last);
        if (!next.ok) break;
        const more = addFound(view, next);
        if (!more.ok || more.results.length === view.results.length) break;
        view = more;
      }
      return view;
    },
    async findTickets(
      search: Search,
      before?: string,
      count = 0,
    ): Promise<TicketsView> {
      let view = await pages.findTickets(search, before);
      while (view.ok && view.earlier && view.tickets.length < count) {
        const last = view.tickets.at(-1)?.id;
        if (!last) break;
        const next = await pages.findTickets(search, last);
        if (!next.ok) break;
        const more = addTickets(view, next);
        if (!more.ok || more.tickets.length === view.tickets.length) break;
        view = more;
      }
      return view;
    },
  };
}

/** What the server is asked for. Whatever is empty is left out. */
function conditionsOf({ words, person, channel, ...days }: Search) {
  const from = startOf(days.from)?.toISOString();
  const until = startOf(days.until, 1)?.toISOString();
  return {
    ...(words && { words: unquoted(words) || words }),
    ...(person && { person }),
    ...(channel && { channel }),
    ...(from && { from }),
    ...(until && { until }),
  };
}

const isFound = (value: unknown): value is Found =>
  hasTexts(value, ["channelId"]) && isMessage((value as Found).message);

/** Puts the newest results on the page, and keeps the ones below them that it has already. */
export function mergeFound(old: SearchView, next: SearchView): SearchView {
  const last = next.ok && next.results.at(-1)?.message.number;
  if (!old.ok || !next.ok || !next.earlier || !last) return next;
  const below = old.results.filter(({ message }) => message.number < last);
  if (below.length === 0) return next;
  return { ...old, results: [...next.results, ...below] };
}

/** Adds the results below the last one. */
export function addFound(old: SearchView, page: Page): SearchView {
  if (!old.ok) return page;
  const last = old.results.at(-1)?.message.number ?? Number.POSITIVE_INFINITY;
  const added = page.results.filter(({ message }) => message.number < last);
  return { ...page, results: [...old.results, ...added] };
}

/** Puts the first tickets on the page, and keeps the ones below them that it has already. */
export function mergeTickets(old: TicketsView, next: TicketsView): TicketsView {
  if (!old.ok || !next.ok || !next.earlier) return next;
  const last = next.tickets.at(-1)?.id;
  const place = old.tickets.findIndex(({ id }) => id === last);
  if (place < 0 || place === old.tickets.length - 1) return next;
  return addTickets(next, { ...old, tickets: old.tickets.slice(place + 1) });
}

/** Adds the tickets below the last one. */
export function addTickets(old: TicketsView, page: TicketsView): TicketsView {
  if (!old.ok || !page.ok) return page;
  const added = page.tickets.filter(
    ({ id }) => !old.tickets.some((ticket) => ticket.id === id),
  );
  return { ...page, tickets: [...old.tickets, ...added] };
}

/** Takes a deleted message out, and shows an edited one as it is now. */
export function updateFound(view: SearchView, news: MessageNews): SearchView {
  if (!view.ok || news.kind === "sent") return view;
  const results =
    news.kind === "deleted"
      ? view.results.filter(({ message }) => message.id !== news.messageId)
      : view.results.map((one) =>
          one.message.id === news.message.id
            ? { ...one, message: news.message }
            : one,
        );
  return { ...view, results };
}

/** A piece of a text. "match" is a part that somebody searched for. */
export type Piece = { text: string; match: boolean };

const sign = "[\\p{L}\\p{M}\\p{N}]"; // letters and numbers, as in the database
const accents = "[\\u0300-\\u036f]"; // the same ones that the database leaves out
const before = 80; // signs that are shown before the first match
const longest = 300;

/** Finds the words of a search in a text, with any accents. The text must be taken apart, see "cut". */
function matcher(words: string): RegExp | undefined {
  const bare = apart(words).replace(new RegExp(accents, "gu"), "");
  const parts = bare.match(new RegExp(`${sign}+`, "gu")) ?? [];
  // The longest first, so that "log login" marks all of "login".
  parts.sort((a, b) => b.length - a.length);
  return parts.length > 0
    ? new RegExp(
        `(?<!${sign})(?:${parts.map((part) => [...part].join(`${accents}*`)).join("|")})${accents}*`,
        "giu",
      )
    : undefined;
}

/** Writes "ü" as a "u" and its dots, so that a search for either finds it. */
const apart = (text: string) => text.normalize("NFD");

/** All of a short text, such as a title. */
export const markMatches = (text: string, words: string): Piece[] =>
  cut(apart(text), matcher(words), 0, apart(text).length);

/** The words around the first match in a description. Empty if there is none. */
export function aroundMatch(description: string, words: string): Piece[] {
  const text = apart(inOneLine(plain(readMessage(description))));
  const match = matcher(words);
  return match && text.search(match) >= 0 ? around(text, match) : [];
}

/** The words around the first match in a message, in one line and without its formatting. */
export function excerpt(message: Message, words: string): Piece[] {
  const names = new Map(message.mentions?.map(({ id, name }) => [id, name]));
  const text = plain(readMessage(message.text), (words) =>
    words.replace(displayMention, (typed, id) => {
      if (!id) return "@channel";
      const name = names.get(id);
      return name ? `@${name}` : typed;
    }),
  );
  return around(apart(inOneLine(text)), matcher(words));
}

const inOneLine = (text: string) =>
  showHidden(text).replace(/\s+/g, " ").trim();

const graphemes = new Intl.Segmenter();

function around(text: string, match: RegExp | undefined): Piece[] {
  const first = match ? Math.max(text.search(match), 0) : 0;
  let start = 0;
  if (first > before) {
    const space = text.indexOf(" ", first - before);
    start = space >= 0 && space < first ? space + 1 : first - before;
  }
  let end = text.length;
  if (end > start + longest) {
    const space = text.lastIndexOf(" ", start + longest);
    end = space > first ? space : start + longest;
  }
  if (start > 0 || end < text.length) {
    const signs = graphemes.segment(text);
    start = signs.containing(start)?.index ?? start;
    end = signs.containing(end)?.index ?? end;
  }
  return cut(text, match, start, end);
}

/** Cuts a part of a text into pieces, so that the matches can stand out. It puts the letters together again. */
function cut(
  text: string,
  match: RegExp | undefined,
  start: number,
  end: number,
): Piece[] {
  const pieces: Piece[] = [];
  const add = (piece: string, isMatch: boolean) =>
    piece && pieces.push({ text: piece.normalize("NFC"), match: isMatch });
  let done = start;
  if (start > 0) add("…", false);
  for (const { 0: found, index } of match ? text.matchAll(match) : []) {
    if (index < start || index + found.length > end) continue;
    add(text.slice(done, index), false);
    add(found, true);
    done = index + found.length;
  }
  add(text.slice(done, end) + (end < text.length ? "…" : ""), false);
  return pieces;
}

/** The text of a message without its formatting. */
function plain(blocks: Block[], named?: (text: string) => string): string {
  return blocks
    .map((block) => {
      if (block.kind === "text") return textOf(block.parts, named);
      if (block.kind === "code") return block.text;
      if (block.kind === "quote") return plain(block.blocks, named);
      if (block.kind === "list")
        return block.items.map((item) => plain(item, named)).join("\n");
      return block.items
        .map((item) => `${item.number} ${plain(item.blocks, named)}`)
        .join("\n");
    })
    .join("\n");
}
