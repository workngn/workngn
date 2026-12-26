import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { RunLogView } from "./RunLogView";
import type { Run, Tickets } from "./tickets";

const pages: number[][] = [];
const cleanups: (() => void)[] = [];
let inside = false;

// Exercise polling without a browser. Record which steps replace the visible page.
vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return {
    ...react,
    useRef(initial: unknown) {
      return react.useRef(
        initial === null ? { querySelector: () => inside } : initial,
      );
    },
    useState(initial: unknown) {
      const state = react.useState(initial);
      if (!Array.isArray(initial)) return state;
      return [
        initial,
        (steps: { line: { number: number } }[]) => {
          pages.push(steps.map((step) => step.line.number));
        },
      ];
    },
    useEffect(start: () => undefined | (() => void)) {
      const stop = start();
      if (stop) cleanups.push(stop);
    },
  };
});

test("a new step cannot push a focused command off the first page", async () => {
  vi.useFakeTimers();
  try {
    const log = vi
      .fn()
      .mockResolvedValueOnce({
        ok: true,
        lines: Array.from({ length: 200 }, (_, i) => ({
          number: i + 1,
          kind: "ran",
        })),
      })
      .mockResolvedValueOnce({
        ok: true,
        lines: [{ number: 201, kind: "note" }],
      });
    renderToStaticMarkup(
      createElement(RunLogView, {
        run: { id: "1", number: 1, state: "working" } as Run,
        api: { log } as unknown as Tickets,
      }),
    );
    await vi.advanceTimersByTimeAsync(0);
    expect(pages[0]).toHaveLength(200);
    inside = true;
    await vi.advanceTimersToNextTimerAsync();
    expect(log).toHaveBeenCalledTimes(2);
    expect(pages.at(-1)?.[0]).toBe(1);
  } finally {
    for (const stop of cleanups) stop();
    vi.useRealTimers();
  }
});
