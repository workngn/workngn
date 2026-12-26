import { expect, test, vi } from "vitest";
import type { History, Message } from "./messages";
import { withPages } from "./useMessages";

const page = (...numbers: number[]) =>
  ({
    ok: true,
    messages: numbers.map((number) => ({ id: `${number}`, number }) as Message),
    earlier: (numbers[0] ?? 1) > 1,
  }) satisfies History;
const numbers = (answer: History | { ok: false }) =>
  answer.ok ? answer.messages.map(({ number }) => number) : "problem";

test("the answer after a copy reaches as far back as the copy did", async () => {
  const load = vi.fn(async (before = 0) =>
    page(...[before - 2, before - 1].filter((number) => number > 0)),
  );
  expect(numbers(await withPages(page(8, 9), load, 5))).toEqual([
    4, 5, 6, 7, 8, 9,
  ]);
  expect(load.mock.calls).toEqual([[8], [6]]);
  load.mockClear();
  await withPages(page(8, 9), load, 8);
  await withPages(page(8, 9), load, undefined); // there was no copy
  expect(load).not.toHaveBeenCalled();
});

test("without all of it, the copy stays", async () => {
  const lost = { ok: false, message: "No.", unreachable: true } as const;
  expect(await withPages(page(8, 9), async () => lost, 5)).toBe(lost);
});
