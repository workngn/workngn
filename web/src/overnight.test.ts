import { createElement, useEffect } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import type { Live } from "./live";
import { TicketRuns } from "./TicketRuns";
import type { Tickets } from "./tickets";
import { useNewMonth } from "./useCalendar";

const changed = vi.fn();
const stop: (() => void)[] = [];
vi.mock("react", async (load) => ({
  ...(await load<typeof import("react")>()),
  useEffect: vi.fn(),
  useSyncExternalStore(
    subscribe: (notify: () => void) => () => void,
    read: () => unknown,
  ) {
    const first = read();
    stop.push(
      subscribe(() => {
        if (read() !== first) changed();
      }),
    );
    return first;
  },
}));
vi.mock("./useAnswer", () => ({
  useAnswer: () => [{ ok: true, runs: [] }],
}));

function watchTicket() {
  renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(TicketRuns, {
        ticketId: "1",
        projectId: "4",
        channelId: "2",
        address: "/tickets/1",
        status: "todo",
        name: "APP-1",
        base: "/",
        home: "2",
        agents: [],
        computers: [],
        accountId: "3",
        api: {} as Tickets,
        live: {} as Live,
      }),
    ),
  );
}

afterEach(() => {
  for (const unsubscribe of stop.splice(0)) unsubscribe();
  vi.mocked(useEffect).mockReset();
  changed.mockClear();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

test("open tickets share one timer and redraw at local midnight", () => {
  vi.useFakeTimers({ now: new Date(2026, 5, 12, 23, 59, 59) });
  vi.stubGlobal("window", new EventTarget());
  vi.stubGlobal("document", new EventTarget());
  watchTicket();
  watchTicket();
  vi.advanceTimersByTime(999);
  expect(changed).not.toHaveBeenCalled();
  vi.advanceTimersByTime(1);
  expect(changed).toHaveBeenCalledTimes(2);
  expect(vi.getTimerCount()).toBe(1);
});

test.each(["focus", "visibilitychange"])(
  "after sleep, %s catches up before the timer runs",
  (event) => {
    vi.useFakeTimers({ now: new Date(2026, 5, 12, 19) });
    vi.stubGlobal("window", new EventTarget());
    vi.stubGlobal("document", new EventTarget());
    watchTicket();
    vi.setSystemTime(new Date(2026, 5, 13, 8));
    const target = event === "focus" ? window : document;
    target.dispatchEvent(new Event(event));
    expect(changed).toHaveBeenCalledOnce();
    expect(vi.getTimerCount()).toBe(1);
  },
);

function Costs(props: {
  current: () => void;
  notice: () => void;
  chosen: () => void;
}) {
  useNewMonth(props.current, "");
  useNewMonth(props.notice);
  useNewMonth(props.chosen, "2026-11");
  return null;
}

test("only current usage and the notice reload at the start of a UTC month", () => {
  vi.useFakeTimers({ now: new Date("2026-12-31T23:59:59Z") });
  vi.stubGlobal("window", new EventTarget());
  vi.stubGlobal("document", new EventTarget());
  const current = vi.fn();
  const notice = vi.fn();
  const chosen = vi.fn();
  vi.mocked(useEffect).mockImplementation((effect) => {
    const cleanup = effect();
    if (cleanup) stop.push(cleanup);
  });
  renderToStaticMarkup(createElement(Costs, { current, notice, chosen }));
  vi.advanceTimersByTime(999);
  expect(current).not.toHaveBeenCalled();
  expect(notice).not.toHaveBeenCalled();
  vi.advanceTimersByTime(1);
  window.dispatchEvent(new Event("focus"));
  expect(current).toHaveBeenCalledOnce();
  expect(notice).toHaveBeenCalledOnce();
  expect(chosen).not.toHaveBeenCalled();
  for (const unsubscribe of stop.splice(0)) unsubscribe();
  expect(vi.getTimerCount()).toBe(0);
});
