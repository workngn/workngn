import { expect, test } from "vitest";
import { sentWhen } from "./sentWhen";

test("a message says its day, unless it's from today", () => {
  const now = new Date(2026, 11, 25, 9, 0);
  const today = new Date(2026, 11, 25, 8, 5);
  expect(sentWhen(today, now)).toBe(
    new Intl.DateTimeFormat(undefined, { timeStyle: "short" }).format(today),
  );
  const yesterday = new Date(2026, 11, 24, 23, 59);
  const day = {
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  } as const;
  expect(sentWhen(yesterday, now)).toBe(
    new Intl.DateTimeFormat(undefined, day).format(yesterday),
  );
  const year = new Intl.DateTimeFormat(undefined, { year: "numeric" });
  expect(sentWhen(yesterday, now)).not.toContain(year.format(yesterday));
  const lastYear = new Date(2025, 11, 25, 9, 0);
  expect(sentWhen(lastYear, now)).toBe(
    new Intl.DateTimeFormat(undefined, { ...day, year: "numeric" }).format(
      lastYear,
    ),
  );
});
