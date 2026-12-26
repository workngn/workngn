import { expect, test } from "vitest";
import {
  type ChangedFile,
  firstLines,
  lineDescription,
  notShown,
  numbered,
  openAtFirst,
  type Piece,
  readPart,
  sideBySide,
  withMarks,
  withoutReturns,
} from "./changes";

const piece: Piece = {
  oldStart: 40,
  newStart: 41,
  lines: [
    { kind: "same", text: "a" },
    { kind: "removed", text: "b" },
    { kind: "removed", text: "c" },
    { kind: "added", text: "B" },
    { kind: "same", text: "d" },
  ],
};

test("the first character says what a line is, and only the server says what was hidden", () => {
  const lines = [
    " a",
    "-b",
    "\\ No newline at end of file",
    "+[hidden]",
    "++i",
  ];
  const read = readPart({ oldStart: 1, newStart: 1, lines, hidden: [4] });
  expect(read.lines).toEqual([
    { kind: "same", text: "a" },
    { kind: "removed", text: "b", noBreak: true },
    { kind: "added", text: "[hidden]" },
    { kind: "added", text: "+i", hidden: true },
  ]);
});

test("every line has its number, and the lines between two pieces are counted", () => {
  const later = { oldStart: 60, newStart: 60, lines: piece.lines };
  const [first, second] = numbered([piece, later]);
  expect(first?.skipped).toBe(40);
  expect(second?.skipped).toBe(16); // 44 to 59
  expect(
    first?.lines.map(({ kind, old, now }) => (kind === "removed" ? old : now)),
  ).toEqual([41, 41, 42, 42, 43]);
  expect(new Set(first?.lines.map(({ key }) => key)).size).toBe(5);
});

test("side by side, removed lines stand beside the added ones", () => {
  const [one] = numbered([piece]);
  const texts = sideBySide(one?.lines ?? []).map(({ old, now }) => [
    old?.text,
    now?.text,
  ]);
  expect(texts).toEqual([
    ["a", "a"],
    ["b", "B"],
    ["c", undefined],
    ["d", "d"],
  ]);
});

test("a long file starts with its first lines, and says how many are left", () => {
  const { shown, left } = firstLines(numbered([piece, piece]), 6);
  expect(shown.map(({ lines }) => lines.length)).toEqual([5, 1]);
  expect(left).toBe(4);
});

test("comment buttons describe the line in plain text and keep long lines short", () => {
  expect(lineDescription("<b>Try again</b>")).toBe("<b>Try again</b>");
  expect(lineDescription("a\u202eb")).toBe("a[U+202E]b");
  expect(lineDescription("")).toBe("Blank line");
  expect(lineDescription(" \t ")).toBe("Blank line");
  const start = `${"a".repeat(119)}😀`;
  expect(lineDescription(start)).toBe(start);
  expect(lineDescription(start + "b".repeat(1000))).toBe(`${start}…`);
});

test("characters that nobody sees are marked, and normal text isn't", () => {
  const shown = (text: string) =>
    withMarks(text)
      .map((part) => part.text)
      .join("");
  expect(shown("\tif é == “ш” { 日本 }")).toBe("\tif é == “ш” { 日本 }");
  expect(shown("a\u202eb\u2066c")).toBe("a[U+202E]b[U+2066]c");
  expect(shown("a\u200bb\u0007\u{e0041}")).toBe("a[U+200B]b[U+0007][U+E0041]");
  expect(withMarks("[U+202E]")).toEqual([{ text: "[U+202E]", mark: false }]);
});

test("a file from Windows shows no marks, unless only some lines end that way", () => {
  const ends = (...texts: string[]) =>
    withoutReturns([
      {
        oldStart: 1,
        newStart: 1,
        lines: texts.map((text) => ({ kind: "added", text })),
      },
    ]).flatMap(({ lines }) => lines.map(({ text }) => text));
  expect(ends("a\r", "b\r")).toEqual(["a", "b"]);
  expect(ends("a\r", "b")).toEqual(["a\r", "b"]);
});

const file = (
  number: number,
  more: Partial<ChangedFile> = {},
): ChangedFile => ({
  number,
  name: `${number}.go`,
  kind: "changed",
  added: 150,
  removed: 50,
  hidden: 0,
  executable: false,
  ...more,
});

test("only the first files are open, and none without lines", () => {
  const files = [file(1, { missing: "large" }), file(2), file(3)];
  expect([...openAtFirst([...files, file(4)])]).toEqual([2, 3]);
});

test("the page says everything that it doesn't show", () => {
  const words = (files: ChangedFile[], more = 0) =>
    notShown({ state: "here", files, more }).join(" ");
  expect(words([file(1)])).toBe("");
  expect(words([file(1, { hidden: 2 }), file(2, { hidden: 1 })])).toBe(
    "Something was hidden in 3 lines, because it looks like a key.",
  );
  expect(words([file(1, { missing: "secret" })], 12)).toBe(
    "The lines of 1 file aren't shown. 12 more files changed, but aren't in this list.",
  );
});

test("root files come first, then folders and names in order, including missing files", async () => {
  const { byFolder } = await import("./changes");
  const files = [
    file(1, { name: "web/z" }),
    file(2, { name: "api/x", missing: "binary" }),
    file(3, { name: "web/a" }),
    file(4),
  ];
  expect(byFolder(files)).toEqual([
    ["", [files[3]]],
    ["api", [files[1]]],
    ["web", [files[2], files[0]]],
  ]);
});

test("next follows the page, skips read files and wraps, including the last unread file", async () => {
  const { nextUnread } = await import("./changes");
  const files = [file(8), file(3), file(5)];
  const read = new Set([3]);
  expect(nextUnread(files, read)).toBe(8);
  expect(nextUnread(files, read, 8)).toBe(5);
  expect(nextUnread(files, read, 5)).toBe(8);
  read.add(8);
  expect(nextUnread(files, read, 5)).toBe(5);
  read.add(5);
  expect(nextUnread(files, read, 5)).toBeUndefined();
});
