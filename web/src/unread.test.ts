import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Message } from "./messages";
import {
  createMarks,
  createUnread,
  findPlace,
  firstNew,
  mentionsYou,
  readUpTo,
  type UnreadPlace,
} from "./unread";

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

const place = (change: Partial<UnreadPlace> = {}): UnreadPlace => ({
  channelId: "c",
  readTo: 3,
  first: 5,
  newest: 9,
  ...change,
});
const message = (number: number, change: Partial<Message> = {}): Message => ({
  id: `m${number}`,
  number,
  author: { id: "bo", name: "Bo" },
  text: "x",
  sentAt: "2027-01-02T09:12:00Z",
  ...change,
});
const mine = { author: { id: "me", name: "Me" } };
const list = (messages: Message[], earlier = false) => ({
  ok: true as const,
  messages,
  earlier,
});

/** A store whose requests are answered by hand. */
function setup() {
  const asked: string[] = [];
  const answers: ((result: { ok: boolean }) => void)[] = [];
  let open = true;
  const unread = createUnread(
    (where, upTo) => {
      asked.push(`${where.channelId}/${where.threadId ?? "-"} ${upTo}`);
      return new Promise((resolve) => answers.push(resolve));
    },
    () => open,
  );
  const answer = async () => {
    answers.shift()?.({ ok: true });
    await vi.advanceTimersByTimeAsync(1000);
  };
  const fail = async () => {
    answers.shift()?.({ ok: false });
    await vi.advanceTimersByTimeAsync(0);
  };
  const close = () => {
    open = false;
  };
  return { unread, asked, answer, fail, close };
}

test("nothing is known until the state arrives, and one that makes no sense is skipped", () => {
  const { unread } = setup();
  expect(unread.current()).toEqual({ known: false, places: [] });
  const broken = [
    undefined,
    null,
    1,
    {},
    { unread: "x" },
    { unread: [{ channelId: "c" }] },
    { unread: [{ ...place(), threadId: 1 }] },
  ];
  for (const state of broken) unread.apply(state);
  expect(unread.current().known).toBe(false);
  const told = vi.fn();
  unread.subscribe(told);
  unread.apply({ unread: [place()] });
  expect(unread.current()).toEqual({ known: true, places: [place()] });
  expect(told).toHaveBeenCalledTimes(1);
  // The same object until something changes, or React would draw for ever.
  expect(unread.current()).toBe(unread.current());
});

test("the channel and its threads are separate places", () => {
  const inThread = place({ threadId: "t" });
  const places = [inThread, place()];
  expect(findPlace(places, { channelId: "c" })).toBe(places[1]);
  expect(findPlace(places, { channelId: "c", threadId: "t" })).toBe(inThread);
  expect(findPlace(places, { channelId: "c", threadId: "u" })).toBe(undefined);
});

test("reading shows at once, and is sent", () => {
  const { unread, asked } = setup();
  unread.apply({ unread: [place(), place({ threadId: "t" })] });
  unread.read({ channelId: "c" }, 6);
  expect(unread.current().places[0]?.readTo).toBe(6);
  unread.read({ channelId: "c", threadId: "t" }, 9);
  expect(unread.current().places).toHaveLength(1);
  expect(asked).toEqual(["c/- 6", "c/t 9"]);
  unread.read({ channelId: "c" }, 5); // never back
  expect(unread.current().places[0]?.readTo).toBe(6);
  expect(asked).toHaveLength(2);
});

test("what is read already isn't sent", () => {
  const { unread, asked } = setup();
  unread.read({ channelId: "c" }, 6); // nothing known yet
  unread.apply({ unread: [] });
  unread.read({ channelId: "c" }, 6);
  expect(asked).toEqual([]);
});

test("marks are sent one after the other, and only the newest of those that wait", async () => {
  const { unread, asked, answer } = setup();
  unread.apply({ unread: [place()] });
  for (const upTo of [5, 6, 7]) unread.read({ channelId: "c" }, upTo);
  expect(asked).toEqual(["c/- 5"]);
  await answer();
  expect(asked).toEqual(["c/- 5", "c/- 7"]);
  await answer();
  expect(asked).toHaveLength(2);
});

test("a mark that waits is sent when the page closes", async () => {
  const { unread, asked, answer } = setup();
  unread.apply({ unread: [place(), place({ threadId: "t" })] });
  unread.read({ channelId: "c", threadId: "t" }, 6);
  unread.read({ channelId: "c" }, 5);
  unread.read({ channelId: "c" }, 7);
  unread.sendWaiting();
  expect(asked).toEqual(["c/t 6", "c/- 5", "c/- 7"]);
  unread.sendWaiting(); // nothing waits any more
  await answer();
  await answer();
  expect(asked).toHaveLength(3); // also if the page comes back
});

test("an old state doesn't bring back what was just read", () => {
  const { unread } = setup();
  unread.apply({ unread: [place()] });
  unread.read({ channelId: "c" }, 9);
  unread.apply({ unread: [place()] }); // it was on its way already
  expect(unread.current().places).toEqual([]);
  unread.apply({ unread: [place({ newest: 12 })] });
  expect(unread.current().places).toEqual([place({ readTo: 9, newest: 12 })]);
});

test("a mark that didn't arrive is sent again, after growing pauses", async () => {
  const { unread, asked, fail } = setup();
  unread.apply({ unread: [place()] });
  unread.read({ channelId: "c" }, 8);
  unread.read({ channelId: "c" }, 9);
  const waits: number[] = [];
  for (let tries = 1; tries <= 7; tries++) {
    await fail();
    unread.apply({ unread: [place()] }); // a new state is no reason to hurry
    let seconds = 0;
    while (asked.length === tries && seconds < 100) {
      await vi.advanceTimersByTimeAsync(1000);
      seconds++;
    }
    waits.push(seconds);
  }
  expect(asked.slice(0, 3)).toEqual(["c/- 8", "c/- 9", "c/- 9"]);
  expect(waits).toEqual([2, 4, 8, 16, 30, 30, 30]);
});

test("after a good answer, the pauses are short again", async () => {
  const { unread, asked, answer, fail } = setup();
  unread.apply({ unread: [place()] });
  unread.read({ channelId: "c" }, 6);
  await fail();
  await vi.advanceTimersByTimeAsync(2000);
  unread.read({ channelId: "c" }, 7); // while 6 is on its way again
  await answer();
  expect(asked).toEqual(["c/- 6", "c/- 6", "c/- 7"]);
  await fail();
  await vi.advanceTimersByTimeAsync(2000);
  expect(asked).toEqual(["c/- 6", "c/- 6", "c/- 7", "c/- 7"]);
});

test("a mark that didn't arrive is sent when the page closes", async () => {
  const { unread, asked, fail } = setup();
  unread.apply({ unread: [place()] });
  unread.read({ channelId: "c" }, 9);
  await fail();
  unread.sendWaiting();
  expect(asked).toEqual(["c/- 9", "c/- 9"]);
});

test("nothing is tried again if the server knows it, or the place is gone", async () => {
  for (const later of [[place({ readTo: 9, newest: 12 })], []]) {
    const { unread, asked, fail } = setup();
    unread.apply({ unread: [place()] });
    unread.read({ channelId: "c" }, 9);
    await fail();
    unread.apply({ unread: later }); // read on another device, or left the channel
    unread.sendWaiting();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(asked).toEqual(["c/- 9"]);
  }
});

test("nothing is sent once the reader is gone, or the next person would have read it", async () => {
  const { unread, asked, answer, fail, close } = setup();
  unread.apply({ unread: [place(), place({ threadId: "t" })] });
  unread.read({ channelId: "c" }, 5);
  unread.read({ channelId: "c" }, 6);
  unread.read({ channelId: "c", threadId: "t" }, 6);
  close();
  await answer();
  await fail();
  await vi.advanceTimersByTimeAsync(60_000);
  unread.sendWaiting();
  unread.read({ channelId: "c" }, 9);
  expect(asked).toEqual(["c/- 5", "c/t 6"]);
});

test("the first new message is somebody else's, and still there", () => {
  const messages = [
    message(3),
    message(4, mine),
    message(5, { deleted: true }),
    message(6),
    message(7),
  ];
  expect(firstNew(list(messages), place(), "me")).toEqual({
    number: 6,
    missing: false,
  });
  // Not here yet: the state was faster than the message.
  expect(firstNew(list([message(3)]), place(), "me")).toEqual({
    number: undefined,
    missing: false,
  });
});

test('a quiet line such as "Cy joined" isn\'t new, and needs nobody to see it', () => {
  // The server says that 5 is the oldest new one, so 4 doesn't count.
  const messages = list([
    message(4, { notice: true, text: "Cy joined" }),
    message(5),
  ]);
  expect(firstNew(messages, place(), "me").number).toBe(5);
  expect(readUpTo(messages, place(), "me", new Set([5]))).toBe(5);
});

test("the page knows when the first new message isn't loaded", () => {
  const later = [message(7), message(8)];
  const missing = { number: 5, missing: true };
  expect(firstNew(list(later, true), place(), "me")).toEqual(missing);
  expect(firstNew(list([], true), place(), "me")).toEqual(missing);
  expect(firstNew(list(later), place(), "me").missing).toBe(false); // that's all there is
  const exact = [message(5), message(6)];
  expect(firstNew(list(exact, true), place(), "me").missing).toBe(false);
  // Read past the first one, and then a gap, such as after a lost connection.
  const past = place({ readTo: 6 });
  expect(firstNew(list(later, true), past, "me")).toEqual({
    number: 7,
    missing: true,
  });
  const joined = [message(6), message(8)];
  expect(firstNew(list(joined, true), past, "me")).toEqual({
    number: 8,
    missing: false,
  });
});

test("only an unbroken run of seen messages counts as read", () => {
  const messages = [4, 5, 6, 7, 8].map((n) => message(n));
  const upTo = (seen: number[], more = list(messages)) =>
    readUpTo(more, place(), "me", new Set(seen));
  expect(upTo([])).toBe(3);
  expect(upTo([4, 5])).toBe(5);
  expect(upTo([4, 5, 7, 8])).toBe(5);
  expect(upTo([7, 8])).toBe(3);
  expect(upTo([4, 5, 6, 7, 8])).toBe(8);
  // What the person wrote, and what is deleted, needs nobody to see it.
  const mixed = [
    message(4, mine),
    message(5),
    message(6, { deleted: true }),
    message(7),
    message(8, mine),
  ];
  expect(upTo([5, 7], list(mixed))).toBe(7);
  // Nobody has seen what isn't loaded.
  expect(upTo([7, 8], list([message(7), message(8)], true))).toBe(3);
});

test("the server gets the number, for a channel or a thread", async () => {
  const requests: string[] = [];
  const answer = vi.fn(async (request: Request) => {
    const path = new URL(request.url).pathname;
    requests.push(`${request.method} ${path} ${await request.text()}`);
    return new Response(null, { status: 204 });
  });
  const send = createMarks(
    "http://test.local",
    "1",
    "me",
    () => {},
    answer as unknown as typeof fetch,
  );
  expect(await send({ channelId: "c" }, 7)).toEqual({ ok: true });
  expect(await send({ channelId: "c", threadId: "t" }, 8)).toEqual({
    ok: true,
  });
  const start = "PUT /api/v1/workspaces/1/channels/c";
  // The server refuses it if someone else is signed in by now.
  for (const [request] of answer.mock.calls)
    expect(request.headers.get("Workbench-Account")).toBe("me");
  // The browser finishes the request, even if the page closes.
  expect(answer.mock.calls.every(([request]) => request.keepalive)).toBe(true);
  expect(requests).toEqual([
    `${start}/read {"upTo":7}`,
    `${start}/messages/t/read {"upTo":8}`,
  ]);
  answer.mockRejectedValueOnce(new Error("no network"));
  expect((await send({ channelId: "c" }, 7)).ok).toBe(false);
});

test("an answer to the person's own question is new for them", () => {
  const answer = { agent: { id: "a", name: "Claude" } } as Message["answer"];
  const history = {
    ok: true as const,
    earlier: false,
    messages: [message(5, mine), message(6, { ...mine, answer })],
  };
  expect(firstNew(history, place({ newest: 6 }), "me").number).toBe(6);
});

test("a mention counts until the person has read that far", () => {
  expect(mentionsYou(place())).toBe(false);
  expect(mentionsYou(place({ readTo: 5, mention: 6 }))).toBe(true);
  expect(mentionsYou(place({ readTo: 6, mention: 6 }))).toBe(false);
});

test("waking hides unread places without losing the local reading position", () => {
  const { unread } = setup();
  const state = { unread: [place()] };
  unread.apply(state);
  unread.read(place(), 7);
  unread.stale();
  expect(unread.current()).toEqual({ known: false, places: [] });
  unread.apply(state);
  expect(unread.current().places).toEqual([place({ readTo: 7 })]);
});
