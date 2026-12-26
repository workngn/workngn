import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { createAnswer } from "./answer";
import { createLive } from "./live";
import {
  addEarlier,
  applyChannelNews,
  createMessages,
  editMessage,
  type History,
  type HistoryResult,
  type Message,
  refresh,
} from "./messages";
import { createOutbox } from "./outbox";
import { createTickets } from "./tickets";
import { createMarks, createUnread } from "./unread";

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

const tick = (ms = 0) => vi.advanceTimersByTimeAsync(ms);
const place = { channelId: "c" };
const message = (number: number, text = "Hello"): Message => ({
  id: `m${number}`,
  number,
  text,
  author: { id: "a", name: "Ana" },
  sentAt: "2026-04-01T10:00:00Z",
});
const page = (...messages: Message[]): History => ({
  ok: true,
  messages,
  earlier: false,
});

/** Let the server do the work separately from delivering its answer. */
function server() {
  const requests: Request[] = [];
  const replies: {
    answer: (response: Response) => void;
    lose: () => void;
  }[] = [];
  const fetchFn = ((request: Request) =>
    new Promise<Response>((answer, reject) => {
      requests.push(request);
      replies.push({
        answer,
        lose: () => reject(new TypeError("Connection lost")),
      });
    })) as typeof fetch;
  const args = ["https://example.com", "w", "a", vi.fn(), fetchFn] as const;
  async function receive(index: number) {
    await tick();
    const request = requests[index];
    const reply = replies[index];
    if (!request || !reply) throw new Error(`Missing request ${index}`);
    return {
      request,
      lose: reply.lose,
      send: (data: unknown, status = 200) =>
        reply.answer(Response.json(data, { status })),
      half: (data: unknown, status = 200) =>
        reply.answer(
          new Response(JSON.stringify(data).slice(0, -1), { status }),
        ),
      done: () => reply.answer(new Response(null, { status: 204 })),
    };
  }
  return {
    requests,
    receive,
    messages: createMessages(...args),
    tickets: createTickets(...args),
    mark: createMarks(...args),
  };
}

test("a lost answer retries the same message once, even when the next body breaks off", async () => {
  const { messages, receive, requests } = server();
  const box = createOutbox(messages.send, () => true);
  const saved = new Map<string, Message>();
  const check = vi.fn();
  box.onSent(check);
  box.add(place, "Lunch?");
  for (const index of [0, 1]) {
    const reply = await receive(index);
    const { id, text } = await reply.request.json();
    if (!saved.has(id)) saved.set(id, { ...message(1, text), id });
    if (!index) {
      reply.lose();
      await tick();
      expect(box.entries()).toMatchObject([{ id, waits: true }]);
      await tick(2000);
    } else reply.half(saved.get(id), 201);
  }
  await tick();
  expect(saved.size).toBe(1);
  expect(check).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(place));
  expect(box.entries()).toEqual([]);
  const load = messages.list("c");
  (await receive(2)).send(page(...saved.values()));
  expect(await load).toEqual(page(...saved.values()));
  await tick(20000);
  expect(requests).toHaveLength(3);
});

class Socket {
  static open = new Set<Socket>();
  static count = 0;
  onmessage?: (event: { data: string }) => void;
  onclose?: (event: { code: number }) => void;
  constructor(readonly url: string) {
    Socket.open.add(this);
    Socket.count++;
  }
  close() {
    Socket.open.delete(this);
  }
  say(update: object) {
    this.onmessage?.({ data: JSON.stringify(update) });
  }
}

function connect() {
  Socket.count = 0;
  Socket.open.clear();
  const live = createLive(
    "https://example.com",
    "w",
    "a",
    vi.fn(),
    Socket as unknown as typeof WebSocket,
  );
  const stop = live.start();
  const current = () => {
    expect(Socket.open.size).toBe(1);
    const [socket] = Socket.open;
    if (!socket) throw new Error("No connection");
    return socket;
  };
  current().say({ kind: "ready", number: 1 });
  return { live, current, stop };
}

test("a late edit answer cannot undo the newer correction", async () => {
  const { messages, receive, requests } = server();
  const { live, current, stop } = connect();
  let history = page(message(1));
  live.subscribe((news) => {
    if ("channelId" in news) history = applyChannelNews(history, news);
  });
  const edit = messages.edit("c", "m1", "Lunch", "Hello");
  const reply = await receive(0);
  expect(await reply.request.json()).toEqual({
    text: "Lunch",
    textFrom: "Hello",
  });
  const first = { ...message(1, "Lunch"), editedAt: "2026-04-01T10:01:00Z" };
  const last = { ...first, text: "Lunch?", editedAt: "2026-04-01T10:02:00Z" };
  const change = (number: number, message: Message) =>
    current().say({ kind: "message_changed", number, message, ...place });
  change(2, first);
  change(3, last);
  await tick(10000);
  reply.send(first);
  const result = await edit;
  if (!result.ok) throw new Error(result.message);
  history = editMessage(history, result.message);
  expect(history).toEqual(page(last));
  current().onclose?.({ code: 1006 });
  live.check();
  expect(current().url).toContain("after=3");
  expect(requests).toHaveLength(1);
  stop();
});

test.each(["lost", "half"])(
  "a ticket change with a %s reply isn't a refusal, but a real refusal is one",
  async (fault) => {
    const { tickets, receive } = server();
    const change = tickets.change("t", { status: "done" });
    const reply = await receive(0);
    if (fault === "lost") reply.lose();
    else reply.half({ id: "t", status: "done" });
    expect(await change).toMatchObject({ ok: false, unreachable: true });

    const refused = tickets.change("t", { status: "done" });
    (await receive(1)).send({ code: "forbidden", message: "Not yours." }, 403);
    expect(await refused).toEqual({ ok: false, message: "Not yours." });
  },
);

test("only the third channel shows when the first two answer afterwards", async () => {
  const { messages, receive } = server();
  const view = createAnswer<HistoryResult>(
    (result) => !result.ok,
    (_, next) => next,
  );
  async function open(channel: string) {
    const ticket = view.ask();
    return view.take(ticket, await messages.list(channel));
  }
  const channels = ["a", "b", "c"];
  const loads = channels.map(open);
  for (const i of [2, 0, 1]) {
    const reply = await receive(i);
    expect(reply.request.url.endsWith(`/${channels[i]}/messages`)).toBe(true);
    reply.send(page(message(i)));
    expect(await loads[i]).toBe(i === 2 ? "good" : "too late");
    expect(view.shown()).toEqual(page(message(2)));
  }
});

test("loading older messages keeps a live edit and a new arrival exactly once", async () => {
  const { messages, receive } = server();
  let shown = { ...page(message(2)), earlier: true };
  const loading = messages.list("c", 2);
  const reply = await receive(0);
  expect(reply.request.url).toContain("before=2");
  const corrected = message(1, "Later");
  const sent = { kind: "sent", ...place, message: message(3) } as const;
  const news = [
    sent,
    sent,
    { kind: "changed", ...place, message: corrected },
  ] as const;
  for (const item of news) shown = applyChannelNews(shown, item);
  reply.send(page(message(1)));
  const older = await loading;
  if (!older.ok) throw new Error(older.message);
  expect(addEarlier(shown, 2, older, news)).toEqual(
    page(corrected, message(2), message(3)),
  );
});

test("a read mark confirmed live survives a lost reply and delayed state", async () => {
  const { mark, receive, requests } = server();
  const unread = createUnread(mark, () => true);
  const old = { unread: [{ ...place, readTo: 0, first: 1, newest: 2 }] };
  unread.apply(old);
  unread.read(place, 2);
  const reply = await receive(0);
  expect(await reply.request.json()).toEqual({ upTo: 2 });
  unread.apply(old);
  expect(unread.current().places).toEqual([]);
  unread.apply({ unread: [] });
  reply.lose();
  await tick(20000);
  expect(requests).toHaveLength(1);
  expect(unread.current()).toEqual({ known: true, places: [] });
});

test("a hundred reconnects keep one socket, one timer and one reload per return", async () => {
  const { live, current, stop } = connect();
  const { messages, requests, receive } = server();
  const view = createAnswer<History>(() => false, refresh);
  view.take(view.ask(), page());
  const leave = live.subscribe((news) => {
    if (news.kind === "back") void messages.list("c");
    if ("channelId" in news)
      view.change((old) => old && applyChannelNews(old, news));
  });
  for (let i = 0; i < 100; i++) {
    const old = current();
    old.onclose?.({ code: 1006 });
    await tick(1000);
    expect(old.onmessage).toBeNull();
    expect(old.onclose).toBeNull();
    expect(Socket.count).toBe(i + 2);
    current().say({ kind: "ready", number: i + 1 });
    const sent = {
      kind: "message_sent",
      number: i + 2,
      ...place,
      message: message(i + 2),
    };
    current().say(sent);
    current().say(sent);
    (await receive(i)).send(page());
    await tick();
    expect(requests).toHaveLength(i + 1);
    expect(view.shown()?.messages).toHaveLength(i + 1);
    expect(vi.getTimerCount()).toBe(1);
  }
  leave();
  stop();
  await tick(120000);
  expect(Socket.open.size).toBe(0);
  expect(vi.getTimerCount()).toBe(0);
});
