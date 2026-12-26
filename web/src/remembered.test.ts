import { expect, test } from "vitest";
import { memory } from "./pretendStorage";
import { createRemembered } from "./remembered";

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
  all.saveUnsent(ana, { drafts: ["Half a"] });
  expect(all.unsent(ana)).toEqual({ drafts: ["Half a"] });
  expect(all.unsent(bo)).toBeNull();
  all.forget(({ accountId }) => accountId === "ana");
  expect(all.list("places", ana)).toEqual([]);
  expect(all.list("told", ana)).toEqual([]);
  expect(all.page(ana, page)).toBeNull();
  expect(all.unsent(ana)).toBeNull();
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

test("in a full store, what people wrote goes before their places in lists", () => {
  const ofTab = memory();
  const put = ofTab.setItem;
  ofTab.setItem = (key, value) => {
    const others = Array.from({ length: ofTab.length }, (_, n) => ofTab.key(n));
    const used = others
      .filter((one) => one !== null && one !== key)
      .reduce((sum, one) => sum + (ofTab.getItem(one ?? "")?.length ?? 0), 0);
    if (used + value.length > 100) throw new Error("full");
    put(key, value);
  };
  const all = createRemembered(memory, () => ofTab);
  const page = all.savePage(ana, { row: "a".repeat(80) });
  all.saveUnsent(ana, { drafts: ["Half a sentence"] });
  const afterReload = createRemembered(memory, () => ofTab);
  expect(afterReload.unsent(ana)).toEqual({ drafts: ["Half a sentence"] });
  expect(all.page(ana, page)).toEqual({ row: "a".repeat(80) });
  all.forget(() => true);
  expect(all.page(ana, page)).toBeNull();
  expect(ofTab.length).toBe(0);
});

test("reading holds only numbers for this person, workspace and run until sign-out", () => {
  const store = memory();
  const all = createRemembered(() => store);
  const reading = { read: [2], open: [1, 3], file: 3, offset: 72 };
  const extra = { ...reading, name: "private.txt" };
  all.saveReading(ana, "run", extra);
  expect(all.reading(ana, "run")).toEqual(reading);
  expect(all.reading(bo, "run")).toBeNull();
  expect(all.reading({ ...ana, workspaceId: "2" }, "run")).toBeNull();
  expect(all.reading(ana, "next")).toBeNull();
  expect(store.getItem(store.key(0) ?? "")).not.toContain("private.txt");
  all.forget(() => true);
  expect(store.length).toBe(0);
});
