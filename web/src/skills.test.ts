import { expect, test } from "vitest";
import { changedParts } from "./skills";

const old = {
  description: "One",
  instructions: "Two",
  files: [
    { path: "a.sh", text: "a" },
    { path: "b.sh", text: "b" },
    { path: "c.sh", text: "c" },
  ],
};

test("a newer version says what is different", () => {
  expect(changedParts(old, old)).toEqual([]);
  const now = {
    description: "One!",
    instructions: "Two!",
    files: [
      { path: "a.sh", text: "a" },
      { path: "b.sh", text: "rm" },
      { path: "d.sh", text: "" },
    ],
  };
  expect(changedParts(old, now)).toEqual([
    "when to use it",
    "instructions",
    "b.sh",
    "d.sh (new)",
    "c.sh (removed)",
  ]);
});
