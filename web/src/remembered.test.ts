import { expect, test } from "vitest";
import { createRemembered } from "./remembered";

function memory() {
  const kept = new Map<string, string>();
  return {
    get length() {
      return kept.size;
    },
    key: (at: number) => [...kept.keys()][at] ?? null,
    getItem: (key: string) => kept.get(key) ?? null,
    setItem: (key: string, value: string) => kept.set(key, value),
    removeItem: (key: string) => kept.delete(key),
    clear: () => kept.clear(),
  } as Storage;
}
const ana = { accountId: "ana", workspaceId: "1" };
const bo = { accountId: "bo", workspaceId: "1" };

test("forgets one person and keeps the others, and what says nothing about anybody", () => {
  const [lasting, ofTab] = [memory(), memory()];
  const all = createRemembered(
    () => lasting,
    () => ofTab,
  );
  lasting.setItem("theme", "dark");
  lasting.setItem("workngn-told", "[]");
  for (const owner of [ana, bo]) {
    all.saveList("places", owner, ["c/1"]);
    all.saveList("told", owner, ["9"]);
  }
  const page = all.savePage(ana, { words: "plan" });
  expect(all.page(ana, page)).toEqual({ words: "plan" });
  expect(all.page(bo, page)).toBeNull();
  all.forget(({ accountId }) => accountId === "ana");
  expect(all.list("places", ana)).toEqual([]);
  expect(all.list("told", ana)).toEqual([]);
  expect(all.page(ana, page)).toBeNull();
  expect(all.list("told", bo)).toEqual(["9"]);
  all.forget(() => true);
  expect([lasting.length, lasting.getItem("theme")]).toEqual([1, "dark"]);
  expect(ofTab.length).toBe(0);
});

test("forgets one workspace", () => {
  const [lasting, ofTab] = [memory(), memory()];
  const all = createRemembered(
    () => lasting,
    () => ofTab,
  );
  const other = { ...ana, workspaceId: "2" };
  all.saveList("places", ana, ["c/1"]);
  all.saveList("places", other, ["c/2"]);
  all.forget(({ workspaceId }) => workspaceId === "1");
  expect(all.list("places", ana)).toEqual([]);
  expect(all.list("places", other)).toEqual(["c/2"]);
});

test("works without storage, and still finds the page to go back to", () => {
  const blocked = () => {
    throw new Error("blocked");
  };
  const all = createRemembered(blocked, blocked);
  all.saveList("places", ana, ["c/1"]);
  expect(all.list("places", ana)).toEqual([]);
  const page = all.savePage(ana, { words: "plan" });
  expect(all.page(ana, page)).toEqual({ words: "plan" });
  all.forget(() => true);
  expect(all.page(ana, page)).toBeNull();
});

test("something odd in the store counts as nothing", () => {
  const lasting = memory();
  const all = createRemembered(() => lasting, memory);
  for (const odd of ["broken", '{"odd":1}']) {
    lasting.setItem("places.ana.1", odd);
    expect(all.list("places", ana)).toEqual([]);
  }
});
