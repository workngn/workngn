import { expect, test, vi } from "vitest";
import {
  addEarlier,
  addNewest,
  applyChannelNews,
  applyNews,
  changeMessage,
  createMessages,
  deleteMessage,
  editMessage,
  type History,
  type Message,
  newId,
  refresh,
  removeMessage,
  withHeld,
} from "./messages";

import { deleteHeld } from "./useHeld";

const url = "http://test.local";
const unreachable = "The server can't be reached. Try again in a moment.";
const message = (number: number, text = `text ${number}`): Message => ({
  id: `id-${number}`,
  number,
  author: { id: "1", name: "Ana" },
  text,
  sentAt: "2027-01-02T09:12:00Z",
});
const history = (numbers: number[], earlier = false): History => ({
  ok: true,
  messages: numbers.map((number) => message(number)),
  earlier,
});

/** Pretends to be the server: always gives the same reply, and remembers the request. */
function setup(status: number, body?: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    status === 204
      ? new Response(null, { status })
      : Response.json(body, { status }),
  );
  const onSignedOut = vi.fn();
  const api = createMessages(
    url,
    "1",
    "ana-1",
    onSignedOut,
    fetchFn as typeof fetch,
  );
  const sent = async () => {
    const request = fetchFn.mock.calls[0]?.[0] as Request;
    expect(request.headers.get("Workbench-Account")).toBe("ana-1");
    const path = request.url.replace(`${url}/api/v1/workspaces/1/channels`, "");
    return `${request.method} ${path} ${await request.text()}`.trim();
  };
  return { api, sent, onSignedOut };
}

test("reading asks for the newest messages, or the ones before a number", async () => {
  const page = { messages: [message(1)], earlier: true };
  const newest = setup(200, page);
  expect(await newest.api.list("7")).toEqual({ ok: true, ...page });
  expect(await newest.sent()).toBe("GET /7/messages");
  const older = setup(200, page);
  await older.api.list("7", 12);
  expect(await older.sent()).toBe("GET /7/messages?before=12");
});

test("a broken page of messages is not an empty one", async () => {
  const failed = { ok: false, message: unreachable };
  for (const body of [
    {},
    { messages: [] },
    { messages: [{ ...message(1), author: "Ana" }], earlier: false },
    { messages: [{ ...message(1), number: "1" }], earlier: false },
  ]) {
    expect(await setup(200, body).api.list("7")).toEqual(failed);
  }
});

test("sending, editing and deleting", async () => {
  const saved = { ok: true, message: message(1) };
  const send = setup(201, message(1));
  const hi = { channelId: "7", id: "a", text: "Hi" };
  expect(await send.api.send(hi)).toEqual(saved);
  expect(await send.sent()).toBe('POST /7/messages {"id":"a","text":"Hi"}');

  const edit = setup(200, message(1));
  expect(await edit.api.edit("7", "a", "Ho", "Hi")).toEqual(saved);
  expect(await edit.sent()).toBe(
    'PATCH /7/messages/a {"text":"Ho","textFrom":"Hi"}',
  );

  const remove = setup(204);
  expect(await remove.api.remove("7", "a")).toEqual({ ok: true });
  expect(await remove.sent()).toBe("DELETE /7/messages/a");

  const refused = setup(403, { code: "not_yours", message: "Not yours." });
  const no = { ok: false, message: "Not yours." };
  expect(await refused.api.remove("7", "a")).toEqual(no);
  const signedOut = setup(401, { code: "not_signed_in", message: "No." });
  await signedOut.api.send(hi);
  expect(signedOut.onSignedOut).toHaveBeenCalledOnce();
});

test("a thread, replies and following", async () => {
  const answer = {
    first: message(1),
    replies: [message(2)],
    earlier: true,
    following: false,
  };
  const { replies, ...rest } = answer;
  const thread = { ok: true, ...rest, messages: replies };
  const read = setup(200, answer);
  expect(await read.api.thread("7", "a")).toEqual(thread);
  expect(await read.sent()).toBe("GET /7/messages/a/replies");
  const older = setup(200, answer);
  await older.api.thread("7", "a", 12);
  expect(await older.sent()).toBe("GET /7/messages/a/replies?before=12");

  const reply = { channelId: "7", threadId: "a", id: "b", text: "Hi" };
  const send = setup(201, message(2));
  expect(await send.api.send(reply)).toEqual({ ok: true, message: message(2) });
  expect(await send.sent()).toBe(
    'POST /7/messages/a/replies {"id":"b","text":"Hi"}',
  );
  const both = setup(201, message(2));
  await both.api.send({ ...reply, alsoInChannel: true });
  expect(await both.sent()).toBe(
    'POST /7/messages/a/replies {"id":"b","text":"Hi","alsoInChannel":true}',
  );

  const follow = setup(204);
  expect(await follow.api.follow("7", "a", true)).toEqual({ ok: true });
  expect(await follow.sent()).toBe("PUT /7/messages/a/following");
  const stop = setup(204);
  await stop.api.follow("7", "a", false);
  expect(await stop.sent()).toBe("DELETE /7/messages/a/following");
  const gone = setup(404, { code: "not_found", message: "Not found." });
  const no = { ok: false, message: "Not found." };
  expect(await gone.api.follow("7", "a", true)).toEqual(no);
  expect(await gone.api.thread("7", "a")).toEqual({ ...no, refused: true });
});

test("only a request without any answer says that the server can't be reached", async () => {
  const lost = createMessages(url, "1", "ana-1", vi.fn(), async () => {
    throw new TypeError("No connection");
  });
  for (const answer of [await lost.list("7"), await lost.thread("7", "a")])
    expect(answer).toMatchObject({ ok: false, unreachable: true });
  for (const [status, more] of [
    [500, {}],
    [502, {}],
    [403, { refused: true }],
    [404, { refused: true }],
  ] as const) {
    const { api } = setup(status, { code: "x", message: "No." });
    expect(await api.list("7")).toEqual({ ok: false, message: "No.", ...more });
  }
});

test("reacting and taking it back", async () => {
  const add = setup(204);
  expect(await add.api.react("7", "a", "👍", true)).toEqual({ ok: true });
  expect(await add.sent()).toBe("PUT /7/messages/a/reactions/%F0%9F%91%8D");
  const back = setup(204);
  expect(await back.api.react("7", "a", "#️⃣", false)).toEqual({ ok: true });
  expect(await back.sent()).toBe(
    "DELETE /7/messages/a/reactions/%23%EF%B8%8F%E2%83%A3",
  );
  const full = setup(409, { code: "too_many_reactions", message: "Too many." });
  const no = { ok: false, message: "Too many." };
  expect(await full.api.react("7", "a", "👍", true)).toEqual(no);
  // Dots and slashes would mean another address.
  for (const text of ["", ".", "..", "/", "👍/", "ok"]) {
    const { api } = setup(204); // says that all went well, if it is asked
    expect(await api.react("7", "a", text, true)).toMatchObject({ ok: false });
  }
});

test("reactions come with a message, and broken ones are refused", async () => {
  const with_ = (reactions: unknown) =>
    setup(200, { messages: [{ ...message(1), reactions }], earlier: false });
  const good = [{ emoji: "👍", people: [{ id: "1", name: "Ana" }] }];
  expect(await with_(good).api.list("7")).toMatchObject({ ok: true });
  for (const bad of [{}, "👍", [null], [{ emoji: "👍" }], [{ people: [] }]]) {
    expect(await with_(bad).api.list("7")).toMatchObject({ ok: false });
  }
  const nameless = [{ emoji: "👍", people: [{ id: "1" }] }];
  expect(await with_(nameless).api.list("7")).toMatchObject({ ok: false });
});

test("a message that was just deleted loses its reactions", () => {
  const reactions = [{ emoji: "👍", people: [{ id: "1", name: "Ana" }] }];
  const old = history([1]);
  old.messages = [{ ...message(1), replyCount: 1, reactions }];
  const [left] = deleteMessage(old, "id-1").messages;
  expect(left).toStrictEqual({
    ...message(1, ""),
    replyCount: 1,
    deleted: true,
  });
});

test("a broken thread is not an empty one", async () => {
  const good = {
    first: message(1),
    replies: [],
    earlier: false,
    following: true,
  };
  for (const broken of [
    { first: undefined },
    { replies: undefined },
    { replies: [{}] },
    { earlier: undefined },
    { following: undefined },
    { first: { ...message(1), replyCount: "2" } },
    { first: { ...message(1), lastReplyAt: 2 } },
    { replies: [{ ...message(2), threadId: 1 }] },
  ])
    expect(
      await setup(200, { ...good, ...broken }).api.thread("7", "a"),
    ).toEqual({ ok: false, message: unreachable });
});

test("IDs are random UUIDs", () => {
  expect(newId()).toMatch(
    /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/,
  );
  expect(newId()).not.toBe(newId());
});

test("looking again keeps the earlier messages, and drops deleted ones", () => {
  const old = history([1, 2, 5, 6, 7], true);
  expect(refresh(old, history([5, 7, 8], true))).toEqual(
    history([1, 2, 5, 7, 8], true),
  );
  expect(refresh(old, history([7], false))).toEqual(history([7], false));
});

test("looking again after a long time never hides a gap", () => {
  expect(refresh(history([1, 2]), history([60, 61], true))).toEqual(
    history([60, 61], true),
  );
});

test("earlier messages go in front, unless the list changed meanwhile", () => {
  const old = history([5, 6], true);
  const page = history([3, 4]);
  expect(addEarlier(old, 5, page)).toEqual(history([3, 4, 5, 6]));
  expect(addEarlier(history([60], true), 5, page)).toEqual(history([60], true));
});

test("news that came while earlier messages were loading counts for them too", () => {
  const news = [
    { kind: "changed", channelId: "7", message: message(3, "new") },
    { kind: "deleted", channelId: "7", messageId: "id-4" },
    { kind: "sent", channelId: "7", message: message(7) },
  ] as const;
  const old = history([5, 6, 7], true);
  expect(addEarlier(old, 5, history([3, 4]), news)).toEqual({
    ...history([]),
    messages: [message(3, "new"), message(5), message(6), message(7)],
  });
});

test("a sent message is added once", () => {
  const old = history([1, 2], true);
  expect(addNewest(old, message(3))).toEqual(history([1, 2, 3], true));
  expect(addNewest(old, message(2, "older version"))).toEqual(old);
  // Number 3 is missing although 4 is there, so it was deleted.
  expect(addNewest(history([1, 4]), message(3))).toEqual(history([1, 4]));
});

test("edited and deleted messages", () => {
  const old = history([1, 2], true);
  const edited = message(1, "new");
  expect(changeMessage(old, edited)).toEqual({
    ...old,
    messages: [edited, message(2)],
  });
  expect(removeMessage(old, "id-1")).toEqual(history([2], true));
});

test("a live message finds its place, also when the answer to a newer own one was faster", () => {
  const news = (number: number) =>
    ({ kind: "sent", channelId: "7", message: message(number) }) as const;
  expect(applyNews(history([1, 3]), news(2))).toEqual(history([1, 2, 3]));
  expect(applyNews(history([]), news(2))).toEqual(history([2]));
  // It belongs to the earlier messages, which aren't loaded.
  expect(applyNews(history([5], true), news(2))).toEqual(history([5], true));
});

test("live news is applied once, also when it comes twice", () => {
  const old = history([1, 2], true);
  const sent = { kind: "sent", channelId: "7", message: message(3) } as const;
  const added = applyNews(old, sent);
  expect(added).toEqual(history([1, 2, 3], true));
  expect(applyNews(added, sent)).toEqual(added);

  const newer = message(2, "new");
  const changed = { ...old, messages: [message(1), newer] };
  for (const kind of ["sent", "changed"] as const) {
    expect(applyNews(old, { kind, channelId: "7", message: newer })).toEqual(
      changed,
    );
  }
  // An edited message that isn't on the page is further up, so it isn't new.
  const elsewhere = { ...message(9), number: 0 };
  expect(
    applyNews(old, { kind: "changed", channelId: "7", message: elsewhere }),
  ).toEqual(old);
  expect(
    applyNews(old, { kind: "deleted", channelId: "7", messageId: "id-2" }),
  ).toEqual(history([1], true));
});

test("a channel leaves out replies, unless they were sent to it too", () => {
  const old = history([1]);
  const reply = { ...message(2), threadId: "id-1" };
  const news = (one: Message) =>
    ({ kind: "sent", channelId: "7", message: one }) as const;
  expect(applyChannelNews(old, news(reply))).toBe(old);
  const both = { ...reply, alsoInChannel: true };
  expect(applyChannelNews(old, news(both)).messages).toEqual([
    message(1),
    both,
  ]);
  expect(applyChannelNews(old, news(message(2)))).toEqual(history([1, 2]));
});

test("a deleted message with replies keeps its place", () => {
  const old = history([1, 2]);
  const gone = { ...message(1, ""), deleted: true, replyCount: 1 };
  const news = { kind: "deleted", channelId: "7", messageId: "id-1" } as const;
  const kept = { ...old, messages: [gone, message(2)] };
  expect(applyNews(old, { ...news, message: gone })).toEqual(kept);
  expect(applyNews(kept, { ...news, message: gone })).toEqual(kept);
  // Later, its last reply is deleted too.
  expect(applyNews(kept, news)).toEqual(history([2]));
  // It doesn't belong to the earlier messages that are just loading.
  expect(
    addEarlier(history([5], true), 5, history([3]), [
      { ...news, message: gone },
    ]),
  ).toEqual(history([3, 5]));
});

test("a message that Bo removed comes back when it turns out to have replies", () => {
  // He deleted it before a new reply reached his page.
  const gone = { ...message(2, ""), deleted: true, replyCount: 1 };
  const kept = { ...history([1]), messages: [message(1), gone, message(3)] };
  const deleted = {
    kind: "deleted",
    channelId: "7",
    messageId: gone.id,
    message: gone,
  } as const;
  const changed = { kind: "changed", channelId: "7", message: gone } as const;
  expect(applyChannelNews(history([1, 3]), deleted)).toEqual(kept);
  expect(applyChannelNews(history([1, 3]), changed)).toEqual(kept);
  expect(applyChannelNews(kept, deleted)).toEqual(kept);
  // One further up isn't loaded yet, and an ordinary change adds nothing.
  const newer = history([3], true);
  expect(applyChannelNews(newer, deleted)).toEqual(newer);
  const edited = { ...changed, message: message(2, "new") };
  expect(applyChannelNews(history([1, 3]), edited)).toEqual(history([1, 3]));
});

test("the answer to an own change doesn't bring back an old number of replies", () => {
  const now = { ...message(1), replyCount: 3 };
  const old = { ...history([]), messages: [now, message(2)] };
  const editedAt = "2027-01-02T10:00:00Z";
  const answer = { ...message(1, "new"), editedAt, replyCount: 2 };
  expect(editMessage(old, answer).messages[0]).toEqual({
    ...now,
    text: "new",
    editedAt,
  });
  expect(deleteMessage(old, "id-1").messages).toEqual([
    { ...now, text: "", deleted: true },
    message(2),
  ]);
  expect(deleteMessage(old, "id-2").messages).toEqual([now]);
});

test("a late answer to an edit brings nothing back", () => {
  const at = (editedAt: string, text: string) => ({
    ...message(1, text),
    editedAt,
  });
  const newest = at("2027-01-02T10:00:00.5Z", "newest");
  const older = at("2027-01-02T10:00:00Z", "older");
  const shows = (one: Message) => ({ ...history([]), messages: [one] });
  expect(editMessage(shows(newest), older).messages).toEqual([newest]);
  expect(editMessage(shows(older), newest).messages).toEqual([newest]);
  const gone = { ...message(1, ""), deleted: true, replyCount: 1 };
  expect(editMessage(shows(gone), older).messages).toEqual([gone]);
});

test("deleting the first loaded message during an edit isn't a gap in history", () => {
  const old = history([2, 3], true);
  const next = applyChannelNews(old, {
    kind: "deleted",
    channelId: "7",
    messageId: "id-2",
  });
  const held = deleteHeld([message(2)], "id-2");
  expect(withHeld(next, held).messages).toEqual([
    { ...message(2, ""), deleted: true },
    message(3),
  ]);
});

test("a message that someone is changing keeps its place after it was deleted", () => {
  const deleted = { ...message(2, ""), deleted: true };
  const kept = withHeld(history([1, 3]), [message(2)]);
  expect(kept.messages).toEqual([message(1), deleted, message(3)]);
  const same = history([1, 2]);
  expect(withHeld(same, [message(2)])).toBe(same);
  // This one is only further up than what is loaded.
  expect(withHeld(history([3], true), [message(2)]).messages).toEqual([
    message(2),
    message(3),
  ]);
});

test("a message that was deleted while the page was away arrives as deleted", () => {
  // The server sends old news with the message as it is now.
  const gone = { ...message(2, ""), deleted: true, replyCount: 1 };
  const sent = { kind: "sent", channelId: "7", message: gone } as const;
  const shown = applyChannelNews(history([1]), sent);
  expect(shown.messages).toEqual([message(1), gone]);
  // The news about deleting it comes next, and changes nothing more.
  const deleted = {
    kind: "deleted",
    channelId: "7",
    messageId: gone.id,
    message: gone,
  } as const;
  expect(applyChannelNews(shown, deleted)).toEqual(shown);
});

test("who couldn't be told stays there, whichever comes first", () => {
  const unreached = [{ id: "4", name: "Cy" }];
  const sent = { ...message(2), unreached }; // the server's reply to the writer
  const echo = { kind: "sent", channelId: "7", message: message(2) } as const; // the same for everyone
  const both = { ...history([1]), messages: [message(1), sent] };
  expect(applyNews(addNewest(history([1]), sent), echo)).toEqual(both);
  expect(addNewest(applyNews(history([1]), echo), sent)).toEqual(both);
});

test("success without a readable message never asks the outbox to retry", async () => {
  const entry = { channelId: "7", id: "a", text: "Hi" };
  const api = setup(201, { ...message(1), sentAt: undefined }).api;
  expect(await api.send(entry)).toEqual({ ok: true, message: undefined });
  const broken = createMessages(
    url,
    "1",
    "ana",
    () => {},
    async () => new Response("{", { status: 201 }),
  );
  expect(await broken.send({ ...entry, threadId: "b" })).toEqual({
    ok: true,
    message: undefined,
  });
});

test.each(["<p>Welcome on board</p>", '{"online": false}'])(
  "an answer of another network isn't a yes to a message: %s",
  async (body) => {
    const api = createMessages(
      url,
      "1",
      "ana",
      () => {},
      async () => new Response(body),
    );
    const entry = { channelId: "7", id: "a", text: "Hi" };
    expect(await api.send(entry)).toMatchObject({
      ok: false,
      unreachable: true,
    });
  },
);

test("a proxy startup page leaves the message queued", async () => {
  const api = createMessages(
    url,
    "1",
    "ana",
    vi.fn(),
    async () =>
      new Response("<h1>Starting</h1>", {
        status: 503,
        headers: { "Content-Type": "text/html" },
      }),
  );
  expect(await api.send({ channelId: "7", id: "a", text: "Hi" })).toMatchObject(
    {
      ok: false,
      unreachable: true,
      message: expect.stringContaining("still be starting"),
    },
  );
});

test("a message that a proxy refuses doesn't wait for the server", async () => {
  const api = createMessages(
    url,
    "1",
    "ana",
    vi.fn(),
    async () =>
      new Response("<h1>Blocked</h1>", {
        status: 403,
        headers: { "Content-Type": "text/html" },
      }),
  );
  const result = await api.send({ channelId: "7", id: "a", text: "Hi" });
  expect(result).toEqual({
    ok: false,
    message: expect.stringContaining("in front of the server refused this"),
  });
});
