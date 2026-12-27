import { expect, test, vi } from "vitest";
import { callsName } from "./callWords";
import { fileSize, foundWords } from "./design";
import { checkMessage } from "./excess";
import type { ToolCall } from "./tickets";
import { workWords } from "./workWords";

test("file sizes match the decimal units of the list of copies", () => {
  const sizes = [
    0, 1, 999, 1000, 348_160, 999_999, 1_000_000, 1_250_000, 26_214_400,
    999_950_000, 4_960_000_000, 1_000_000_000_000,
  ];
  expect(sizes.map(fileSize)).toEqual([
    "0 bytes",
    "1 byte",
    "999 bytes",
    "1 kB",
    "348 kB",
    "1.0 MB",
    "1.0 MB",
    "1.3 MB",
    "26.2 MB",
    "1.0 GB",
    "5.0 GB",
    "1,000.0 GB",
  ]);
});

test("both numbers in a filtered list use English separators", () => {
  const words = ["person", "people"] as const;
  expect(foundWords(1234, words, true, 2345)).toBe("1,234 of 2,345 people");
  expect(foundWords(1, words, true, 2)).toBe("1 of 2 people");
  expect(foundWords(1234, words, false)).toBe("1,234 people");
});

test("work and tool calls group totals and subtotals alike", () => {
  const work = workWords({
    folder: "",
    branch: "",
    commit: "",
    saved: true,
    files: 1234,
    hidden: 1000,
    hooks: [],
    unclear: [],
    leftOut: [],
  });
  expect(work.line).toContain("Changed 1,234 files");
  expect(work.notes.join()).toContain("1,000 new files");
  const calls = Array<ToolCall>(1234).fill({ state: "refused" } as ToolCall);
  expect(callsName("Ana", calls)).toBe(
    "Ana asked to use connected tools, 1,234 calls, 1,234 refused",
  );
});

test("message limits stay in English when the reader uses decimal commas", () => {
  const original = Number.prototype.toLocaleString;
  const local = vi
    .spyOn(Number.prototype, "toLocaleString")
    .mockImplementation(function (this: number) {
      return original.call(this, "de");
    });
  try {
    expect(checkMessage("a".repeat(10_001)).tooLong).toBe(
      "That's 10,001 characters. A message can have 10,000.",
    );
  } finally {
    local.mockRestore();
  }
});
