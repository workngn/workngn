import { expect, test } from "vitest";
import { createAnswer } from "./answer";

const isProblem = (answer: string) => answer === "problem";
/** Joins what the page had with the new answer, so the tests can see both. */
const setup = () =>
  createAnswer<string>(isProblem, (old, next) => `${old}>${next}`);
const add = (text: string) => (old: string | undefined) =>
  old === undefined ? undefined : `${old}+${text}`;

test("a change during a question is shown at once, and survives the answer", () => {
  const answer = setup();
  answer.take(answer.ask(), "a");
  const ticket = answer.ask();
  answer.change(add("live"));
  expect(answer.shown()).toBe("a+live");
  answer.take(ticket, "b");
  // The answer is combined with what was there when we asked, without the change.
  expect(answer.shown()).toBe("a>b+live");
});

test("a change before the first answer waits for it", () => {
  const answer = setup();
  const ticket = answer.ask();
  answer.change(add("live"));
  expect(answer.shown()).toBeUndefined();
  answer.take(ticket, "a");
  expect(answer.shown()).toBe("a+live");
});

test("changes from before a question are already in its answer", () => {
  const answer = setup();
  answer.take(answer.ask(), "a");
  answer.change(add("one"));
  answer.take(answer.ask(), "b");
  expect(answer.shown()).toBe("a+one>b");
});

test("an older answer never replaces a newer one", () => {
  const answer = setup();
  const old = answer.ask();
  const latest = answer.ask();
  answer.take(latest, "new");
  expect(answer.take(old, "old")).toBe("too late");
  expect(answer.shown()).toBe("new");
});

test("a problem doesn't hide a good answer, and asking again still sees the gap", () => {
  const answer = setup();
  expect(answer.take(answer.ask(), "problem")).toBe("problem");
  expect(answer.shown()).toBe("problem");
  answer.take(answer.ask(), "a");
  expect(answer.shown()).toBe("a");
  const failing = answer.ask();
  answer.change(add("live"));
  expect(answer.take(failing, "problem")).toBe("problem");
  expect(answer.shown()).toBe("a+live");
  answer.take(answer.ask(), "b");
  // It is combined with "a", from before the problem, which doesn't have "live" yet.
  expect(answer.shown()).toBe("a>b+live");
});
