import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, test, vi } from "vitest";
import { conversationDay } from "./directList";
import { createLive, type Live } from "./live";
import { addNewest, applyChannelNews, type History } from "./messages";
import { createOutbox, type Outbox } from "./outbox";
import { sentWhen } from "./sentWhen";
import { useLocalDay } from "./useCalendar";
import { useMessages } from "./useMessages";

const stop: (() => void)[] = [];
const refs: { current: unknown }[] = [];
const days = new Set<string>();
let shown: History;
vi.mock("./useAnswer", () => ({
  useAnswer: () => [
    shown,
    (change: (old: History) => History) => {
      shown = change(shown);
    },
    vi.fn(),
  ],
}));
vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return {
    ...react,
    useEffect(effect: () => (() => void) | undefined) {
      const cleanup = effect();
      if (cleanup) stop.push(cleanup);
    },
    useRef(value: unknown) {
      const ref = react.useRef(value);
      refs.push(ref);
      return ref;
    },
    useSyncExternalStore(
      subscribe: (notify: () => void) => () => void,
      read: () => unknown,
    ) {
      stop.push(
        subscribe(() => {
          const value = read();
          if (typeof value === "string") days.add(value);
        }),
      );
      return read();
    },
  };
});

afterEach(() => {
  for (const end of stop.splice(0)) end();
  refs.length = 0;
  days.clear();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

let channel: ReturnType<typeof useMessages<History>>;
type Props = { outbox: Outbox; live: Live };
function Channel({ outbox, live }: Props) {
  channel = useMessages<History>(
    {
      place: { channelId: "general" },
      applyNews: applyChannelNews,
      addSent: addNewest,
      load: async () => ({ ok: true, earlier: false, messages: [] }),
    },
    outbox,
    live,
  );
  return null;
}
function Calendar() {
  useLocalDay();
  return null;
}

function openChannel() {
  vi.useFakeTimers({ now: new Date(2026, 11, 20, 8) });
  vi.stubGlobal(
    "document",
    Object.assign(new EventTarget(), { visibilityState: "hidden" }),
  );
  vi.stubGlobal("window", new EventTarget());
  const sockets = new Set<Socket>();
  class Socket {
    onmessage?: (event: { data: string }) => void;
    constructor() {
      sockets.add(this);
    }
    close() {
      sockets.delete(this);
    }
  }
  const live = createLive(
    "http://test.local",
    "w",
    "bo",
    vi.fn(),
    Socket as unknown as typeof WebSocket,
  );
  const send = (update: object) => {
    const [socket] = sockets;
    socket?.onmessage?.({ data: JSON.stringify(update) });
  };
  stop.push(live.start());
  send({ kind: "ready", number: 0 });
  shown = { ok: true, earlier: false, messages: [] };
  const outbox = createOutbox(vi.fn(), () => true);
  renderToStaticMarkup(createElement(Channel, { outbox, live }));
  function arrive(number: number) {
    send({
      kind: "message_sent",
      number,
      channelId: "general",
      message: {
        id: String(number),
        number,
        sentAt: new Date().toISOString(),
        text: "Good morning",
        author: { id: "ana", name: "Ana" },
      },
    });
  }
  return { live, send, sockets, arrive, outbox };
}

test("a hidden channel keeps the newest 500 messages and offers earlier ones", () => {
  const { arrive } = openChannel();
  for (let i = 1; i <= 5000; i++) arrive(i);
  expect(shown.messages.length).toBe(500);
  expect(shown.messages[0]?.number).toBe(4501);
  expect(shown.messages.at(-1)?.number).toBe(5000);
  expect(shown.earlier).toBe(true);
  Object.assign(document, { visibilityState: "visible" });
  arrive(5001);
  expect(shown.messages.length).toBe(501);
  expect(shown.messages[0]?.number).toBe(4501);
});

function show(visibilityState: "visible" | "hidden") {
  Object.assign(document, { visibilityState });
  document.dispatchEvent(new Event("visibilitychange"));
}

test("what somebody was reading stays until 500 newer messages came", () => {
  const { arrive } = openChannel();
  show("visible");
  for (let i = 1; i <= 800; i++) arrive(i); // as if they had loaded earlier ones
  show("hidden");
  for (let i = 801; i <= 1299; i++) arrive(i);
  expect(shown.messages[0]?.number).toBe(1);
  show("visible");
  show("hidden"); // counts from here again
  arrive(1300);
  expect(shown.messages[0]?.number).toBe(1);
  for (let i = 1301; i <= 1799; i++) arrive(i);
  expect(shown.messages[0]?.number).toBe(1300);
  expect(shown.earlier).toBe(true);
});

test("a message that somebody is changing stays, so it isn't loaded again and again", () => {
  const { arrive, outbox } = openChannel();
  arrive(1);
  const [original] = shown.messages;
  if (!original) throw new Error("no message");
  outbox.keepEdit({
    place: { channelId: "general" },
    original,
    seen: original.text,
    text: "Good mor",
    names: [],
  });
  for (let i = 2; i <= 700; i++) arrive(i);
  expect(shown.messages[0]?.number).toBe(1);
  outbox.clearEdits(() => true);
  arrive(701);
  expect(shown.messages.length).toBe(500);
});

test("only pending changes need to remember news, even while loading earlier messages", async () => {
  const { arrive } = openChannel();
  const earlier = channel.loadEarlier(vi.fn());
  const late = vi.fn((old: History) => old);
  const change = channel.change("1", async () => ({ ok: true }), late);
  const other = channel.change(
    "other",
    async () => ({ ok: true }),
    (old) => ({
      ...old,
      earlier: true,
    }),
  );
  for (let i = 1; i <= 100; i++) arrive(i);
  const retained = refs.map(({ current }) => {
    if (current instanceof Map || current instanceof Set) return current.size;
    return Array.isArray(current) ? current.length : 0;
  });
  await Promise.all([change, earlier, other]);
  expect(late).not.toHaveBeenCalled();
  expect(shown.earlier).toBe(true);
  expect(Math.max(...retained)).toBeLessThanOrEqual(1);
});

test("21 mornings share one calendar timer and one live connection", () => {
  const { live, sockets, send, arrive } = openChannel();
  renderToStaticMarkup(createElement(Calendar));
  renderToStaticMarkup(createElement(Calendar));
  for (let day = 1; day <= 21; day++) {
    const yesterday = new Date();
    vi.setSystemTime(new Date(2026, 11, 20 + day, 8));
    document.dispatchEvent(new Event("visibilitychange"));
    window.dispatchEvent(new Event("focus"));
    live.check();
    live.check();
    send({ kind: "ready", number: day - 1 });
    arrive(day);
    expect(sockets.size).toBe(1);
    expect(shown.messages.at(-1)?.number).toBe(day);
    expect(vi.getTimerCount()).toBe(2); // calendar and socket silence
    const now = new Date();
    expect(days.size).toBe(day);
    expect(conversationDay(yesterday, now)).toBe("Yesterday");
    expect(conversationDay(now, now)).toBe(
      now.toLocaleTimeString(undefined, { timeStyle: "short" }),
    );
    expect(sentWhen(yesterday)).toBe(
      yesterday.toLocaleString(undefined, {
        day: "numeric",
        month: "short",
        year:
          yesterday.getFullYear() === now.getFullYear() ? undefined : "numeric",
        hour: "numeric",
        minute: "2-digit",
      }),
    );
  }
  for (const end of stop.splice(0)) end();
  expect(sockets.size).toBe(0);
  expect(vi.getTimerCount()).toBe(0);
});
