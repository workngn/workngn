import { expect, test } from "vitest";
import { labelEdit } from "./labelEdits";
import { nameProblem } from "./nameProblem";

// Same cases as internal/httpapi/names_everywhere_test.go.
test.each([
  ["", false],
  [" \u00a0 ", false],
  ["  Ink  ", true],
  ["🙂".repeat(80), true],
  ["🙂".repeat(81), false],
  ["a\nb", false],
  ["\u0085Ink\t", true],
  ["👩‍💻", true],
  ["é", true],
  ["e\u0301", true],
  ["\u0301", false],
  ["\u2800", false],
  ["\u{16fe4}", false],
  ["\u3164", false],
  ["مرحبا", true],
  ["a\u200b\u202eb", true],
  ["\u200b\ufeff", false],
  ["x".repeat(30), true],
  ["x".repeat(31), true],
  ["a\u0000b", false],
] as const)("name %j", (text, accepted) => {
  expect(!nameProblem(text)).toBe(accepted);
  expect(!nameProblem(text, "project")).toBe(accepted);
  expect(!nameProblem(text, "agent")).toBe(accepted);
  expect(!nameProblem(text, "label")).toBe(accepted && [...text].length <= 30);
});

test("a color edit leaves an old blank label name alone", () => {
  const label = { id: "one", name: "\u2800", color: "blue" } as const;
  expect(labelEdit(label, label, { color: "purple" }).changes).toEqual({
    color: "purple",
  });
  expect(labelEdit(label, label, { name: "\u3164" }).problem).toBe(
    "The name must have 1 to 30 characters, and at least one that can be seen.",
  );
});
