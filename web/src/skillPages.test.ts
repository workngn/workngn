import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { SkillChanges } from "./SkillChanges";
import { matchingSkills } from "./SkillsPage";
import type { SkillContent, SkillFile } from "./skills";

test("finds skills by name or sentence and orders archived matches too", () => {
  const recent = {
    id: "a",
    name: "writing",
    description: "Café notes",
    changedAt: "2026-02-01",
    archived: true,
    version: 1,
    authorId: "a",
    authorName: "Ana",
  };
  const first = {
    ...recent,
    name: "cafe",
    description: "Food",
    changedAt: "2026-01-01",
    archived: false,
  };
  const skills = [recent, first];
  expect(matchingSkills(skills, " CAFE ", false)).toEqual([first, recent]);
  expect(matchingSkills(skills, "café", true)).toEqual(skills);
  expect(matchingSkills(skills, "NOTES", false)).toEqual([recent]);
  expect(matchingSkills(skills, "absent", false)).toEqual([]);
});

const content = (instructions = "", files: SkillFile[] = []): SkillContent => ({
  instructions,
  description: "",
  files,
});
const compare = (before: SkillContent, after: SkillContent) =>
  renderToStaticMarkup(createElement(SkillChanges, { before, after }));
test("equal and empty texts, changed sentence and renamed empty file", () => {
  expect(compare(content(), content())).toContain("same content");
  const html = compare(content("", [{ path: "old", text: "" }]), {
    ...content("", [{ path: "new", text: "" }]),
    description: "Write",
  });
  expect(html).toContain("When to use it");
  expect(html).toMatch(/Added.*new/);
  expect(html).toMatch(/Removed.*old/);
  expect(html).toContain("empty");
});
test("only the last line was added, or only the final line end went missing", () => {
  const html = compare(content("one\n"), content("one\ntwo\n"));
  expect(html).toContain("two");
  expect(html).not.toContain("Removed");
  const appended = compare(content("one"), content("one\ntwo"));
  expect(appended).toContain("two");
  expect(appended).not.toContain("Removed");
  expect(compare(content("one\n"), content("one"))).toMatch(
    /Removed .*Empty line/,
  );
});
test("shows hidden signs and inert markup, with folded context between changes", () => {
  const middle = "keep\n".repeat(20);
  const html = compare(
    content(`a\n${middle}end`),
    content(`a\u202e\n${middle}<img src=x>`),
  );
  expect(html).toContain("[U+202E]");
  expect(html).toContain("14 unchanged lines");
  expect(html).toContain("&lt;img");
  expect(html).not.toContain("<img");
  expect(html).toContain("Removed");
});
test("bounds the work and the page for two 200,000 byte texts", () => {
  const start = performance.now();
  const html = compare(
    content("a\n".repeat(100000)),
    content("b\n".repeat(100000)),
  );
  expect(html).toContain("too large");
  expect(html).toContain("b\n".repeat(99999));
  expect(performance.now() - start).toBeLessThan(1000);
});

test("a hidden sign alone changes a file even when its visible label is identical", () => {
  const file = (text: string) => content("", [{ path: "read.txt", text }]);
  const html = compare(file("[U+202E]"), file("\u202e"));
  expect(html).toContain("Changed");
  expect(html).toContain("Added");
  expect(html).toContain("Removed");
  expect(html.match(/\[U\+202E\]/g)).toHaveLength(2);
});

test("one changed line in a long text keeps three lines on either side", () => {
  const edge = "same\n".repeat(19999);
  const html = compare(
    content(`${edge}old\n${edge}`),
    content(`${edge}new\n${edge}`),
  );
  expect(html).toContain("19996 unchanged lines");
  expect(html).toContain("19997 unchanged lines"); // with the empty last one
  expect(html).not.toContain("too large");
  expect(html).toMatch(/Removed.*old/);
  expect(html).toMatch(/Added.*new/);
});
