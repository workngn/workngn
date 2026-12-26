import { expect, test } from "vitest";
import { conversationDay, directMatches, rowOrder } from "./directList";

const bo = { id: "b", name: "Bo" };
const jose = { id: "j", name: "José Silva" };
const pair = { id: "1", people: [bo], closed: false };
const group = { id: "2", people: [bo, jose], closed: false };

test("words match parts of any names in a group, in either order", () => {
  const find = (words: string) =>
    directMatches([pair, group], [bo, jose], words);
  expect(find("  ")).toEqual({ conversations: [pair, group], people: [] });
  expect(find("SIL joSe")).toEqual({ conversations: [group], people: [jose] });
  expect(find("osé bo")).toEqual({ conversations: [group], people: [] });
  expect(find("bo")).toEqual({ conversations: [pair, group], people: [] });
  expect(find("unknown")).toEqual({ conversations: [], people: [] });
});

test("local midnight changes the day even at New Year", () => {
  const now = new Date(2027, 0, 1);
  const day = (offset: number) =>
    conversationDay(new Date(2027, 0, 1 - offset, 23, 59), now);
  expect(conversationDay(now, now)).toBe(
    new Intl.DateTimeFormat(undefined, { timeStyle: "short" }).format(now),
  );
  expect(day(1)).toBe("Yesterday");
  expect(day(6)).toBe(
    new Intl.DateTimeFormat(undefined, { weekday: "long" }).format(
      new Date(2026, 11, 26),
    ),
  );
  expect(day(7)).toBe(
    new Intl.DateTimeFormat(undefined, { dateStyle: "medium" }).format(
      new Date(2026, 11, 25),
    ),
  );
  expect(conversationDay(now, new Date(2027, 0, 8))).toBe(
    new Intl.DateTimeFormat(undefined, {
      month: "short",
      day: "numeric",
    }).format(now),
  );
});

test("live rows stay put and new matches join at the end until the next search", () => {
  const current = [group, { ...pair, closed: true }];
  expect(rowOrder(current, ["1"])).toEqual([{ ...pair, closed: true }, group]);
  expect(rowOrder(current, ["gone", "1", "2"])).toEqual([current[1], group]);
  expect(rowOrder(current, [])).toEqual(current);
});
