import { expect, test } from "vitest";
import {
  assigneesOf,
  isFiltered,
  matches,
  noFilter,
  readFilter,
  sorted,
  writeFilter,
} from "./ticketFilter";
import type { Ticket } from "./tickets";

const ticket = (more: Partial<Ticket>) =>
  ({ status: "todo", priority: "none", ...more }) as Ticket;
const bo = { kind: "person", id: "b", name: "Bo" } as const;

test("the address keeps the filter, and everything else in it", () => {
  const filter = {
    status: "done",
    assignee: "b",
    priority: "high",
    labels: ["1", "2"],
    sort: "oldest",
  } as const;
  const address = writeFilter(new URLSearchParams("x=y&label=old"), {
    ...filter,
    labels: [...filter.labels],
  });
  expect(address.toString()).toBe(
    "x=y&status=done&assignee=b&priority=high&sort=oldest&label=1&label=2",
  );
  expect(readFilter(address)).toEqual(filter);
  expect(writeFilter(address, noFilter).toString()).toBe("x=y");
});

test("words that make no sense don't filter", () => {
  const read = readFilter(
    new URLSearchParams("status=toString&priority=huge&sort=best&label="),
  );
  expect(read).toEqual(noFilter);
  expect(isFiltered(read)).toBe(false);
});

test("a ticket must fit every filter, but needs only one of the labels", () => {
  const one = ticket({ assignee: bo, labelIds: ["1"] });
  expect(matches(one, noFilter)).toBe(true);
  expect(matches(one, { ...noFilter, labels: ["1", "2"] })).toBe(true);
  expect(matches(one, { ...noFilter, labels: ["2"] })).toBe(false);
  expect(matches(one, { ...noFilter, assignee: "b", status: "todo" })).toBe(
    true,
  );
  expect(matches(one, { ...noFilter, assignee: "b", status: "done" })).toBe(
    false,
  );
  expect(matches(one, { ...noFilter, assignee: "nobody" })).toBe(false);
  expect(matches(ticket({}), { ...noFilter, assignee: "nobody" })).toBe(true);
  expect(matches(ticket({}), { ...noFilter, labels: ["1"] })).toBe(false);
});

test("the list is sorted by age or by priority, and that is no filter", () => {
  const all = [
    ticket({ number: 2, priority: "low" }),
    ticket({ number: 3, priority: "urgent" }),
    ticket({ number: 1, priority: "low" }),
    ticket({ number: 4 }),
  ];
  const numbers = (sort: "" | "oldest" | "priority") =>
    sorted(all, { ...noFilter, sort }).map((one) => one.number);
  expect(numbers("")).toEqual([4, 3, 2, 1]);
  expect(numbers("oldest")).toEqual([1, 2, 3, 4]);
  expect(numbers("priority")).toEqual([3, 2, 1, 4]);
  expect(isFiltered({ ...noFilter, sort: "priority" })).toBe(false);
});

test("each assignee is there once, by name", () => {
  const ana = { ...bo, id: "a", name: "Ana" };
  const all = [bo, ana, bo].map((assignee) => ticket({ assignee }));
  expect(assigneesOf([...all, ticket({})]).map((one) => one.name)).toEqual([
    "Ana",
    "Bo",
  ]);
});
