import { expect, test } from "vitest";
import { pretendDesktop } from "./pretendDesktop";

const folders = (...prefixes: string[]) => ({
  page: "folders",
  folders: {
    state: "list",
    text: "Ready",
    list: prefixes.map((prefix) => ({
      prefix,
      project: "Same",
      allowed: true,
      folder: [prefix],
    })),
  },
});

test("Rules follows its project, then the next project, then the heading", () => {
  const { show, one, active, calls } = pretendDesktop();
  const rules = (index: number) =>
    one("f-list").children[index]?.find("button")[1];
  const projects = Array.from({ length: 60 }, (_, i) => `P${i}`);
  show(folders(...projects));
  const pressed = rules(48);
  pressed?.focus();
  show(folders("NEW", ...projects));
  expect(active() === rules(49)).toBe(true);
  pressed?.fire("click");
  expect(calls.at(-1)?.content).toEqual({ prefix: "P48" });
  show(folders("NEW", "P49", "P50"));
  expect(active() === rules(1)).toBe(true);
  show(folders("NEW"));
  expect(active()?.tag).toBe("h1");
  show({ page: "setup" });
  show(folders(...projects));
  expect(active()?.page).toBe("folders");
  expect(active()?.tag).toBe("h1");
});

test("server Open stays on its address even when Remove disappears", () => {
  const { show, one, active, calls } = pretendDesktop();
  const address = "https://example.com";
  const servers = (current: boolean) => ({
    page: "servers",
    servers: [{ address, current }],
    here: current ? "yes" : "later",
  });
  show(servers(false));
  one("s-servers").find("button").at(-1)?.focus();
  show(servers(true));
  expect(active() === one("s-servers").find("button").at(-1)).toBe(true);
  active()?.fire("click");
  expect(calls.at(-1)?.content).toEqual({ address });
});

test("backups keep Open by file even when the time label changes, and repeat no result", () => {
  const { show, one, active } = pretendDesktop();
  const saved = {
    name: "a",
    made: 60000,
    opens: true,
    why: "saved",
    size: 1000,
    files: 1,
    path: "/a",
  };
  const other = { ...saved, name: "b", made: 65000 };
  const view = (list: object[]) => ({
    page: "backups",
    backups: { runs: true, saved, list },
  });
  show(view([saved]));
  const result = one("b-result").children[0];
  one("b-mine").find("button")[0]?.focus();
  show(view([other, saved]));
  expect(active() === one("b-mine").find("button")[1]).toBe(true);
  expect(one("b-result").children[0] === result).toBe(true);
  show(view([other, { ...saved, opens: false }]));
  expect(active()?.tag).toBe("h1");
});

const servers = (...addresses: string[]) => ({
  page: "servers",
  servers: addresses.map((address) => ({ address, current: false })),
  here: "later",
});

test("a second Enter doesn't remove the server that comes next", async () => {
  const { show, one, active, calls, wait } = pretendDesktop();
  show(servers("https://a.example.com", "https://b.example.com"));
  wait();
  one("s-servers").find("button")[0]?.focus();
  active()?.press();
  expect(calls.at(-1)?.content).toEqual({ address: "https://a.example.com" });
  const before = calls.length;
  calls.at(-1)?.answer();
  await Promise.resolve();
  show(servers("https://b.example.com"));
  expect(active()?.getAttribute("aria-label")).toBe(
    "Remove https://b.example.com",
  );
  active()?.press();
  expect(calls.length).toBe(before);
  wait();
  active()?.press({ repeat: true }); // the key is still held
  expect(calls.length).toBe(before);
  active()?.press();
  expect(calls.at(-1)?.content).toEqual({ address: "https://b.example.com" });
});

test("a click right after the list moved acts on no row", async () => {
  const { show, one, calls, wait } = pretendDesktop();
  const rules = (index: number) =>
    one("f-list").children[index]?.find("button")[1];
  show(folders("A", "B"));
  wait();
  const before = calls.length;
  show(folders("NEW", "A", "B"));
  rules(1)?.press({ detail: 1 });
  expect(calls.length).toBe(before);
  // The keyboard is still on the row that the person chose.
  rules(1)?.focus();
  show(folders("NEWER", "NEW", "A", "B"));
  rules(2)?.press();
  expect(calls.at(-1)?.content).toEqual({ prefix: "A" });
  calls.at(-1)?.answer();
  await Promise.resolve();
  wait();
  show(folders("NEWER", "NEW", "A", "B")); // the same again moves nothing
  rules(3)?.press({ detail: 1 });
  expect(calls.at(-1)?.content).toEqual({ prefix: "B" });
});

test("words that appear above a list count as a move too", () => {
  const { show, one, wait } = pretendDesktop();
  const saved = { name: "a", made: 60000, opens: true, why: "saved", size: 1 };
  const view = (more: object) => ({
    page: "backups",
    backups: { runs: true, list: [saved], ...more },
  });
  show(view({}));
  wait();
  show(view({ reason: "other", text: "Try again." }));
  one("b-mine").find("button")[0]?.press({ detail: 1 });
  expect(one("restore").hidden).toBe(true);
  wait();
  one("b-mine").find("button")[0]?.press({ detail: 1 });
  expect(one("restore").hidden).toBe(false);
});

test("a repeat keeps the same buttons and program checks keep the same action", () => {
  const { show, one, active } = pretendDesktop();
  show(folders("A"));
  const first = one("f-list").children[0];
  show(folders("A"));
  expect(one("f-list").children[0] === first).toBe(true);
  const line = { name: "Git", text: "missing", help: "git", can: [] };
  const setup = (lines: object[]) => ({
    page: "setup",
    setup: { state: "done", lines },
  });
  show(setup([line]));
  one("s-lines").find("button")[0]?.focus();
  show(setup([{ ...line, name: "Other" }, line]));
  expect(active() === one("s-lines").find("button")[1]).toBe(true);
  const tool = { name: "Program", tool: "program", ready: true };
  const coding = (version: string) => ({
    page: "coding",
    coding: { state: "done", list: [{ ...tool, version }], others: [] },
  });
  show(coding("1"));
  one("o-list").find("button")[0]?.focus();
  show(coding("2"));
  expect(active() === one("o-list").find("button")[0]).toBe(true);
});

test("news keeps drafts and focus until the person leaves the form", () => {
  const { show, one, active } = pretendDesktop();
  const choose = { page: "choose", address: "https://example.com", back: true };
  const name = { page: "local", local: { step: "name" } };
  const typed = { minutes: "60", cost: "10", day: "50" };
  const limits = {
    page: "folders",
    folders: {
      state: "limits",
      number: 1,
      limits: { typed, most: typed, risks: [], problem: "" },
    },
  };
  for (const [view, id] of [
    [choose, "address"],
    [name, "n-name"],
    [limits, "l-day"],
  ] as const) {
    show(view);
    one(id).focus();
    one(id).value = "12";
    show({ ...view, problem: "Try again" });
    expect(one(id).value).toBe("12");
    expect(active() === one(id)).toBe(true);
  }
  show(choose);
  expect(one("address").value).toBe(choose.address);
});
