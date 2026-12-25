import { expect, test } from "vitest";
import { costWords, totalWords } from "./costWords";
import type { Run } from "./tickets";

const minutes = (count: number) =>
  new Date(Date.UTC(2026, 11, 25, 10, count)).toISOString();
const now = new Date(minutes(4));

/** A run that worked this long. Without a cost, nobody knows it. */
const ended = (long: number, cost?: number) =>
  ({
    state: "finished",
    takenAt: minutes(0),
    endedAt: minutes(long),
    workedSeconds: long * 60,
    ...(cost !== undefined && { cost }),
  }) as Run;
const waiting = { state: "waiting" } as Run;
const working = {
  state: "working",
  takenAt: minutes(0),
  workedSeconds: 0,
  workingSince: minutes(0),
} as Run;

test("a run says how long it worked and what it cost", () => {
  expect(costWords(waiting, now)).toBeUndefined();
  expect(costWords({ ...waiting, endedAt: minutes(3) }, now)).toBeUndefined();
  expect(costWords(working, now)).toBe("for 4 min");
  expect(costWords(working, new Date(0))).toBe("for less than 1 min");
  expect(costWords(ended(12, 1.4), now)).toBe("after 12 min, about US$1.40");
  expect(costWords(ended(65, 0.001), now)).toBe(
    "after 1 h 5 min, less than US$0.01",
  );
  expect(costWords(ended(60, 0), now)).toBe("after 1 h, no cost");
  expect(costWords(ended(2), now)).toBe("after 2 min, cost unknown");
});

test("the time that an agent waits for an answer doesn't count", () => {
  const late = new Date(minutes(50));
  const paused = { ...ended(5, 0.3), state: "paused" } as Run;
  delete paused.endedAt;
  expect(costWords(paused, late)).toBe("after 5 min, about US$0.30");
  const again = { ...working, workedSeconds: 300, workingSince: minutes(48) };
  expect(costWords(again, late)).toBe("for 7 min");
  expect(totalWords([paused, ended(12, 1.4), ended(29, 0.7)])).toBe(
    "2 runs before this one, 41 min, about US$2.10",
  );
});

test("a ticket adds up all its runs that worked", () => {
  expect(totalWords([])).toBeUndefined();
  expect(totalWords([ended(12, 1.4), waiting])).toBeUndefined();
  expect(totalWords([ended(12, 1.4), ended(29, 0.7)])).toBe(
    "2 runs, 41 min, about US$2.10",
  );
  expect(totalWords([working, ended(12, 1.4), ended(29, 0.7)])).toBe(
    "2 runs before this one, 41 min, about US$2.10",
  );
});

test("a cost that nobody knows isn't invented", () => {
  expect(totalWords([ended(12, 1.4), ended(1), ended(29, 0.7)])).toBe(
    "3 runs, 42 min, at least US$2.10. The cost of 1 run isn't known",
  );
  expect(totalWords([ended(1), ended(1)])).toBe(
    "2 runs, 2 min. Their cost isn't known",
  );
});

test("a partial total never rounds up to the next cent", () => {
  expect(totalWords([ended(1, 1.239), ended(1)])).toContain("at least US$1.23");
  expect(totalWords([ended(1, 0.009), ended(1)])).not.toContain("at least");
});

test("whole cents stay whole in a partial total", () => {
  expect(totalWords([ended(1, 0.29), ended(1)])).toContain("at least US$0.29");
});
