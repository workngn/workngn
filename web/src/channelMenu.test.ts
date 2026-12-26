import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import { ChannelLinks } from "./ChannelLinks";
import { ChannelNotify } from "./ChannelNotify";
import { BrowseChannels, matchingChannels } from "./ChannelPages";
import { type Channel, createChannels } from "./channels";
import { DirectLinks } from "./DirectLinks";
import { createOutbox } from "./outbox";
import { memory } from "./pretendStorage";
import { createRemembered, remembered } from "./remembered";

const channel = (name: string, more: Partial<Channel> = {}): Channel => ({
  name,
  id: name,
  private: false,
  joined: true,
  archived: false,
  general: false,
  notify: "mentions",
  ...more,
});

test("find channels by part of the name, with or without #, accents and separators", () => {
  const first = channel("café-team_news");
  const second = channel("team", { joined: false });
  expect(matchingChannels([first, second], "#FÉ_teAM-N")).toEqual([first]);
  expect(matchingChannels([first, second], "feTEAM")).toEqual([first]);
  expect(matchingChannels([first, second], "tea")).toEqual([first, second]);
});

test("folding keeps the open channel, new messages, mentions, replies and failed sends", async () => {
  const outbox = createOutbox(
    async () => ({ ok: false, message: "No." }),
    () => true,
  );
  outbox.add({ channelId: "failed" }, "Try again");
  const channels = [
    "read",
    "open",
    "new",
    "replies",
    "failed",
    "quiet",
    "named",
  ].map((name) =>
    channel(name, {
      notify: ["quiet", "named"].includes(name) ? "muted" : "mentions",
    }),
  );
  const places = ["new", "replies", "quiet", "named"].map((channelId) => ({
    channelId,
    readTo: 1,
    first: 2,
    newest: 3,
    ...(channelId === "replies" && { threadId: "one" }),
    ...(channelId === "named" && { mention: 3 }),
  }));
  const draw = () =>
    renderToStaticMarkup(
      createElement(
        MemoryRouter,
        { initialEntries: ["/w/1/c/open"] },
        createElement(ChannelLinks, {
          base: "/w/1",
          channels,
          places,
          outbox,
          folded: true,
        }),
      ),
    );
  await vi.waitFor(() => expect(draw()).toContain("Not sent"));
  const html = draw();
  for (const name of [
    "open",
    "new",
    "replies",
    "replies/t/one",
    "failed",
    "named",
  ])
    expect(html).toContain(`/c/${name}"`);
  for (const name of ["read", "quiet"])
    expect(html).not.toContain(`/c/${name}"`);
});

test("a returning search uses today's visible channels for every count", () => {
  const saved = vi.spyOn(remembered, "page").mockReturnValue({
    channelSearch: "#tea",
    membership: "other",
    row: "gone",
  });
  const api = createChannels("https://example.com", "1", "a", () => {});
  const draw = (channels: Channel[], back = false) =>
    renderToStaticMarkup(
      createElement(
        MemoryRouter,
        {
          initialEntries: [
            {
              pathname: "/w/1/channels",
              state: back ? { listPlace: "previous" } : null,
            },
          ],
        },
        createElement(BrowseChannels, {
          accountId: "a",
          workspaceId: "1",
          base: "/w/1",
          channels,
          api,
          createChannel: async () => ({ ok: false as const, message: "No." }),
          onSaved: () => {},
        }),
      ),
    );
  try {
    const small = Array.from({ length: 9 }, (_, n) => channel(String(n)));
    expect(draw(small)).not.toContain("Find a channel");
    expect(draw([...small, channel("team")])).toContain("Find a channel");
    const html = draw(
      [
        ...small,
        channel("team"),
        channel("team-old", { archived: true, joined: false }),
        channel("tea-time", { joined: false }),
      ],
      true,
    );
    expect(html).toContain("All (3)");
    expect(html).toContain("Not joined (2)");
    expect(html).toContain("Joined (1)");
    expect(html).not.toContain('/c/team"');
    expect(html).not.toContain("gone");
    expect(html).toMatch(/tea-time.*Archived.*team-old/);
  } finally {
    saved.mockRestore();
  }
});

test("a folded direct list keeps an older open conversation and new replies", () => {
  const conversations = Array.from({ length: 10 }, (_, n) => ({
    id: String(n),
    closed: false,
    people: [{ id: String(n), name: `Person ${n}` }],
  }));
  const html = renderToStaticMarkup(
    createElement(
      MemoryRouter,
      { initialEntries: ["/w/1/c/9/t/t"] },
      createElement(DirectLinks, {
        base: "/w/1",
        group: { folded: true, toggle: () => {} },
        conversations,
        places: [
          { channelId: "8", threadId: "t", readTo: 0, first: 1, newest: 2 },
        ],
        outbox: createOutbox(
          async () => ({ ok: false, message: "No." }),
          () => true,
        ),
      }),
    ),
  );
  expect(html).toContain('aria-expanded="false"');
  expect(html).not.toContain("/c/0");
  expect(html).toContain("/c/9");
  expect(html).toContain("/c/8/t/t");
  expect(html).toContain("All direct messages");
});

test("signing out forgets only that person's folded groups", () => {
  const local = memory();
  const store = createRemembered(
    () => local,
    () => memory(),
  );
  const owner = { accountId: "a", workspaceId: "1" };
  const other = { ...owner, accountId: "b" };
  store.saveList("folded", owner, ["Channels"]);
  store.saveList("folded", other, ["Projects"]);
  expect(store.list("folded", { ...owner, workspaceId: "2" })).toEqual([]);
  expect(store.list("folded", owner)).toEqual(["Channels"]);
  store.forget((one) => one.accountId === "a");
  expect(store.list("folded", owner)).toEqual([]);
  expect(store.list("folded", other)).toEqual(["Projects"]);
});

test("all messages explains which replies reach the inbox", () => {
  const html = renderToStaticMarkup(
    createElement(ChannelNotify, {
      channel: channel("plans", { notify: "all" }),
      send: vi.fn(),
      onSaved: vi.fn(),
    }),
  );
  expect(html).toContain("Every message in the channel");
  expect(html).toContain("threads you follow");
});
