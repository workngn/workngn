import { expect, test } from "vitest";
import { excess } from "./excess";

test("An emoji fits in the last character and one more is too many", () => {
  const answer = `${"a".repeat(9_999)}😀`;
  expect(excess(answer, "An answer", 10_000)).toBeUndefined();
  expect(excess(`${answer}b`, "An answer", 10_000)).toBe(
    "That's 10,001 characters. An answer can have 10,000.",
  );
});
