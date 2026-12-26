import { expect, test } from "vitest";
import {
  type Columns,
  cardOrder,
  findCard,
  firstFilled,
  inColumns,
  neighbour,
  putTicket,
  returnCard,
  spotAt,
  step,
  withMove,
} from "./board";
import { step as nextTicket } from "./ticketOrder";
import type { Status, Ticket } from "./tickets";

const ticket = (id: string, status: Status, place: string): Ticket => ({
  id,
  projectId: "p",
  number: 1,
  title: id,
  status,
  priority: "none",
  creator: { id: "a", name: "Ana" },
  createdAt: "2026-12-24T10:00:00Z",
  channelId: "c",
  threadId: "m",
  version: 1,
  descriptionVersion: 1,
  place,
});

const tickets = [
  ticket("c", "todo", "o"),
  ticket("a", "todo", "n"),
  ticket("x", "done", "n"),
  ticket("b", "todo", "nn"),
];
const columns = inColumns(tickets, []);

/** The board in one line, without empty columns. */
const read = (all: Columns) =>
  Object.entries(all)
    .filter(([, cards]) => cards.length > 0)
    .map(([status, cards]) => `${status} ${cards.map((one) => one.id)}`)
    .join(" | ");

test("each column has its tickets in the order of their places", () => {
  expect(read(columns)).toBe("todo a,b,c | done x");
  expect(findCard(columns, "b")).toEqual({ status: "todo", index: 1 });
  expect(findCard(columns, "nobody")).toBeUndefined();
});

test("a phone opens on a column with something in it, work before what is over", () => {
  const only = (...some: Status[]) =>
    inColumns(
      some.map((status) => ticket(status, status, "a")),
      [],
    );
  expect(firstFilled(only("cancelled", "done", "in_review"))).toBe("in_review");
  expect(firstFilled(only("backlog", "todo"))).toBe("todo");
  expect(firstFilled(only("done"))).toBe("done");
  expect(firstFilled(only())).toBe("todo");
});

test("a card goes below one ticket, else above the other, else to the top", () => {
  const move = (below?: string, above?: string) =>
    read(
      withMove(columns, "x", {
        status: "todo",
        place: { ...(below && { below }), ...(above && { above }) },
      }),
    );
  expect(move("a", "b")).toBe("todo a,x,b,c");
  expect(move("gone", "c")).toBe("todo a,b,x,c");
  expect(move("gone", "gone")).toBe("todo x,a,b,c");
  expect(move()).toBe("todo x,a,b,c");
  // A ticket that is gone changes nothing, and the card itself is no neighbour.
  const spot = { status: "todo", place: {} } as const;
  expect(withMove(columns, "gone", spot)).toBe(columns);
  const own = { status: "todo", place: { below: "b", above: "c" } } as const;
  expect(read(withMove(columns, "b", own))).toBe("todo a,b,c | done x");
});

test("a spot names both neighbours, and leaves out the card itself", () => {
  expect(spotAt(columns, "x", "todo", 1)).toEqual({
    status: "todo",
    place: { below: "a", above: "b" },
  });
  expect(spotAt(columns, "a", "todo", 1)).toEqual({
    status: "todo",
    place: { below: "b", above: "c" },
  });
  expect(spotAt(columns, "a", "todo", 9).place).toEqual({ below: "c" });
  expect(spotAt(columns, "a", "todo", -1).place).toEqual({ above: "b" });
  expect(spotAt(columns, "a", "backlog", 3)).toEqual({
    status: "backlog",
    place: {},
  });
});

test("every spot puts the card exactly there", () => {
  for (const id of ["a", "b", "c", "x"])
    for (const status of ["todo", "done", "backlog"] as const) {
      const others = columns[status].filter((one) => one.id !== id).length;
      for (let index = 0; index <= others; index++)
        expect(
          findCard(
            withMove(columns, id, spotAt(columns, id, status, index)),
            id,
          ),
        ).toEqual({ status, index });
    }
});

test("waiting moves are made one after the other", () => {
  const moves: [string, ReturnType<typeof spotAt>][] = [
    ["x", { status: "todo", place: { below: "a" } }],
    ["c", { status: "todo", place: { below: "x" } }],
  ];
  expect(read(inColumns(tickets, moves))).toBe("todo a,x,c,b");
});

test("the arrows move a picked card, also into an empty column", () => {
  const go = (id: string, key: string) => {
    const spot = step(columns, id, key);
    return spot && read(withMove(columns, id, spot));
  };
  expect(go("b", "ArrowUp")).toBe("todo b,a,c | done x");
  expect(go("b", "ArrowDown")).toBe("todo a,c,b | done x");
  expect(go("a", "ArrowUp")).toBe("todo a,b,c | done x");
  expect(go("c", "ArrowRight")).toBe("todo a,b | in_progress c | done x");
  expect(go("x", "ArrowLeft")).toBe("todo a,b,c | in_review x");
  expect(go("x", "Enter")).toBeUndefined();
});

test("the arrows go from card to card, and past empty columns", () => {
  expect(neighbour(columns, "a", "ArrowDown")).toBe("b");
  expect(neighbour(columns, "a", "ArrowUp")).toBeUndefined();
  expect(neighbour(columns, "c", "ArrowRight")).toBe("x");
  expect(neighbour(columns, "x", "ArrowLeft")).toBe("a");
  expect(neighbour(columns, "x", "ArrowRight")).toBeUndefined();
});

test("an older answer about a ticket doesn't replace a newer one", () => {
  const next = { ...ticket("a", "done", "n"), version: 2 };
  const changed = putTicket(tickets, next);
  expect(changed.find((one) => one.id === "a")).toBe(next);
  expect(putTicket(changed, ticket("a", "todo", "n"))).toBe(changed);
  const fresh = ticket("new", "todo", "a");
  expect(putTicket(tickets, fresh)).toBe(tickets);
  expect(putTicket(tickets, fresh, true)).toEqual([fresh, ...tickets]);
});

test("Home and End stop at the first and last shown cards, even when picked up", () => {
  const shown = { ...columns, todo: columns.todo.slice(0, 2) };
  expect(neighbour(shown, "a", "End")).toBe("b");
  expect(neighbour(shown, "b", "Home")).toBe("a");
  expect(step(shown, "a", "End")).toEqual(spotAt(shown, "a", "todo", 1));
  expect(step(shown, "b", "Home")).toEqual(spotAt(shown, "b", "todo", 0));
});

test("the panel keeps the filtered column and place after a status change", () => {
  const filtered = {
    ...columns,
    todo: columns.todo.filter((one) => one.id !== "b"),
  };
  const order = cardOrder(filtered, "a");
  expect(order).toEqual({
    column: "todo",
    ids: ["a", "c"],
    row: "a",
    index: 0,
  });
  const moved = withMove(filtered, "a", { status: "done", place: {} });
  expect(returnCard(moved, "a", order)).toBe("a");
  expect(nextTicket(order, 1)).toMatchObject({
    column: "todo",
    row: "c",
    index: 1,
  });
  expect(returnCard(moved, "a", cardOrder(columns, "a"))).toBe("a");
  const gone = { ...moved, done: columns.done };
  expect(returnCard(gone, "a", cardOrder(columns, "a"))).toBe("c");
  expect(returnCard(gone, "a", order)).toBe("c");
  expect(returnCard({ ...gone, todo: [] }, "a", order)).toBeUndefined();
});

test("the panel goes past Show more while End stops at the last shown card", () => {
  const todo = Array.from({ length: 52 }, (_, i) =>
    ticket(String(i + 1), "todo", String(i)),
  );
  const all = { ...columns, todo };
  const shown = { ...all, todo: todo.slice(0, 50) };
  expect(neighbour(shown, "1", "End")).toBe("50");
  const order = cardOrder(all, "50");
  const next = nextTicket(order, 1);
  expect(next).toMatchObject({ column: "todo", row: "51", index: 50 });
  expect(next?.ids).toHaveLength(52);
  expect(returnCard(all, "51", next)).toBe("51");
});

test("a filtered move uses visible neighbours even after another move", () => {
  const filtered = inColumns(
    tickets.filter((one) => one.id !== "b"),
    [],
  );
  const spot = step(filtered, "c", "Home");
  expect(spot).toEqual({ status: "todo", place: { above: "a" } });
  if (!spot) throw new Error("Missing move");
  const changed = withMove(columns, "c", { status: "done", place: {} });
  expect(read(withMove(changed, "c", spot))).toBe("todo c,a,b | done x");
});

test("moving out of review clears the decision label before the server replies", () => {
  const review = { ...ticket("r", "in_review", "n"), awaitingDecision: true };
  const before = inColumns([review], []);
  const move = (status: Status) =>
    withMove(before, "r", { status, place: {} })[status][0];
  expect(move("in_review")?.awaitingDecision).toBe(true);
  expect(move("todo")?.awaitingDecision).toBeFalsy();
  expect(before.in_review[0]?.awaitingDecision).toBe(true);
});

test("when the last filtered card leaves, return to the previous survivor", () => {
  const left = inColumns(
    tickets.filter((one) => one.id !== "c"),
    [],
  );
  expect(returnCard(left, "c", cardOrder(columns, "c"))).toBe("b");
});

test("a live move leaves an open Move menu at its old position until close", () => {
  const changed = tickets.map((one) =>
    one.id === "b" ? ticket("b", "done", "a") : one,
  );
  const menu = { id: "b", status: "todo", index: 1 } as const;
  expect(read(inColumns(changed, [], menu))).toBe("todo a,b,c | done x");
  expect(read(inColumns(changed, []))).toBe("todo a,c | done b,x");
  const removed = changed.filter((one) => one.id !== "b");
  expect(read(inColumns(removed, [], menu))).toBe("todo a,c | done x");
});
