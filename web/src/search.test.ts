import { expect, test, vi } from "vitest";
import type { Message } from "./messages";
import {
  addTickets,
  aroundMatch,
  createSearch,
  daysReversed,
  emptyTitle,
  excerpt,
  type Found,
  filterSentence,
  isEmpty,
  markMatches,
  mergeFound,
  mergeTickets,
  readSearch,
  refreshMessages,
  type SearchView,
  type TicketsView,
  updateFound,
} from "./search";
import type { Ticket } from "./tickets";

const url = "http://test.local";
const message = (number: number, change: Partial<Message> = {}): Message => ({
  id: `m${number}`,
  number,
  author: { id: "8", name: "Bo" },
  text: "Can you look?",
  sentAt: "2027-01-02T09:12:00Z",
  ...change,
});
const found = (number: number): Found => ({
  channelId: "5",
  message: message(number),
});
const page = (numbers: number[], earlier = false): SearchView => ({
  ok: true,
  results: numbers.map(found),
  earlier,
});
const numbers = (view: SearchView) =>
  view.ok && [...view.results.map((one) => one.message.number), view.earlier];
const nothing = { words: "", person: "", channel: "", from: "", until: "" };

test("a search is kept with its page, and read with care", () => {
  const search = {
    words: "login & fails",
    person: "8",
    channel: "",
    from: "2027-01-02",
    until: "",
  };
  expect(readSearch(search)).toEqual(search);
  expect(isEmpty(search)).toBe(false);
  for (const none of [undefined, null, "x", {}, { words: " " }]) {
    expect(readSearch(none)).toEqual(nothing);
    expect(isEmpty(readSearch(none))).toBe(true);
  }
  const odd = {
    from: "yesterday",
    until: "2027-02-31",
    words: " x ",
    person: 8,
  };
  expect(readSearch(odd)).toEqual({ ...nothing, words: "x" });
});

test("the server is asked for whole days where the person is", async () => {
  const fetchFn = vi.fn(async (_request: Request) =>
    Response.json({ results: [found(3)], earlier: true }),
  );
  const api = createSearch(url, "1", "ana-1", vi.fn(), fetchFn as typeof fetch);
  const search = { ...nothing, from: "2027-01-02", until: "2027-01-31" };
  expect(await api.find({ ...search, words: "look" }, 7)).toEqual(
    page([3], true),
  );
  const request = fetchFn.mock.calls[0]?.[0] as Request;
  // Nothing about the search is in the address, because that often ends up in a log.
  expect(`${request.method} ${request.url}`).toBe(
    `POST ${url}/api/v1/workspaces/1/search/messages`,
  );
  expect(await request.json()).toEqual({
    words: "look",
    from: new Date(2027, 0, 2).toISOString(),
    until: new Date(2027, 1, 1).toISOString(), // the last day counts too
    before: 7,
  });
});

test("an answer that makes no sense is a problem", async () => {
  for (const body of [{}, { results: [{ channelId: "5" }], earlier: false }]) {
    const fetchFn = async () => Response.json(body);
    const api = createSearch(url, "1", "a", vi.fn(), fetchFn as typeof fetch);
    expect(await api.find(nothing)).toMatchObject({ ok: false });
  }
});

test("the words around the match are shown, and the match stands out", () => {
  const show = (text: string, words: string, change: Partial<Message> = {}) =>
    excerpt(message(1, { text, ...change }), words)
      .map(({ text, match }) => (match ? `[${text}]` : text))
      .join("");
  expect(show("The **Login** fails", "LOG")).toBe("The [Log]in fails");
  expect(show("catalog, log", "log")).toBe("catalog, [log]"); // only beginnings
  expect(show("Die Übersicht", "ubers")).toBe("Die [Übers]icht"); // as the server finds it
  expect(show("Joao, João", "joão")).toBe("[Joao], [João]");
  expect(show("a+b (c)", "(c)")).toBe("a+b ([c])");
  expect(show("one\n\n- two\n- three", "two three")).toBe("one [two] [three]");
  expect(show("日本語の文章", "日本")).toBe("[日本]語の文章");
  expect(show("Hi", "")).toBe("Hi");
  const bo = "0190a000-0000-7000-8000-000000000008";
  expect(
    show(`<@person:${bo}> <@channel> look`, "look", {
      mentions: [{ id: bo, name: "Bo_B" }],
    }),
  ).toBe("@Bo_B @channel [look]");
  expect(
    show(`Ask <@person:${bo}> now`, "zoe now", {
      mentions: [{ id: bo, name: "Zoé Berg" }],
    }),
  ).toBe("Ask @[Zoé] Berg [now]");

  const long = `${"before ".repeat(100)}needle ${"after ".repeat(100)}`;
  const cut = show(long, "needle");
  expect(cut).toMatch(/^…before .*before \[needle\] after .*after…$/);
  expect(cut.length).toBeLessThan(330);
  expect(show("x".repeat(2000), "nowhere").length).toBeLessThan(330);
});

test("a number stands out in its original spelling, even far into a message", () => {
  const text = `${"before ".repeat(100)}Room １２ is free.`;
  const pieces = excerpt(message(1, { text }), "12");
  expect(pieces.map((piece) => piece.text).join("")).toMatch(
    /^…before .*Room １２ is free\.$/,
  );
  expect(pieces.filter((piece) => piece.match)).toEqual([
    { text: "１２", match: true },
  ]);
  expect(aroundMatch("Room 12 is free.", "１２")).toEqual([
    { text: "Room ", match: false },
    { text: "12", match: true },
    { text: " is free.", match: false },
  ]);
  expect(markMatches("🖇 résumé_１2３.pdf", "1２")).toEqual([
    { text: "🖇 résumé_", match: false },
    { text: "１2", match: true },
    { text: "３.pdf", match: false },
  ]);
  expect(aroundMatch("Room ９12 and １３", "12")).toEqual([]);
});

const ticket = (id: string): Ticket => ({
  id,
  projectId: "p",
  number: Number(id),
  title: "Login fails",
  status: "todo",
  priority: "none",
  creator: { id: "8", name: "Bo" },
  createdAt: "2027-01-02T09:12:00Z",
  channelId: "5",
  threadId: "m1",
  version: 1,
  descriptionVersion: 1,
  place: "n",
});
const tickets = (ids: string[], earlier = false): TicketsView => ({
  ok: true,
  tickets: ids.map(ticket),
  earlier,
});
const ids = (view: TicketsView) =>
  view.ok && [...view.tickets.map(({ id }) => id), view.earlier];

test("tickets are asked for with the same search", async () => {
  const fetchFn = vi.fn(async (_request: Request) =>
    Response.json({ tickets: [ticket("3")], earlier: true }),
  );
  const api = createSearch(url, "1", "ana-1", vi.fn(), fetchFn as typeof fetch);
  const search = { ...nothing, words: "APP-3", person: "8" };
  expect(await api.findTickets(search, "9")).toEqual(tickets(["3"], true));
  const request = fetchFn.mock.calls[0]?.[0] as Request;
  expect(`${request.method} ${request.url}`).toBe(
    `POST ${url}/api/v1/workspaces/1/search/tickets`,
  );
  expect(await request.json()).toEqual({
    words: "APP-3",
    person: "8",
    before: "9",
  });
  const odd = async () => Response.json({ tickets: [{}], earlier: false });
  const other = createSearch(url, "1", "a", vi.fn(), odd as typeof fetch);
  expect(await other.findTickets(nothing)).toMatchObject({ ok: false });
});

test("tickets further down stay when the first ones are loaded again", () => {
  const old = tickets(["9", "8", "7", "6"]);
  // 8 doesn't fit any more, and 10 is new.
  expect(ids(mergeTickets(old, tickets(["10", "9", "7"], true)))).toEqual([
    "10",
    "9",
    "7",
    "6",
    false,
  ]);
  expect(ids(mergeTickets(old, tickets(["9"])))).toEqual(["9", false]);
  expect(ids(addTickets(old, tickets(["6", "5"], true)))).toEqual([
    "9",
    "8",
    "7",
    "6",
    "5",
    true,
  ]);
});

test("a title is shown whole, and a description around its match", () => {
  const show = (pieces: { text: string; match: boolean }[]) =>
    pieces.map(({ text, match }) => (match ? `[${text}]` : text)).join("");
  const title = `${"before ".repeat(20)}needle`;
  expect(show(markMatches(title, "needle"))).toBe(
    `${"before ".repeat(20)}[needle]`,
  );
  expect(show(aroundMatch("Only in **Safari**", "saf"))).toBe(
    "Only in [Saf]ari",
  );
  expect(aroundMatch("Only in **Safari**", "login")).toEqual([]); // the match is in the title
  expect(aroundMatch("Only in **Safari**", "")).toEqual([]);
});

test("earlier results stay when the newest are loaded again", () => {
  const old = page([9, 8, 7, 6], false);
  expect(numbers(mergeFound(old, page([10, 9, 8], true)))).toEqual([
    10,
    9,
    8,
    7,
    6,
    false,
  ]);
  expect(numbers(mergeFound(old, page([9], false)))).toEqual([9, false]);
  expect(numbers(mergeFound(page([9], true), page([9], true)))).toEqual([
    9,
    true,
  ]);
});

test("a deleted message goes, and an edited one changes", () => {
  const old = page([9, 8]);
  const kind = { channelId: "5" };
  expect(
    numbers(updateFound(old, { kind: "deleted", ...kind, messageId: "m9" })),
  ).toEqual([8, false]);
  const edited = updateFound(old, {
    kind: "changed",
    ...kind,
    message: message(8, { text: "New" }),
  });
  expect(edited.ok && edited.results[1]?.message.text).toBe("New");
});

test("results show signs that nobody could see, and joined letters stay whole", () => {
  expect(aroundMatch("Pay\u200b now", "now")).toEqual([
    { text: "Pay[U+200B] ", match: false },
    { text: "now", match: true },
  ]);
  const found = excerpt(message(1, { text: "می\u200cخواهم pay\u200b" }), "می");
  expect(found.map((piece) => piece.text).join("")).toBe(
    "می\u200cخواهم pay[U+200B]",
  );
});

test("a day that starts at 1 am still ends at midnight", async () => {
  vi.stubEnv("TZ", "America/Sao_Paulo");
  try {
    const fetchFn = vi.fn(async (_request: Request) =>
      Response.json({ results: [], earlier: false }),
    );
    const api = createSearch(url, "1", "a", vi.fn(), fetchFn as typeof fetch);
    await api.find({ ...nothing, until: "2018-11-04" });
    expect(await fetchFn.mock.calls[0]?.[0].json()).toEqual({
      until: "2018-11-05T02:00:00.000Z",
    });
  } finally {
    vi.unstubAllEnvs();
  }
});

const shown = (text: string, words = "") =>
  excerpt(message(1, { text }), words)
    .map((piece) => piece.text)
    .join("");

test("search keeps mentions in code literal", () => {
  expect(shown("<@channel> `<@channel>`\n```\n<@channel>\n```")).toBe(
    "@channel <@channel> <@channel>",
  );
});

test("search keeps list numbers as typed", () => {
  expect(shown("3) first\n8) next")).toBe("3) first 8) next");
});

test("both ends of a search result keep whole emoji", () => {
  const emoji = "👩🏽‍💻";
  const end = shown(`${"x".repeat(299)}${emoji}more`);
  expect(end).toMatch(/^x+(👩🏽‍💻)?…$/u);
  const start = shown(
    `${"x".repeat(100)}${emoji}${".".repeat(79)}match`,
    "match",
  );
  expect(start).toMatch(/^…(👩🏽‍💻)?\.+match$/u);
});

test("Back loads each search group to its own size and keeps partial results", async () => {
  const fetchFn = async (request: Request) => {
    const { before } = await request.json();
    if (request.url.endsWith("/tickets"))
      return Response.json(tickets(before ? ["2", "1"] : ["4", "3"], true));
    if (before === 3) return new Response(null, { status: 503 });
    return Response.json(page(before ? [4, 3] : [6, 5], true));
  };
  const api = createSearch(url, "1", "a", vi.fn(), fetchFn as typeof fetch);
  expect(await api.find(nothing, undefined, 6)).toEqual(
    page([6, 5, 4, 3], true),
  );
  expect(await api.findTickets(nothing, undefined, 4)).toEqual(
    tickets(["4", "3", "2", "1"], true),
  );
  expect(await api.find(nothing)).toEqual(page([6, 5], true));
});

test("an empty search names only the filters in use", () => {
  const people = [{ id: "1", name: "Bo" }];
  const places = [{ id: "2", name: "#shop" }];
  const words = readSearch({ words: "refund" });
  const long = (day: number) =>
    new Date(2026, 3, day).toLocaleDateString(undefined, { dateStyle: "long" });
  expect(filterSentence(words, people, places)).toBe("");
  expect(
    filterSentence({ ...words, person: "1", channel: "2" }, people, places),
  ).toBe("Only messages and tickets by Bo, in #shop.");
  expect(
    filterSentence(
      { ...words, from: "2026-04-01", until: "2026-04-02" },
      people,
      places,
    ),
  ).toBe(`Only messages and tickets from ${long(1)} until ${long(2)}.`);
  expect(
    filterSentence(
      { ...words, from: "2026-04-01", until: "2026-04-01" },
      people,
      places,
    ),
  ).toBe(`Only messages and tickets on ${long(1)}.`);
});

test("the first day can be the last day but cannot follow it", () => {
  const first = readSearch({ from: "2026-03-01" });
  expect(daysReversed(first)).toBe(false);
  expect(daysReversed({ ...first, until: first.from })).toBe(false);
  expect(daysReversed({ ...first, until: "2026-02-28" })).toBe(true);
});

test("signs alone need a word, but one letter or digit is enough", () => {
  for (const words of ["+", "#", '""', " · ! "])
    expect(emptyTitle(words)).toBe("Enter a letter or number");
  for (const words of ["", "C++", "日", "1"])
    expect(emptyTitle(words)).toBe("Nothing found");
  expect(isEmpty(readSearch({ words: "   " }))).toBe(true);
});

test("quotes around a ticket number do not hide the number from search", async () => {
  const fetchFn = vi.fn(async (_request: Request) =>
    Response.json({ tickets: [], earlier: false }),
  );
  const api = createSearch(url, "1", "a", vi.fn(), fetchFn as typeof fetch);
  await api.findTickets(readSearch({ words: '"APP-12"' }));
  expect(await fetchFn.mock.calls[0]?.[0].json()).toEqual({ words: "APP-12" });
});

test("an edit can add or remove a match even outside the current results", () => {
  const search = readSearch({ words: "look" });
  for (const text of ["New", "Look here"]) {
    const news = {
      kind: "changed" as const,
      channelId: "5",
      message: message(8, { text, editedAt: "2026-02-28T10:00:00Z" }),
    };
    expect(refreshMessages(search, news)).toBe(true);
    expect(refreshMessages({ ...search, channel: "6" }, news)).toBe(false);
  }
});

test("a reaction or a reply doesn't search again", () => {
  const news = {
    kind: "changed" as const,
    channelId: "5",
    message: message(8, { text: "Look here" }),
  };
  expect(refreshMessages(readSearch({ words: "look" }), news)).toBe(false);
});

test("deleting the last visible match must not hide earlier messages", () => {
  const news = { kind: "deleted" as const, channelId: "5", messageId: "m9" };
  const search = readSearch({ channel: "5" });
  expect(refreshMessages(search, news, page([9], true))).toBe(true);
  expect(refreshMessages(search, news, page([9]))).toBe(false);
});

test("Back follows two message cursors to restore the third page", async () => {
  const cursors: (number | undefined)[] = [];
  const fetchFn = async (request: Request) => {
    const { before } = await request.json();
    cursors.push(before);
    return Response.json(
      before === 3
        ? page([2, 1])
        : before === 5
          ? page([4, 3], true)
          : page([6, 5], true),
    );
  };
  const api = createSearch(url, "1", "a", vi.fn(), fetchFn as typeof fetch);
  expect(await api.find(readSearch({ words: "look" }), undefined, 6)).toEqual(
    page([6, 5, 4, 3, 2, 1]),
  );
  expect(cursors).toEqual([undefined, 5, 3]);
});
