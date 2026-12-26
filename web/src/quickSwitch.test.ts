import { expect, test, vi } from "vitest";
import type { Channel } from "./channels";
import type { Conversation } from "./direct";
import type { Person } from "./members";
import type { Project } from "./projects";
import { sayAfterPause } from "./QuickSwitcher";
import {
  createLastPlaces,
  findPlaces,
  placeAt,
  placesOf,
  ticketPlace,
} from "./quickSwitch";
import { createRemembered } from "./remembered";
import { isShortcut } from "./shortcuts";
import type { Ticket } from "./tickets";

const channel = (id: string, name: string, change: Partial<Channel> = {}) =>
  ({ id, name, archived: false, joined: true, ...change }) as Channel;
const person = (id: string, name: string, joinedAt = "2027-01-02T09:00:00Z") =>
  ({ id, name, role: "member", joinedAt }) as Person;
const talk = (id: string, ...names: string[]) =>
  ({
    id,
    closed: false,
    people: names.map((name) => ({ id: name.toLowerCase(), name })),
  }) as Conversation;
const project = (id: string, prefix: string, name: string, home = "c1") =>
  ({ id, prefix, name, homeChannelId: home }) as Project;

const here = {
  base: "/w/1",
  accountId: "ana",
  channels: [channel("c1", "general"), channel("c2", "design-team")],
  conversations: [talk("d1", "Bo"), talk("d2", "Bo", "Cy")],
  people: [person("ana", "Ana"), person("bo", "Bo"), person("cy", "Cy")],
  projects: [project("p1", "PAY", "Checkout")],
  workspaces: [{ id: "2", name: "Garden" }],
};
const names = (places: { name: string }[]) => places.map(({ name }) => name);

test("every place has a name, a kind and a way there", () => {
  expect(
    placesOf(here).map(({ name, note, to, start }) => [
      name,
      note,
      to ?? start,
    ]),
  ).toEqual([
    ["general", "Channel", "/w/1/c/c1"],
    ["design-team", "Channel", "/w/1/c/c2"],
    ["Bo", "Person", "/w/1/c/d1"], // their conversation, and nobody is there twice
    ["Cy", "Person", "cy"], // without a conversation yet, it has to start one
    ["Bo, Cy", "Direct message", "/w/1/c/d2"],
    ["PAY Checkout", "Project", "/w/1/p/p1"],
    ["Garden", "Workspace", "/w/2"],
  ]);
});

test("what is set aside says so, and equal names can be told apart", () => {
  const places = placesOf({
    ...here,
    channels: [channel("c1", "old", { archived: true })],
    conversations: [talk("d3", "Di")], // no longer in the workspace
    people: [
      person("bo", "Bo", "2027-01-02T12:00:00Z"),
      person("b2", "bo", "2027-03-04T12:00:00Z"),
    ],
  });
  const day = new Intl.DateTimeFormat(undefined, { dateStyle: "long" });
  expect(places.map(({ note }) => note)).toEqual([
    "Archived channel",
    `joined ${day.format(new Date("2027-01-02T12:00:00Z"))}`,
    `joined ${day.format(new Date("2027-03-04T12:00:00Z"))}`,
    "Direct message",
    "Archived project",
    "Workspace",
  ]);
});

test("finds beginnings first, in any order, and without accents", () => {
  const places = placesOf({
    ...here,
    channels: [
      channel("c1", "redesign"),
      channel("c2", "new-design"),
      channel("c3", "design"),
    ],
    people: [person("j", "João Silva")],
    conversations: [],
  });
  expect(names(findPlaces(places, "design", []))).toEqual([
    "design",
    "new-design",
    "redesign",
  ]);
  expect(names(findPlaces(places, "#new", []))).toEqual(["new-design"]);
  expect(names(findPlaces(places, "@silva joa", []))).toEqual(["João Silva"]);
  expect(names(findPlaces(places, "pay", []))).toEqual(["PAY Checkout"]);
  expect(findPlaces(places, "nothing like it", [])).toEqual([]);
  // Between equally good ones, the place used last comes first.
  const two = placesOf({
    ...here,
    channels: [channel("c1", "team-a"), channel("c2", "team-b")],
  });
  expect(names(findPlaces(two, "team", ["c/c2"])).slice(0, 2)).toEqual([
    "team-b",
    "team-a",
  ]);
});

test("an exact name comes before eight longer names, with recent places first within ties", () => {
  const places = placesOf({
    ...here,
    channels: Array.from({ length: 8 }, (_, i) =>
      channel(String(i), `ann-${i}`),
    ),
    people: [person("a", "Ánn"), person("b", "Ann")],
  });
  const found = findPlaces(places, "ANN", ["c/7", "person/b"]);
  expect(found).toHaveLength(8);
  expect(names(found).slice(0, 3)).toEqual(["Ann", "Ánn", "ann-7"]);
});

test("a ticket has its number in its name", () => {
  const ticket = { id: "t1", projectId: "p1", number: 12, title: "Slow" };
  expect(ticketPlace("/w/1", ticket as Ticket, here.projects)).toMatchObject({
    key: "t/t1",
    number: "PAY-12",
    to: "/w/1/p/p1/t/t1",
  });
  expect(ticketPlace("/w/1", ticket as Ticket, [])).toBeUndefined();
});

test("knows the place behind an address", () => {
  expect(placeAt("/w/1/c/c1")).toBe("c/c1");
  expect(placeAt("/w/1/c/c1/t/m1")).toBe("c/c1"); // a thread belongs to its channel
  expect(placeAt("/w/1/p/p1")).toBe("p/p1");
  expect(placeAt("/w/1/p/p1/board")).toBe("p/p1");
  expect(placeAt("/w/1/p/p1/t/t1")).toBe("t/t1");
  expect(placeAt("/w/1/p/p1/board/t/t1")).toBe("t/t1");
  expect(placeAt("/w/1/inbox")).toBeUndefined();
});

function memory(): Storage {
  const kept = new Map<string, string>();
  return {
    get length() {
      return kept.size;
    },
    key: (n: number) => [...kept.keys()][n] ?? null,
    getItem: (key: string) => kept.get(key) ?? null,
    setItem: (key: string, value: string) => kept.set(key, value),
    removeItem: (key: string) => kept.delete(key),
    clear: () => kept.clear(),
  } as Storage;
}

test("remembers the last places of each person", () => {
  const store = memory();
  const last = createLastPlaces(
    createRemembered(
      () => store,
      () => store,
    ),
  );
  for (const key of ["c/1", "p/1", "c/1"]) last.add("ana", "w", key);
  last.add("bo", "w", "c/9");
  expect(last.of("ana", "w")).toEqual(["c/1", "p/1"]);
  expect(last.of("ana", "other")).toEqual([]);
  for (let n = 0; n < 50; n++) last.add("ana", "w", `t/${n}`);
  expect(last.of("ana", "w")).toHaveLength(20);
  expect(last.of("bo", "w")).toEqual(["c/9"]);
});

test("Cmd+K on a Mac, Ctrl+K elsewhere", () => {
  const key = {
    key: "k",
    code: "KeyK",
    metaKey: false,
    ctrlKey: false,
    altKey: false,
    shiftKey: false,
  };
  const cmd = { ...key, metaKey: true };
  const ctrl = { ...key, ctrlKey: true };
  expect([isShortcut(cmd, true), isShortcut(cmd, false)]).toEqual([
    true,
    false,
  ]);
  // On a Mac, Ctrl+K deletes the rest of a line.
  expect([isShortcut(ctrl, true), isShortcut(ctrl, false)]).toEqual([
    false,
    true,
  ]);
  expect(isShortcut(key, true)).toBe(false);
  expect(isShortcut({ ...cmd, shiftKey: true }, true)).toBe(false);
  expect(isShortcut({ ...cmd, isComposing: true }, true)).toBe(false);
  expect(isShortcut({ ...ctrl, keyCode: 229 }, false)).toBe(false);
  expect(isShortcut({ ...ctrl, altKey: true }, false)).toBe(false);
  const altGr = {
    ...ctrl,
    getModifierState: (key: string) => key === "AltGraph",
  };
  expect(isShortcut(altGr, false)).toBe(false);
  expect(isShortcut({ ...cmd, key: "л" }, true)).toBe(true); // a Russian keyboard
  expect(isShortcut({ ...cmd, key: "t" }, true)).toBe(false); // the key is elsewhere, as on Dvorak
});

test("a group is found by the beginning of its Arabic or Hebrew names", () => {
  const places = placesOf({
    ...here,
    conversations: [talk("d8", "Bo", "نور"), talk("d9", "نور", "טל")],
  });
  const found = (typed: string) =>
    findPlaces(places, typed, []).map(({ key }) => key);
  expect(found("نور")).toEqual(["c/d9", "c/d8"]);
  expect(found("نور, טל")).toEqual(["c/d9"]);
});

test("only the last result count is spoken after typing stops", () => {
  vi.useFakeTimers();
  try {
    const say = vi.fn();
    const cancel = sayAfterPause(12, say);
    vi.advanceTimersByTime(100);
    cancel();
    sayAfterPause(3, say);
    vi.advanceTimersByTime(100);
    expect(say).not.toHaveBeenCalled();
    vi.runAllTimers();
    expect(say).toHaveBeenCalledExactlyOnceWith("3 to choose from.");
  } finally {
    vi.useRealTimers();
  }
});

test("quoted names and punctuation find the same places as separate words", () => {
  const places = placesOf(here);
  for (const words of ['"#design-team"', '"team" "des"', "team.des"]) {
    expect(names(findPlaces(places, words, []))).toEqual(["design-team"]);
  }
  expect(names(findPlaces(places, '"@Bo"', []))).toEqual(["Bo", "Bo, Cy"]);
  expect(findPlaces(places, '"design" missing', [])).toEqual([]);
});

test("another workspace cannot push a local name out of Jump to", () => {
  const channels = Array.from({ length: 8 }, (_, i) =>
    channel(String(i), `shop-${i}`),
  );
  const local = placesOf({ ...here, channels, workspaces: [] });
  const all = placesOf({
    ...here,
    channels,
    workspaces: [{ id: "2", name: "Shop" }],
  });
  const matches = findPlaces(all, "shop", []);
  expect(matches[0]?.sign).toBe("workspace");
  expect(matches.filter((one) => one.sign !== "workspace")).toEqual(
    findPlaces(local, "shop", []),
  );
});
