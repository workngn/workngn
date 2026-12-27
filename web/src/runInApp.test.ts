import { createElement, useEffect } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, test, vi } from "vitest";
import { NoReply } from "./api/client";
import { RunLogView } from "./RunLogView";
import { noAnswer } from "./replies";
import type { LogResult, Run, Tickets } from "./tickets";
import { createTickets } from "./tickets";

// Keep the state written by the log's async effect between server renders.
const state: unknown[] = [];
let slot = 0;
vi.mock("react", async (load) => ({
  ...(await load<typeof import("react")>()),
  useEffect: vi.fn(),
  useState(initial: unknown) {
    const index = slot++;
    if (!(index in state))
      state[index] = typeof initial === "function" ? initial() : initial;
    return [
      state[index],
      (value: unknown) => {
        state[index] = value;
      },
    ];
  },
}));

afterEach(() => {
  state.length = 0;
  vi.mocked(useEffect).mockReset();
  vi.useRealTimers();
});

function watch(status: Run["state"]) {
  vi.useFakeTimers();
  const log = vi.fn<Tickets["log"]>();
  const run = { id: "first", number: 1, state: status } as Run;
  const api = { log } as unknown as Tickets;
  const render = () => {
    slot = 0;
    return renderToStaticMarkup(createElement(RunLogView, { run, api }));
  };
  render();
  const start = () => vi.mocked(useEffect).mock.calls[0]?.[0]();
  return { log, render, start, run };
}

const page = (number: number): LogResult => ({
  ok: true,
  more: false,
  lines: [
    {
      number,
      kind: "said",
      text: `Step ${number}`,
      happenedAt: "2026-12-24T10:00:00Z",
      file: "",
      added: 0,
      removed: 0,
      failed: false,
      cut: false,
    },
  ],
});

test("a lost connection leaves the last log lines beside the warning", async () => {
  const { log, render, start } = watch("working");
  log
    .mockResolvedValueOnce(page(1))
    .mockResolvedValueOnce(noAnswer(new NoReply()))
    .mockResolvedValueOnce(page(2));
  const stop = start();
  await vi.advanceTimersByTimeAsync(2000);
  const offline = render();
  expect(offline).toContain('role="alert"');
  expect(offline).toContain("Step 1");
  await vi.advanceTimersByTimeAsync(2000);
  expect(log).toHaveBeenLastCalledWith("first", 1);
  expect(render()).toMatch(/Step 1.*Step 2/);
  expect(render()).not.toContain('role="alert"');
  stop?.();
});

test("a paused run retries a missed log page and stops once caught up", async () => {
  const { log, render, start } = watch("paused");
  log
    .mockResolvedValueOnce(noAnswer(new NoReply()))
    .mockResolvedValueOnce(page(1));
  const stop = start();
  await vi.advanceTimersByTimeAsync(2000);
  expect(log).toHaveBeenCalledTimes(2);
  expect(render()).toContain("Step 1");
  expect(vi.getTimerCount()).toBe(0);
  stop?.();
});

test("an empty refusal clears earlier lines and stops polling", async () => {
  const { log, render, start } = watch("working");
  const api = createTickets(
    "https://example.test",
    "w",
    "a",
    vi.fn(),
    async () => new Response(null, { status: 403 }),
  );
  const denied = await api.log("first");
  log.mockResolvedValueOnce(page(1)).mockResolvedValueOnce(denied);
  const stop = start();
  await vi.advanceTimersByTimeAsync(2000);
  expect(render()).not.toContain("Step 1");
  expect(vi.getTimerCount()).toBe(0);
  stop?.();
});

test("a paused run can finish without this window seeing it working again", () => {
  const { run, render } = watch("paused");
  const deps = () => vi.mocked(useEffect).mock.calls.at(-1)?.[1];
  const paused = deps();
  run.state = "finished";
  render();
  expect(deps()).not.toEqual(paused);
});
