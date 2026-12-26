import { expect, test } from "vitest";
import { memory } from "./pretendStorage";
import { createRemembered } from "./remembered";
import { step, ticketOrder } from "./ticketOrder";

test("the order includes matches beyond Show more and survives a list change", () => {
  const rows = Array.from({ length: 52 }, (_, n) => ({
    id: String(52 - n),
    title: "Private",
  }));
  const order = ticketOrder(rows, "3");
  rows.reverse();
  expect(order.ids[0]).toBe("52");
  expect(JSON.stringify(order)).not.toContain("Private");
  expect(step(order, 1)?.row).toBe("2");
  expect(step(order, -1)?.row).toBe("4");
  expect(step(ticketOrder(rows, "1"), -1)).toBeUndefined();
  expect(step(ticketOrder(rows, "52"), 1)).toBeUndefined();
});

test("a missing ticket drops out and we continue in the same direction", () => {
  const order = ticketOrder([{ id: "a" }, { id: "b" }, { id: "c" }], "b");
  const next = step(order, 1, true);
  expect(next).toMatchObject({ ids: ["a", "c"], row: "c", index: 1 });
  expect(next && step(next, -1)?.row).toBe("a");
  expect(step(order, -1, true)?.row).toBe("a");
  expect(next && step(next, 1, true)?.row).toBe("a");
  expect(step(ticketOrder([{ id: "a" }], "a"), 1, true)).toBeUndefined();
});

test("Back and reload share the last row until sign-out", () => {
  const tab = memory();
  const pages = () => createRemembered(memory, () => tab);
  const owner = { accountId: "ana", workspaceId: "shop" };
  const list = ticketOrder([{ id: "z" }, { id: "a" }], "z");
  const key = pages().savePage(owner, list);
  pages().savePage(owner, step(list, 1), key);
  expect(pages().page(owner, key)).toEqual({
    ids: ["z", "a"],
    row: "a",
    index: 1,
  });
  pages().forget(() => true);
  expect(pages().page(owner, key)).toBeNull();
});
