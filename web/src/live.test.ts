import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { createLive, type News } from "./live";

/** Pretends to be the browser's WebSocket. */
class FakeSocket {
  static all: FakeSocket[] = [];
  onmessage: ((event: { data: unknown }) => void) | null = null;
  onclose: ((event: { code: number }) => void) | null = null;
  closed = false;
  constructor(readonly url: string) {
    FakeSocket.all.push(this);
  }
  close() {
    this.closed = true;
  }
  say(update: object) {
    this.onmessage?.({ data: JSON.stringify(update) });
  }
}

const message = {
  id: "m",
  number: 8,
  author: { id: "1", name: "Ana" },
  text: "Hi",
  sentAt: "2027-01-02T09:12:00Z",
};
const newest = () => FakeSocket.all.at(-1) as FakeSocket;

function setup() {
  const news: News[] = [];
  const onSignedOut = vi.fn();
  const live = createLive(
    "http://test.local",
    "w1",
    "ana 1",
    onSignedOut,
    FakeSocket as unknown as typeof WebSocket,
  );
  live.subscribe((item) => news.push(item));
  const stop = live.start();
  /** Returns the news since the last look. */
  const fresh = () => news.splice(0);
  return { live, stop, fresh, onSignedOut };
}

beforeEach(() => {
  FakeSocket.all = [];
  vi.useFakeTimers();
  vi.spyOn(Math, "random").mockReturnValue(1); // always the longest pause
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

test("each update becomes news for the page", () => {
  const { fresh } = setup();
  expect(newest().url).toBe(
    "ws://test.local/api/v1/workspaces/w1/live?account=ana+1",
  );
  newest().say({ kind: "ready", number: 7, reload: true });
  expect(fresh()).toEqual([{ kind: "reload" }]);
  const where = { channelId: "c", messageId: "m" };
  newest().say({ kind: "message_sent", number: 8, ...where, message });
  newest().say({ kind: "message_changed", number: 9, ...where, message });
  newest().say({ kind: "message_deleted", number: 10, ...where });
  newest().say({ kind: "channels_changed", number: 11, channelId: "c" });
  newest().say({ kind: "workspace_changed", number: 12 });
  newest().say({ kind: "members_changed", number: 13 });
  newest().say({ kind: "computers_changed", number: 14 });
  newest().say({ kind: "projects_changed", number: 15, channelId: "c" });
  newest().say({ kind: "ai_changed", number: 16 });
  newest().say({ kind: "tickets_changed", number: 17, channelId: "c" });
  newest().say({ kind: "agents_changed", number: 18 });
  newest().say({ kind: "skills_changed", number: 19 });
  newest().say({ kind: "connected_tools_changed", number: 20 });
  newest().say({ kind: "alive", number: 20 });
  expect(fresh()).toEqual([
    { kind: "sent", channelId: "c", message },
    { kind: "changed", channelId: "c", message },
    { kind: "deleted", channelId: "c", messageId: "m" },
    { kind: "channels" },
    { kind: "workspace" },
    { kind: "members" },
    { kind: "computers" },
    { kind: "projects" },
    { kind: "ai" },
    { kind: "tickets", home: "c" },
    { kind: "agents" },
    { kind: "skills" },
    { kind: "tools" },
  ]);
});

test("a deleted message that still has replies comes along", () => {
  const { fresh } = setup();
  const where = { channelId: "c", messageId: "m" };
  const deleted = { ...message, text: "", deleted: true };
  newest().say({ kind: "ready", number: 7 });
  newest().say({
    kind: "message_deleted",
    number: 8,
    ...where,
    message: deleted,
  });
  newest().say({ kind: "message_deleted", number: 9, ...where });
  newest().say({ kind: "message_deleted", number: 10, ...where, message: {} });
  // toStrictEqual, because without a message there must be no empty field either
  expect(fresh()).toStrictEqual([
    { kind: "deleted", ...where, message: deleted },
    { kind: "deleted", ...where },
    { kind: "deleted", ...where }, // it can't be read, but the message is gone anyway
  ]);
});

test("a state from before a lost connection is never given as the current one", () => {
  const { live, fresh } = setup();
  newest().say({ kind: "ready", number: 7 });
  newest().say({ kind: "own_state", number: 7, state: 1 });
  newest().onclose?.({ code: 1006 });
  vi.advanceTimersByTime(1000);
  newest().say({ kind: "ready", number: 7 }); // the server can't load the state yet
  const late: News[] = [];
  live.subscribe((item) => late.push(item));
  expect(late).toEqual([]);
  newest().say({ kind: "own_state", number: 7, state: 2 });
  expect(late).toEqual([{ kind: "state", state: 2 }]);

  // The server can also ask for a reload while it's connected. Nothing was lost then.
  fresh();
  newest().say({ kind: "ready", number: 20, reload: true });
  expect(fresh()).toEqual([{ kind: "reload" }]);
  const later: News[] = [];
  live.subscribe((item) => later.push(item));
  expect(later).toEqual([{ kind: "state", state: 2 }]);
});

test("updates that make no sense are skipped", () => {
  const { fresh } = setup();
  newest().say({ kind: "ready", number: 7 });
  newest().onmessage?.({ data: "not JSON" });
  newest().say({ kind: "message_sent", number: 8, channelId: "c" });
  newest().say({ kind: "something_new", number: 9 });
  expect(fresh()).toEqual([]);
});

test("a lost connection continues after the last number", () => {
  const { fresh } = setup();
  newest().say({ kind: "ready", number: 7, reload: true });
  newest().say({ kind: "workspace_changed", number: 9 });
  fresh();
  newest().onclose?.({ code: 1006 });
  expect(FakeSocket.all).toHaveLength(1); // not at once
  vi.advanceTimersByTime(1000);
  expect(FakeSocket.all).toHaveLength(2);
  expect(newest().url).toMatch(/\/live\?account=ana\+1&after=9$/);
  newest().say({ kind: "ready", number: 9 });
  expect(fresh()).toEqual([{ kind: "back" }]); // nothing was missed, so nothing loads again
});

test("the page hears each time that a lost connection is back", () => {
  const { fresh } = setup();
  newest().onclose?.({ code: 1006 });
  vi.advanceTimersByTime(1000);
  newest().say({ kind: "ready", number: 7, reload: true });
  // It was never there before, so it can't be back.
  expect(fresh()).toEqual([{ kind: "refused" }, { kind: "reload" }]);
  for (const reload of [undefined, true]) {
    newest().onclose?.({ code: 1006 });
    vi.advanceTimersByTime(1000);
    expect(fresh()).toEqual([]); // not before it's ready
    newest().say({ kind: "ready", number: 7, reload });
    newest().say({ kind: "alive", number: 7 });
    expect(fresh()).toEqual(
      reload ? [{ kind: "back" }, { kind: "reload" }] : [{ kind: "back" }],
    );
  }
  // The server can also ask for a reload while it's connected. Nothing was lost then.
  newest().say({ kind: "ready", number: 20, reload: true });
  expect(fresh()).toEqual([{ kind: "reload" }]);
});

test("the person's own state reaches the page, also after a lost connection", () => {
  const { fresh } = setup();
  newest().say({ kind: "ready", number: 7 });
  newest().say({ kind: "own_state", number: 7, state: { unread: 1 } });
  newest().say({ kind: "own_state", number: 7, state: { unread: 2 } });
  newest().say({ kind: "own_state", number: 7 }); // makes no sense
  expect(fresh()).toEqual([
    { kind: "state", state: { unread: 1 } },
    { kind: "state", state: { unread: 2 } },
  ]);
  newest().onclose?.({ code: 1006 });
  vi.advanceTimersByTime(1000);
  expect(newest().url).toMatch(/after=7$/); // a state doesn't change the number
  newest().say({ kind: "ready", number: 7 });
  newest().say({ kind: "own_state", number: 7, state: { unread: 5 } });
  expect(fresh()).toEqual([
    { kind: "back" },
    { kind: "state", state: { unread: 5 } },
  ]);
});

test("a part of the page that opens later gets the newest state at once", () => {
  const { live } = setup();
  const early: News[] = [];
  live.subscribe((item) => early.push(item));
  expect(early).toEqual([]); // there is none yet
  newest().say({ kind: "ready", number: 7 });
  newest().say({ kind: "own_state", number: 7, state: { unread: 1 } });
  newest().say({ kind: "own_state", number: 7, state: { unread: 2 } });
  const late: News[] = [];
  live.subscribe((item) => late.push(item));
  expect(late).toEqual([{ kind: "state", state: { unread: 2 } }]);
});

test("the pauses grow while the server is away, and start small again after", () => {
  const { live } = setup();
  const pauses = [];
  for (let n = 0; n < 6; n++) {
    const count = FakeSocket.all.length;
    newest().onclose?.({ code: 1006 });
    let waited = 0;
    while (FakeSocket.all.length === count) {
      vi.advanceTimersByTime(500);
      waited += 500;
    }
    pauses.push(waited);
  }
  expect(pauses).toEqual([1000, 2000, 4000, 8000, 10_000, 10_000]);
  newest().say({ kind: "ready", number: 1 });
  newest().onclose?.({ code: 1006 });
  const count = FakeSocket.all.length;
  vi.advanceTimersByTime(1000);
  expect(FakeSocket.all).toHaveLength(count + 1);

  newest().onclose?.({ code: 1006 });
  live.check(); // the person is back, so don't let them wait
  expect(FakeSocket.all).toHaveLength(count + 2);
  live.check(); // it's already connecting
  expect(FakeSocket.all).toHaveLength(count + 2);
});

test("silence means that the connection is lost", () => {
  setup();
  const first = newest();
  first.say({ kind: "ready", number: 1 });
  vi.advanceTimersByTime(50_000);
  first.say({ kind: "alive", number: 1 });
  vi.advanceTimersByTime(50_000);
  expect(first.closed).toBe(false);
  vi.advanceTimersByTime(12_000);
  expect(first.closed).toBe(true);
  expect(FakeSocket.all).toHaveLength(2);
  first.say({ kind: "workspace_changed", number: 5 }); // too late, it's not ours any more
  newest().onclose?.({ code: 1006 });
  vi.advanceTimersByTime(2000);
  expect(newest().url).toMatch(/after=1$/);
});

test("a computer that slept checks the connection when the person is back", () => {
  const { live } = setup();
  newest().say({ kind: "ready", number: 1 });
  live.check();
  expect(FakeSocket.all).toHaveLength(1);
  vi.setSystemTime(Date.now() + 3_600_000); // timers stand still during sleep
  live.check();
  expect(FakeSocket.all).toHaveLength(2);
});

test("signing out ends it for good", () => {
  const { fresh, onSignedOut } = setup();
  newest().say({ kind: "ready", number: 1 });
  newest().onclose?.({ code: 4401 });
  vi.advanceTimersByTime(120_000);
  expect(onSignedOut).toHaveBeenCalledOnce();
  expect(FakeSocket.all).toHaveLength(1);
  expect(fresh()).toEqual([]);
});

test("a refused connection makes the page look at its workspaces", () => {
  const { fresh } = setup();
  newest().onclose?.({ code: 1006 }); // browsers don't say why it never opened
  expect(fresh()).toEqual([{ kind: "refused" }]);
  vi.advanceTimersByTime(1000);
  newest().say({ kind: "ready", number: 1 });
  newest().onclose?.({ code: 4404 });
  expect(fresh()).toEqual([{ kind: "refused" }]);
});

test("the page hears when updates are late, but not about a short hiccup", () => {
  const { fresh } = setup();
  newest().say({ kind: "ready", number: 1 });
  newest().onclose?.({ code: 1006 });
  vi.advanceTimersByTime(1000);
  newest().say({ kind: "ready", number: 1 });
  vi.advanceTimersByTime(20_000);
  expect(fresh()).toEqual([{ kind: "back" }]);
  newest().onclose?.({ code: 1006 });
  vi.advanceTimersByTime(10_000);
  expect(fresh()).toContainEqual({ kind: "late", late: true });
  newest().say({ kind: "ready", number: 1 });
  expect(fresh()).toEqual([{ kind: "late", late: false }, { kind: "back" }]);
});

test("closing the workspace ends everything", () => {
  const { stop, fresh } = setup();
  const socket = newest();
  stop();
  expect(socket.closed).toBe(true);
  socket.onclose?.({ code: 1006 });
  vi.advanceTimersByTime(120_000);
  expect(FakeSocket.all).toHaveLength(1);
  expect(fresh()).toEqual([]);
});

test("an unreadable message asks the open channel to load again", () => {
  const { live, stop } = setup();
  const missed = vi.fn();
  live.subscribe(() => {}, missed);
  newest().say({ kind: "ready", number: 7 });
  newest().say({
    kind: "message_sent",
    number: 8,
    channelId: "c",
    message: { ...message, sentAt: undefined },
  });
  expect(missed).toHaveBeenCalledWith("c");
  stop();
});

test("fifty pages spread their return when the server stops for an update", () => {
  const pages = Array.from({ length: 50 }, () => setup());
  for (const [i, socket] of [...FakeSocket.all].entries()) {
    socket.say({ kind: "ready", number: 7 });
    vi.mocked(Math.random).mockReturnValue(i / pages.length);
    socket.onclose?.({ code: 1001 });
  }
  const back = [1500, 500, 500, 500].map((time) => {
    const before = FakeSocket.all.length;
    vi.advanceTimersByTime(time);
    return FakeSocket.all.length - before;
  });
  expect(back.reduce((all, one) => all + one)).toBe(50);
  expect(Math.max(...back)).toBeLessThan(15);
  for (const page of pages) page.stop();
});

test("an hour of refused upgrades leaves one warning and paced retries", () => {
  const { fresh, stop } = setup();
  const end = Date.now() + 3_600_000;
  while (Date.now() < end) {
    const before = Date.now();
    const socket = newest();
    socket.onclose?.({ code: 1006 });
    vi.advanceTimersToNextTimer();
    if (newest() === socket) vi.advanceTimersToNextTimer(); // the warning came first
    expect(newest()).not.toBe(socket);
    expect(Date.now() - before).toBeGreaterThanOrEqual(500);
    expect(Date.now() - before).toBeLessThanOrEqual(10_000);
  }
  expect(fresh().filter((item) => item.kind === "late")).toEqual([
    { kind: "late", late: true },
  ]);
  newest().say({ kind: "ready", number: 1 });
  expect(fresh()).toEqual([{ kind: "late", late: false }]);
  stop();
});

test("a sleeping page drops yesterday's count until fresh personal state arrives", () => {
  const { live, fresh, stop } = setup();
  newest().say({ kind: "ready", number: 7 });
  newest().say({ kind: "own_state", number: 7, state: { inbox: { open: 3 } } });
  fresh();
  vi.setSystemTime(Date.now() + 3_600_000);
  live.check();
  expect(fresh()).toEqual([{ kind: "stale" }]);
  const later: News[] = [];
  live.subscribe((item) => later.push(item));
  expect(later).toEqual([]);
  newest().say({ kind: "ready", number: 7 });
  expect(later).toEqual([{ kind: "back" }]);
  const state = { inbox: { open: 0 } };
  newest().say({ kind: "own_state", number: 7, state });
  expect(later.at(-1)).toEqual({ kind: "state", state });
  stop();
});

test("a page without a connection keeps its marks, because it says that news may be late", () => {
  const { fresh, stop } = setup();
  newest().say({ kind: "ready", number: 7 });
  newest().say({ kind: "own_state", number: 7, state: { inbox: { open: 3 } } });
  fresh();
  newest().onclose?.({ code: 1006 });
  vi.advanceTimersByTime(10_000);
  expect(fresh().filter(({ kind }) => kind !== "refused")).toEqual([
    { kind: "late", late: true },
  ]);
  stop();
});
