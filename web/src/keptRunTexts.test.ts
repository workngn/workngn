import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { choiceOf } from "./keptRunTexts";
import { memory } from "./pretendStorage";
import { createUnsaved } from "./unsaved";

beforeEach(() => {
  vi.stubGlobal("window", { localStorage: memory(), sessionStorage: memory() });
});
afterEach(() => {
  vi.unstubAllGlobals();
});

function page(account = "bo") {
  const all = createUnsaved();
  const own = all.of(account);
  own.arrive();
  return {
    all,
    own,
    comments: own.runTexts("shop", "run", "comments"),
    answers: own.runTexts("shop", "run", "answers"),
  };
}

function write() {
  const p = page();
  p.comments.set("whole", "Looks good");
  p.comments.set("1 new 2", "Try twice");
  p.answers.set("3", "Until May");
  return p;
}

test("a reload keeps comments and answers, only for their writer", () => {
  write();
  expect(page("cy").comments.all()).toEqual([]);
  const again = page();
  expect(again.comments.all()).toEqual([
    ["whole", "Looks good"],
    ["1 new 2", "Try twice"],
  ]);
  expect(again.answers.all()).toEqual([["3", "Until May"]]);
  expect(again.own.isEmpty()).toBe(false);
  for (const name of ["whole", "1 new 2"]) again.comments.delete(name);
  again.answers.delete("3");
  expect(window.sessionStorage.length).toBe(0);
});

test("a choice alone isn't a text that someone could lose", () => {
  const { own, answers } = page();
  answers.set(choiceOf(3), "0");
  expect(own.isEmpty()).toBe(true);
  expect(page().answers.get(choiceOf(3))).toBe("0");
});

test("a reload keeps the ID of a comment on its way, which isn't a text", () => {
  const { own } = page();
  own.runTexts("shop", "run", "sent").set("whole", "an-id");
  expect(own.isEmpty()).toBe(true);
  expect(page().own.runTexts("shop", "run", "sent").get("whole")).toBe("an-id");
});

test("nothing stays after signing out, or after losing the workspace", () => {
  const { all, comments } = write();
  all.forget("bo");
  comments.set("whole", "Late");
  expect(page().comments.all()).toEqual([]);

  const other = write();
  other.own.storeOnly(new Set(["else"]));
  other.comments.set("whole", "Late");
  expect(other.own.isEmpty()).toBe(true);
});
