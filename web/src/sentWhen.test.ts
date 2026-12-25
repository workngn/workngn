import { expect, test } from "vitest";
import { sentWhen } from "./sentWhen";

test("a message says its day, unless it's from today", () => {
  const now = new Date(2026, 11, 25, 9, 0);
  expect(sentWhen(new Date(2026, 11, 25, 8, 5), now)).not.toMatch(/25|Dec/);
  expect(sentWhen(new Date(2026, 11, 24, 23, 59), now)).toMatch(/24/);
  expect(sentWhen(new Date(2026, 11, 24, 23, 59), now)).not.toMatch(/2026/);
  expect(sentWhen(new Date(2025, 11, 25, 9, 0), now)).toMatch(/2025/);
});
