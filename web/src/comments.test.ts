import { expect, test } from "vitest";
import type { ChangedFile, NumberedLine } from "./changes";
import {
  commentsIn,
  commentsOn,
  offeredComments,
  placeWords,
  type RunComment,
} from "./comments";
import type { Preview } from "./tickets";

const file = { number: 1, name: "names.go", oldName: "helpers.go" };
const changed = file as ChangedFile;
const line = (kind: NumberedLine["kind"], old: number, now: number) =>
  ({ key: "", text: "", kind, old, now }) as NumberedLine;
const comment = (id: string, more: Partial<RunComment> = {}) =>
  ({ id, text: id, ...more }) as RunComment;

const before = comment("before", { file: "helpers.go", side: "old", line: 4 });
const after = comment("after", { file: "names.go", side: "new", line: 4 });
const whole = comment("whole");
const all = [before, after, whole];
const ids = (found: RunComment[]) => found.map((one) => one.id);

test("a comment stands at its line, on its side of the change", () => {
  expect(ids(commentsOn(all, changed, line("removed", 4, 4)))).toEqual([
    "before",
  ]);
  expect(ids(commentsOn(all, changed, line("added", 4, 4)))).toEqual(["after"]);
  // An unchanged line has a number on both sides.
  expect(ids(commentsOn(all, changed, line("same", 4, 9)))).toEqual(["before"]);
  expect(ids(commentsOn(all, changed, line("same", 9, 4)))).toEqual(["after"]);
  expect(ids(commentsOn(all, changed, line("same", 4, 4), ["new"]))).toEqual([
    "after",
  ]);
  expect(ids(commentsIn(all, changed))).toEqual(["before", "after"]);
});

test("the place of a comment says which line it is", () => {
  expect(placeWords(before)).toBe("helpers.go, line 4 before the change");
  expect(placeWords(after)).toBe("names.go, line 4");
  expect(placeWords(whole)).toBe("");
});

test("the offered comments keep their IDs", () => {
  const preview = {
    start: { comments: ["a", "b"] },
    text: {
      parts: [
        { kind: "title", text: "Title" },
        { kind: "comment", text: "First" },
        { kind: "comment", text: "Second" },
      ],
      leftOut: 0,
    },
  } as unknown as Preview;
  expect(
    offeredComments(preview).map(({ id, part }) => [id, part.text]),
  ).toEqual([
    ["a", "First"],
    ["b", "Second"],
  ]);
});
