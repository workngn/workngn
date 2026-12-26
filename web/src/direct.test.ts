import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import { DirectLinks } from "./DirectLinks";
import {
  type Conversation,
  type ConversationList,
  createDirect,
  freshFrom,
  freshState,
  isKnown,
  namesOf,
  newestFirst,
  whyClosed,
} from "./direct";
import type { Message } from "./messages";
import { NewConversation } from "./NewConversation";
import { createOutbox } from "./outbox";
import { createRemembered } from "./remembered";

const url = "http://test.local";
const outbox = createOutbox(
  async () => ({ ok: false, message: "" }),
  () => true,
);
const bo = { id: "b", name: "Bo" };
const cy = { id: "c", name: "Cy" };
const withBo: Conversation = {
  id: "1",
  people: [bo],
  closed: false,
  lastAt: "2026-12-24T10:00:00Z",
};
const withBoth: Conversation = {
  id: "2",
  people: [bo, cy],
  closed: false,
  lastAt: "2026-12-24T09:00:00.5Z",
};

function setup(status: number, body: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    Response.json(body, { status }),
  );
  const api = createDirect(
    url,
    "1",
    "ana-1",
    () => {},
    fetchFn as typeof fetch,
  );
  const sent = async () => {
    const request = fetchFn.mock.calls[0]?.[0] as Request;
    return `${request.method} ${request.url} ${await request.text()}`.trim();
  };
  return { api, sent };
}

test("the list, and starting a conversation", async () => {
  const list = setup(200, { conversations: [withBo] });
  expect(await list.api.list()).toEqual({ ok: true, conversations: [withBo] });
  expect(await list.sent()).toBe(
    `GET ${url}/api/v1/workspaces/1/direct-messages`,
  );
  const start = setup(200, withBoth);
  expect(await start.api.start(["b", "c"])).toEqual({
    ok: true,
    conversation: withBoth,
  });
  expect(await start.sent()).toBe(
    `POST ${url}/api/v1/workspaces/1/direct-messages {"people":["b","c"]}`,
  );
});

test("a refusal and a broken answer are not a conversation", async () => {
  const gone = setup(404, { code: "not_found", message: "They left." });
  expect(await gone.api.start(["b"])).toEqual({
    ok: false,
    message: "They left.",
  });
  expect((await setup(200, {}).api.list()).ok).toBe(false);
  expect((await setup(200, { conversations: [{}] }).api.list()).ok).toBe(false);
  expect((await setup(200, { id: "1" }).api.start(["b"])).ok).toBe(false);
});

test("a conversation is called by its people, and says why it is closed", () => {
  expect(namesOf(withBo)).toBe("Bo");
  expect(namesOf(withBoth)).toBe("Bo, Cy");
  expect(whyClosed(withBo)).toMatch(/^Bo isn't in this workspace/);
  expect(whyClosed(withBoth)).toMatch(/^Someone here isn't in this/);
});

test("a new message moves its conversation to the top", () => {
  const list: ConversationList = {
    ok: true,
    conversations: [withBo, withBoth],
  };
  const message = (sentAt: string, more = {}) =>
    ({ id: "m", sentAt, ...more }) as Message;
  const ids = (now: ConversationList) =>
    now.ok && now.conversations.map(({ id }) => id).join("");
  const later = message("2026-12-24T10:00:01Z");
  const moved = newestFirst(list, "2", later);
  expect(ids(moved)).toBe("21");
  expect(newestFirst(moved, "2", later)).toEqual(moved); // it may be done twice
  expect(ids(newestFirst(list, "9", later))).toBe("12");
  // An old one that arrives late, and a reply that is only in a thread, move nothing.
  expect(ids(newestFirst(list, "2", message("2026-12-24T09:30:00Z")))).toBe(
    "12",
  );
  const reply = message("2026-12-24T11:00:00Z", { threadId: "t" });
  expect(ids(newestFirst(list, "2", reply))).toBe("12");
  const both = message("2026-12-24T11:00:00Z", {
    threadId: "t",
    alsoInChannel: true,
  });
  expect(ids(newestFirst(list, "2", both))).toBe("21");
});

test("a message in a place that the page doesn't know is a new conversation", () => {
  const list: ConversationList = { ok: true, conversations: [withBo] };
  expect(isKnown("1", [], list)).toBe(true);
  expect(isKnown("2", [], list)).toBe(false);
  expect(isKnown("2", [{ id: "2" }], list)).toBe(true);
});

test("an empty conversation comes with the address that opened it", () => {
  const empty = { id: "1", people: [bo], closed: false };
  const blocked = () => {
    throw new Error("blocked");
  };
  const store = createRemembered(blocked, blocked);
  const ana = { accountId: "ana", workspaceId: "1" };
  const state = freshState(ana, empty, store);
  expect(JSON.stringify(state)).not.toContain("Bo");
  expect(freshFrom(ana, state, "1", store)).toEqual(empty);
  expect(freshFrom(ana, state, "2", store)).toBeUndefined();
  const cy = { ...ana, accountId: "cy" };
  expect(freshFrom(cy, state, "1", store)).toBeUndefined();
  for (const odd of [null, undefined, {}, { conversation: empty }])
    expect(freshFrom(ana, odd, "1", store)).toBeUndefined();
});

test("the side shows what is new and what is closed", () => {
  const old = Array.from({ length: 10 }, (_, n) => ({
    ...withBo,
    id: `old${n}`,
    people: [{ id: `p${n}`, name: `Old ${n}` }],
  }));
  const texts = (places: string[][]) =>
    draw(
      make(
        MemoryRouter,
        null,
        make(DirectLinks, {
          base: "/w/1",
          outbox,
          conversations: [{ ...withBoth, closed: true }, ...old],
          places: places.map(([channelId = "", threadId]) => ({
            channelId,
            readTo: 0,
            first: 1,
            newest: 1,
            ...(threadId && { threadId }),
          })),
        }),
      ),
    );
  const quiet = texts([]);
  expect(quiet).toMatch(/Bo, Cy.*Closed.*Old 0/);
  expect(quiet).toContain("Old 6");
  expect(quiet).not.toContain("Old 7");
  expect(quiet).not.toContain("w-row-unread");
  // One that has something new is always there.
  const news = texts([["old9"], ["2", "t"]]);
  expect(news).toContain("Old 9");
  expect(news.match(/w-row-unread/g)).toHaveLength(1);
  expect(news).toContain('href="/w/1/c/2/t/t"');
});

test("the menu has a plus that leads to a new message", () => {
  const html = draw(
    make(
      MemoryRouter,
      null,
      make(DirectLinks, {
        base: "/w/1",
        conversations: [],
        places: [],
        outbox,
      }),
    ),
  );
  expect(html).toMatch(/<a[^>]*aria-label="New message"/);
  expect(html).toMatch(/<a[^>]*class="w-side-add"[^>]*href="\/w\/1\/direct"/);
});

test("the form is called New message, and its button stands beside the field", () => {
  const html = draw(
    make(
      MemoryRouter,
      null,
      make(NewConversation, {
        people: [{ id: "2", name: "Bo" }],
        start: async () => ({ ok: false as const, message: "" }),
        onDone: () => {},
        onCancel: () => {},
      }),
    ),
  );
  expect(html).toMatch(/<h2[^>]*>New message<\/h2>/);
  expect(html).toMatch(/w-people-beside[\s\S]*Start conversation/);
});

test("each right-to-left name stays in its place in a group", () => {
  const people = [
    { id: "a", name: "نور" },
    { id: "b", name: "טל" },
  ];
  expect(namesOf({ ...withBoth, people })).toBe(
    "\u2068نور\u2069, \u2068טל\u2069",
  );
});

test("the picker says what happens with one more person", () => {
  const html = draw(
    make(
      MemoryRouter,
      null,
      make(NewConversation, {
        people: [bo, cy],
        start: async () => ({ ok: false as const, message: "" }),
        onDone: () => {},
        onCancel: () => {},
      }),
    ),
  );
  expect(html).toContain(
    "With one more person, a new conversation begins, and the earlier messages stay where they are.",
  );
});

test("an empty group closes and reopens with its original members", async () => {
  const { emptyConversation } = await import("./direct");
  const empty = { id: "3", people: [bo, cy], closed: false };
  const closed = emptyConversation(empty, [bo, { id: "d", name: "Cy" }]);
  expect(closed.closed).toBe(true);
  expect(closed.people).toEqual([bo, cy]);
  expect(emptyConversation(empty, [bo, cy])).toEqual(empty);
});

test("groups differ in the menu, even when two people share a name", () => {
  const conversations = [
    withBoth,
    { ...withBoth, id: "3", people: [bo, cy, { id: "d", name: "Cy" }] },
  ];
  const menu = draw(
    make(
      MemoryRouter,
      null,
      make(DirectLinks, { base: "/w/1", outbox, conversations, places: [] }),
    ),
  );
  expect(menu).toMatch(/w-sign-group[^>]*>2<.*Bo, Cy</);
  expect(menu).toMatch(/w-sign-group[^>]*>3<.*Bo, Cy, Cy</);
});
