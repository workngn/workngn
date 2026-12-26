import { expect, test } from "vitest";
import { describeChange, joinHistory } from "./ticketHistory";
import type { TicketChange } from "./tickets";

const line = (number: number, more: Partial<TicketChange> = {}) =>
  ({
    number,
    field: "title",
    person: { id: "b", name: "Bo" },
    changedAt: "2026-12-24T10:00:00Z",
    ...more,
  }) satisfies TicketChange;
const page = (from: number, to: number, earlier: boolean) => ({
  ok: true as const,
  changes: Array.from({ length: from - to + 1 }, (_, n) => line(from - n)),
  earlier,
});
const numbers = (result: ReturnType<typeof joinHistory>) =>
  result.ok && [result.changes.map((one) => one.number), result.earlier];

test("a new first page keeps the earlier lines", () => {
  expect(numbers(joinHistory(page(5, 1, false), page(6, 4, true)))).toEqual([
    [6, 5, 4, 3, 2, 1],
    false,
  ]);
  expect(numbers(joinHistory(page(3, 1, false), page(3, 1, false)))).toEqual([
    [3, 2, 1],
    false,
  ]);
});

test("earlier lines are added below", () => {
  expect(numbers(joinHistory(page(3, 1, false), page(6, 4, true)))).toEqual([
    [6, 5, 4, 3, 2, 1],
    false,
  ]);
});

test("no line is missing in the middle", () => {
  expect(numbers(joinHistory(page(3, 1, false), page(9, 6, true)))).toEqual([
    [9, 8, 7, 6],
    true,
  ]);
});

test("each change is a sentence", () => {
  const say = (more: Partial<TicketChange>) => describeChange(line(1, more));
  expect(say({ from: "Old", to: "New" })).toBe(
    "changed the title from “Old” to “New”",
  );
  expect(say({ field: "labels", to: "Bug" })).toBe("added the label “Bug”");
  expect(say({ field: "labels", from: "Bug" })).toBe("removed the label “Bug”");
  expect(say({ field: "description" })).toBe("changed the description");
  const suggestedBy = { id: "c", name: "Claude" };
  expect(say({ field: "description", suggestedBy })).toBe(
    "changed the description, as the agent Claude suggested",
  );
  expect(say({ field: "blocked_by", to: "APP-2" })).toBe(
    "marked this as blocked by APP-2",
  );
  expect(say({ field: "blocks", from: "APP-2" })).toBe(
    "removed that this blocks APP-2",
  );
  expect(say({ field: "parent", to: "APP-2" })).toBe(
    "made this a sub-ticket of APP-2",
  );
  expect(say({ field: "status", from: "todo", to: "in_progress" })).toBe(
    "changed the status from Todo to In progress",
  );
  expect(say({ field: "priority", from: "none", to: "urgent" })).toBe(
    "changed the priority from None to Urgent",
  );
  expect(say({ field: "assignee", to: "Ana" })).toBe(
    "changed the assignee from Nobody to Ana",
  );
  expect(say({ field: "assignee", from: "Ana" })).toBe(
    "changed the assignee from Ana to Nobody",
  );
});

test("an earlier title shows signs that nobody could see", () => {
  const change = line(1, { from: "Pay\u200b", to: "Pay" });
  expect(describeChange(change)).toBe(
    "changed the title from “Pay[U+200B]” to “Pay”",
  );
});

test("history explains a change even if the status is new to this page", () => {
  const change = line(1, { field: "status", from: "todo", to: "new_state" });
  expect(describeChange(change)).toBe("changed the status");
});
