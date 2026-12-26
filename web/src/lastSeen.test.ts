import { expect, test } from "vitest";
import { createLastSeen, markOld, oldSince, oldText } from "./lastSeen";
import { createRemembered } from "./remembered";

const ana = { accountId: "ana", workspaceId: "1" };
const bo = { accountId: "bo", workspaceId: "1" };
type Text = { text: string; in: string[] } | "gone";
const needs = (value: Text) => (value === "gone" ? undefined : value.in);

function setup() {
  const news = new EventTarget();
  const clock = { now: 1 };
  const seen = createLastSeen(() => clock.now, news);
  const at = (key: string, owner = ana) =>
    seen.of(owner).place<Text>(key, needs);
  const lists = (...ids: string[]) => ids.map((id) => ({ id }));
  return { news, clock, seen, at, lists };
}

test("keeps the last 20 places, and looking at one counts too", () => {
  const { at } = setup();
  for (let n = 1; n <= 20; n++) at(`c${n}`).keep({ text: `${n}`, in: [] });
  expect(at("c1").find()?.value).toEqual({ text: "1", in: [] });
  at("c21").keep({ text: "21", in: [] });
  expect(at("c1").find()).toBeDefined();
  expect(at("c2").find()).toBeUndefined();
  expect(at("c3").find()).toBeDefined();
});

test("a ticket and its runs are one place", () => {
  const { at } = setup();
  at("ticket/1").keep({ text: "PAY-1", in: [] });
  at("ticket/1#runs").keep({ text: "Run 1", in: [] });
  for (let n = 1; n <= 19; n++) at(`c${n}`).keep({ text: `${n}`, in: [] });
  expect(at("ticket/1").find()).toBeDefined();
  expect(at("ticket/1#runs").find()).toBeDefined();
  at("c20").keep({ text: "20", in: [] });
  expect(at("c1").find()).toBeUndefined();
  for (let n = 21; n <= 39; n++) at(`c${n}`).keep({ text: `${n}`, in: [] });
  expect(at("ticket/1").find()).toBeUndefined();
  expect(at("ticket/1#runs").find()).toBeUndefined();
});

test("belongs to one person in one workspace", () => {
  const { at } = setup();
  at("c1").keep({ text: "Ana's", in: [] });
  expect(at("c1", bo).find()).toBeUndefined();
  expect(at("c1", { ...ana, workspaceId: "2" }).find()).toBeUndefined();
});

test("goes with everything else about a person or a workspace, and is never stored", () => {
  const stored: string[] = [];
  const store = {
    length: 0,
    key: () => null,
    setItem: (key: string) => stored.push(key),
  } as unknown as Storage;
  const { seen, at } = setup();
  const all = createRemembered(
    () => store,
    () => store,
    seen,
  );
  const other = { ...ana, workspaceId: "2" };
  for (const owner of [ana, other, bo])
    at("c1", owner).keep({ text: "Secret", in: [] });
  all.forget(({ workspaceId }) => workspaceId === "2"); // she lost it
  expect(at("c1", other).find()).toBeUndefined();
  expect(at("c1").find()).toBeDefined();
  all.forget(({ accountId }) => accountId !== "bo"); // Bo signs in
  expect(at("c1").find()).toBeUndefined();
  expect(at("c1", bo).find()).toBeDefined();
  expect(stored).toEqual([]);
});

test("a lost channel takes along everything that it decides about, for good", () => {
  const { seen, at, lists } = setup();
  const of = seen.of(ana);
  of.sees("channels", lists("general", "secret"));
  of.sees("direct", lists("talk"));
  at("ticket").keep({ text: "PAY-1", in: ["general", "secret"] });
  at("general").keep({ text: "Hi", in: ["general"] });
  at("talk").keep({ text: "Lunch?", in: ["talk"] });
  at("secret", bo).keep({ text: "Bo's", in: ["secret"] });
  let told = 0;
  at("ticket").watch(() => told++);
  of.sees("channels", lists("general", "new"));
  expect(told).toBe(1);
  expect(at("ticket").find()).toBeUndefined();
  expect(at("general").find()).toBeDefined();
  expect(at("talk").find()).toBeDefined(); // another list decides about it
  expect(at("secret", bo).find()).toBeDefined();
  // A late answer doesn't bring it back. Only a new right does.
  at("ticket").keep({ text: "PAY-1", in: ["general", "secret"] });
  expect(at("ticket").find()).toBeUndefined();
  of.sees("channels", lists("general", "secret"));
  at("ticket").keep({ text: "PAY-1", in: ["general", "secret"] });
  expect(at("ticket").find()).toBeDefined();
});

test("an answer that it's gone ends the copy", () => {
  const { at } = setup();
  at("ticket").keep({ text: "PAY-1", in: [] });
  at("ticket").keep("gone");
  expect(at("ticket").find()).toBeUndefined();
});

test("knows up to when a copy was right", () => {
  const { news, clock, at } = setup();
  at("c1").keep({ text: "Hi", in: [] });
  clock.now = 5;
  at("c1").leave(); // until then, the page heard of every change
  expect(at("c1").find()?.at).toBe(5);
  clock.now = 6;
  news.dispatchEvent(new Event("lost"));
  clock.now = 9;
  news.dispatchEvent(new Event("lost"));
  at("c1").leave();
  expect(at("c1").find()?.at).toBe(6);
  news.dispatchEvent(new Event("answered"));
  at("c1").leave();
  expect(at("c1").find()?.at).toBe(9);
});

test("the page says since when the oldest thing on it may be old", () => {
  expect(oldSince()).toBeUndefined();
  const ends = [markOld(7), markOld(3)];
  expect(oldSince()).toBe(3);
  for (const end of ends) end();
  expect(oldSince()).toBeUndefined();
  const at = new Date(2026, 11, 25, 8, 23);
  expect(oldText(at.getTime(), at, "en-GB")).toBe(
    "The server can't be reached. What you see is from 08:23 and may be old. This page keeps trying.",
  );
  const later = new Date(2026, 11, 26);
  expect(oldText(at.getTime(), later, "en-GB")).toContain("25 Dec 2026");
});
