import { expect, test } from "vitest";
import { messageNeighbor } from "./focus";

test("the only message leaves focus in its own writer or on the read-only list", () => {
  const writer = {};
  const list = {};
  let writable = true;
  const history = {
    parentElement: {
      querySelector: (selector: string) =>
        writable && selector.includes("textarea") ? writer : null,
    },
    querySelectorAll: () => [row],
  };
  const row = {
    closest: (selector: string) => (selector === ".history" ? history : list),
  } as unknown as HTMLElement;
  expect(messageNeighbor(row)).toBe(writer);
  writable = false;
  expect(messageNeighbor(row)).toBe(list);
});
