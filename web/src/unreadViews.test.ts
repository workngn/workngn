import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import { ChannelLinks } from "./ChannelLinks";
import type { Channel } from "./channels";
import { DirectLinks } from "./DirectLinks";
import { MessageList } from "./MessageList";
import type { Message } from "./messages";
import { createOutbox } from "./outbox";
import type { UnreadPlace } from "./unread";

const channel = (id: string, change: Partial<Channel> = {}): Channel => ({
  id,
  name: id,
  general: false,
  joined: true,
  notify: "mentions",
  archived: false,
  private: false,
  ...change,
});
const place = (channelId: string, threadId?: string): UnreadPlace => ({
  channelId,
  ...(threadId && { threadId }),
  readTo: 1,
  first: threadId === "old" ? 2 : 3,
  newest: 4,
});
const emptyOutbox = () =>
  createOutbox(
    async () => ({ ok: false, message: "No." }),
    () => true,
  );
const links = (
  channels: Channel[],
  places: UnreadPlace[],
  outbox = emptyOutbox(),
) =>
  renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(ChannelLinks, { base: "/w/1", channels, places, outbox }),
    ),
  );

test("a channel with something new says so in words", () => {
  const html = links([channel("a"), channel("b")], [place("b")]);
  expect(html.match(/>New</g)).toHaveLength(1);
  expect(html).toMatch(/href="\/w\/1\/c\/b"[^>]*>.*b.*New/);
  expect(links([channel("a")], [])).not.toContain("New");
});

test("a channel says that a message there wasn't sent, also in a thread", async () => {
  const outbox = emptyOutbox();
  outbox.add({ channelId: "b", threadId: "t" }, "Written on the train");
  const all = [channel("a"), channel("b", { notify: "muted" })];
  expect(links(all, [], outbox)).not.toContain("Not sent"); // still on its way
  await vi.waitFor(() =>
    expect(links(all, [], outbox)).toMatch(/c\/b"[^>]*>.*Not sent/),
  );
  expect(links(all, [], outbox).match(/Not sent/g)).toHaveLength(1);
  outbox.remove(outbox.entries()[0]?.id ?? "");
  expect(links(all, [], outbox)).not.toContain("Not sent");
});

test("new replies are under their channel, and lead to the oldest", () => {
  const one = links([channel("a")], [place("a", "t")]);
  expect(one).toContain('href="/w/1/c/a/t/t"');
  expect(one).toContain("New replies in a thread");
  expect(one).not.toContain(">New<");
  const two = links([channel("a")], [place("a", "t"), place("a", "old")]);
  expect(two).toContain('href="/w/1/c/a/t/old"');
  expect(two).toContain("New replies in 2 threads");
});

test("new replies name the joined channel for screen readers", () => {
  const html = links([channel("app")], [place("app", "t")]);
  expect(html).toContain(
    'New replies in a thread<span class="w-hidden-text"> in #app</span>',
  );
});

test("new replies name the conversation for screen readers", () => {
  const html = renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(DirectLinks, {
        base: "/w/1",
        conversations: [
          { id: "d", closed: false, people: [{ id: "b", name: "Bo" }] },
        ],
        places: [place("d", "t"), place("d", "old")],
        outbox: emptyOutbox(),
      }),
    ),
  );
  expect(html).toContain(
    'New replies in 2 threads<span class="w-hidden-text"> with Bo</span>',
  );
});

test("only channels the person is in are listed, but no new reply gets lost", () => {
  const html = links(
    [channel("left", { joined: false }), channel("old", { archived: true })],
    [place("left", "t"), place("old", "u")],
  );
  expect(html).not.toContain('href="/w/1/c/left"');
  expect(html).toContain("New replies in a thread in #left");
  expect(html).not.toContain("old");
});

const message = (number: number, sentAt: string): Message => ({
  id: `m${number}`,
  number,
  author: { id: "1", name: "Ana" },
  text: `text ${number}`,
  sentAt,
});
const lines = (newFrom: number | undefined, earlier = false) => {
  const html = renderToStaticMarkup(
    createElement(MessageList, {
      history: {
        ok: true,
        earlier,
        messages: [
          message(4, "2027-01-02T09:12:00Z"),
          message(6, "2027-01-05T09:12:00Z"),
          message(7, "2027-01-05T09:13:00Z"),
        ],
      },
      waiting: [],
      me: "2",
      myName: "Bo",
      outbox: emptyOutbox(),
      loading: false,
      problem: "",
      onEarlier: () => {},
      earlierLabel: "Earlier",
      newFrom,
      row: ({ number }: Message) =>
        createElement("li", null, `message ${number}`),
    }),
  );
  // The line has its name in a label, and the others are plain text.
  const items = /<li[^>]*>(?:<div[^>]*aria-label="([^"]*)")?([^<]*)/g;
  return [...html.matchAll(items)].map(([, line, text]) => line ?? text);
};

test("a line shows where the new messages start", () => {
  const day = new Intl.DateTimeFormat(undefined, { dateStyle: "full" });
  const all = [
    day.format(new Date("2027-01-02T09:12:00Z")),
    "message 4",
    day.format(new Date("2027-01-05T09:12:00Z")),
    "message 6",
    "message 7",
  ];
  expect(lines(undefined)).toEqual(all);
  expect(lines(6)).toEqual(all.toSpliced(3, 0, "New messages"));
  expect(lines(5)).toEqual(all.toSpliced(3, 0, "New messages")); // 5 was deleted
  expect(lines(7)).toEqual(all.toSpliced(4, 0, "New messages"));
  expect(lines(8)).toEqual(all);
});

test("there is no line if the first new message isn't loaded", () => {
  expect(lines(3, true)).not.toContain("New messages");
  expect(lines(3)).toContain("New messages");
  expect(lines(4, true)).toContain("New messages");
});

test("a muted channel stays in the menu without a mark, but its threads still tell", () => {
  const muted = channel("a", { notify: "muted" });
  const html = links([muted], [place("a"), place("a", "t")]);
  expect(html).toContain('href="/w/1/c/a"');
  expect(html).toContain("Muted");
  expect(html).not.toContain(">New<");
  expect(html).toContain("New replies in a thread");
});

test("300 channels show the same marks as small menus in one pass over places", () => {
  const groups = Array.from({ length: 100 }, (_, i) => ({
    channels: [channel(`a${i}`), channel(`b${i}`), channel(`c${i}`)],
    places: [place(`a${i}`), place(`b${i}`, "t"), place(`b${i}`, "old")],
  }));
  const small = groups.map((g) => links(g.channels, g.places)).join("");
  let reads = 0;
  const places = groups.flatMap((g) =>
    g.places.map((p) => ({
      ...p,
      get channelId() {
        reads++;
        return p.channelId;
      },
    })),
  );
  const channels = groups.flatMap((g) => g.channels);
  expect(links(channels, places)).toBe(small);
  expect(reads).toBe(places.length);
});

test("the new line skips a deleted thread starter and my own message", () => {
  const one = message(4, "2027-01-02T09:12:00Z");
  const html = renderToStaticMarkup(
    createElement(MessageList, {
      history: {
        ok: true,
        earlier: false,
        messages: [
          { ...one, deleted: true, replyCount: 1 },
          { ...one, number: 5, id: "mine", author: { id: "2", name: "Bo" } },
          { ...one, number: 6, id: "next" },
        ],
      },
      waiting: [],
      me: "2",
      myName: "Bo",
      outbox: emptyOutbox(),
      loading: false,
      problem: "",
      onEarlier: () => {},
      earlierLabel: "Earlier",
      newFrom: 4,
      row: ({ number }: Message) => createElement("li", null, number),
    }),
  );
  expect(html).toMatch(/<li>5<\/li>.*New messages.*<li>6<\/li>/);
});

test("the menu distinguishes all messages from the default even with new mail", () => {
  const html = links(
    [channel("a", { notify: "all" }), channel("b")],
    [place("a")],
  );
  expect(html).toMatch(/New.*All<span[^>]*> messages/);
  expect(html.match(/All<span/g)).toHaveLength(1);
});
