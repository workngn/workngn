import { type ComponentProps, createElement } from "react";
import { flushSync } from "react-dom";
import { createRoot } from "react-dom/client";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, test, vi } from "vitest";
import { ChannelMessages } from "./ChannelMessages";
import { FormattedText } from "./FormattedText";
import type { History, Message } from "./messages";
import { createOutbox } from "./outbox";
import { createUnread } from "./unread";
import { useReading } from "./useReading";

const message = (number: number): Message => ({
  id: String(number),
  number,
  text: "Checkout",
  author: { id: "a", name: "Ana" },
  sentAt: "2026-12-27T14:05:00Z",
});
const historyOf = (count: number): History => ({
  ok: true,
  earlier: false,
  messages: Array.from({ length: count }, (_, i) => message(i + 1)),
});

// Let React reconcile consecutive updates. Layout and the contents of each row are tested in the browser.
function mount() {
  const doc = new EventTarget();
  function element(tagName: string) {
    return Object.assign(new EventTarget(), {
      nodeType: 1,
      tagName,
      ownerDocument: doc,
      style: {},
      setAttribute() {},
      appendChild() {},
      removeChild() {},
      querySelector() {
        return null;
      },
    });
  }
  Object.assign(doc, { createElement: element });
  vi.stubGlobal(
    "window",
    Object.assign(new EventTarget(), {
      HTMLIFrameElement: class {},
      setTimeout,
      clearTimeout,
    }),
  );
  vi.stubGlobal("document", doc);
  vi.stubGlobal("getComputedStyle", () => ({ visibility: "hidden" }));
  const root = createRoot(element("DIV") as unknown as HTMLElement, {
    onUncaughtError(error) {
      throw error;
    },
  });
  afterMount = () => root.unmount();
  return (child: React.ReactNode) => flushSync(() => root.render(child));
}
let afterMount: (() => void) | undefined;
afterEach(async () => {
  afterMount?.();
  afterMount = undefined;
  await new Promise((resolve) => setTimeout(resolve, 0));
  vi.unstubAllGlobals();
});

function Reader({
  options,
  show,
}: {
  options: Parameters<typeof useReading>[0];
  show: (bar: React.ReactNode) => void;
}) {
  const result = useReading(options);
  result.list.current = document.createElement("ol");
  show(result.bar);
  return null;
}

function reading(
  history: History,
  atEnd: boolean,
  newest = history.messages.at(-1)?.number,
) {
  const unread = createUnread(vi.fn(), () => false);
  const place = { channelId: "app" };
  unread.apply({
    unread: [
      {
        ...place,
        first: 1,
        newest,
        readTo: 0,
      },
    ],
  });
  const loadEarlier = vi.fn();
  const box = Object.assign(new EventTarget(), {
    clientHeight: 400,
    scrollHeight: 3000,
    scrollTop: atEnd ? 2600 : 0,
  }) as HTMLElement;
  let bar: React.ReactNode;
  mount()(
    createElement(Reader, {
      options: {
        place,
        history,
        me: "b",
        unread,
        box,
        loading: false,
        problem: "",
        hasGap: () => false,
        loadEarlier,
      },
      show: (value) => {
        bar = value;
      },
    }),
  );
  return { loadEarlier, html: renderToStaticMarkup(bar) };
}

test("Cem opens 250 unread messages and starts fetching the missing first page", () => {
  const history = historyOf(250);
  history.messages = history.messages.slice(-50);
  history.earlier = true;
  expect(reading(history, true).loadEarlier).toHaveBeenCalledOnce();
});

test("the newest button counts ten new messages, leaving out Bo's own and a deleted starter", () => {
  const history = historyOf(12);
  history.messages[2] = { ...message(3), author: { id: "b", name: "Bo" } };
  history.messages[4] = { ...message(5), deleted: true };
  expect(reading(history, false).html).toContain("Go to newest (10)");
});

test("a reader who moved is offered a way back without a partial count", () => {
  const history = historyOf(250);
  history.messages = history.messages.slice(-50);
  history.earlier = true;
  const { loadEarlier, html } = reading(history, false);
  expect(loadEarlier).not.toHaveBeenCalled();
  expect(html).toContain("Go to new messages");
  expect(html).toContain("Go to newest</button>");
});

test("a line by the product isn't in the number, but an agent's answer is", () => {
  const history = historyOf(12);
  history.messages[3] = { ...message(4), text: "Cem joined", notice: true };
  history.messages[5] = {
    ...message(6),
    notice: true,
    answer: { agent: { id: "c", name: "Helper" } },
  } as Message;
  expect(reading(history, false).html).toContain("Go to newest (11)");
});

test("somebody with thousands of new messages doesn't wait for all of them", () => {
  const history = historyOf(3000);
  history.messages = history.messages.slice(-500);
  history.earlier = true;
  const { loadEarlier, html } = reading(history, true);
  expect(loadEarlier).not.toHaveBeenCalled();
  expect(html).toContain("Go to new messages");
});

test("a mark ahead of the messages doesn't give a partial total", () => {
  expect(reading(historyOf(9), false, 10).html).toContain(
    "Go to newest</button>",
  );
});

const log = Array.from({ length: 900 }, (_, i) => `error ${i}`).join("\n");
for (const text of [log, ["~~~log", log, "~~~"].join("\n")]) {
  test(`900 lines stay folded and can be copied (${text.startsWith("~") ? "code" : "plain"})`, () => {
    const html = renderToStaticMarkup(
      createElement(FormattedText, { text, me: "b" }),
    );
    expect(html).toContain("<details");
    expect(html).toContain("900 lines");
    expect(html).toContain("Copy text");
    expect(html).toContain(log);
  });
}

test("what somebody wrote around a long log stays in view", () => {
  const text = ["Checkout is down", "~~~log", log, "~~~", "Who can help?"];
  const html = renderToStaticMarkup(
    createElement(FormattedText, { text: text.join("\n"), me: "b" }),
  );
  const [before, rest] = html.split("<details");
  expect(before).toContain("Checkout is down");
  expect(rest).toContain("log (900 lines)");
  expect(rest?.split("</details>")[1]).toContain("Who can help?");
});

let history: History;
const setResult = vi.fn();
vi.mock("./useAnswer", () => ({ useAnswer: () => [history, setResult] }));
vi.mock("./useScrolling", async (load) => ({
  ...(await load<typeof import("./useScrolling")>()),
  StillView: () => null,
  useScrolling: () => vi.fn(),
}));
vi.mock("./PlaceLink", () => ({ useNamedInTexts: () => null }));
const drawn = vi.fn();
vi.mock("./MessageRow", () => ({
  MessageRow: ({ message }: { message: Message }) => {
    drawn(message.id);
    return null;
  },
}));

for (const count of [0, 300]) {
  test(`after ${count} messages only one row draws for an arrival`, () => {
    const draw = mount();
    const props = {
      channelId: "app",
      accountId: "b",
      accountName: "Bo",
      owner: false,
      readOnly: false,
      canWrite: true,
      api: {},
      live: { subscribe: vi.fn() },
      unread: createUnread(vi.fn(), () => false),
      outbox: createOutbox(vi.fn(), () => false),
      children: null,
    } as unknown as ComponentProps<typeof ChannelMessages>;
    const show = () =>
      draw(
        createElement(ChannelMessages, {
          ...props,
          linkToThread: (id) => ({ to: `/t/${id}` }),
        }),
      );
    history = historyOf(count);
    drawn.mockClear();
    show();
    expect(new Set(drawn.mock.calls.map(([id]) => id)).size).toBe(count);
    drawn.mockClear();
    history = {
      ...history,
      messages: [...history.messages, message(count + 1)],
    };
    show();
    expect(drawn).toHaveBeenCalledTimes(1);
    expect(drawn).toHaveBeenCalledWith(String(count + 1));

    drawn.mockClear();
    history = {
      ...history,
      messages: history.messages.map((row) =>
        row.number === 1 ? { ...row, text: "Corrected", replyCount: 2 } : row,
      ),
    };
    show();
    expect(drawn.mock.calls).toEqual([["1"]]);
  });
}
