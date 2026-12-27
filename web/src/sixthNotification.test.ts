import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { showInApp } from "./desktopApp";
import { createHeld } from "./heldNotices";
import type { InboxRow } from "./inbox";
import { manyNotice, type Notice } from "./teller";

const limited = "Too many notifications. Wait a minute.";
const off =
  "Notifications are turned off for this app in the system's settings.";

beforeEach(() => {
  vi.useFakeTimers();
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

/** The app as it is: at most five in any minute, for all workspaces together. */
function desktop(refusal = limited) {
  const shown: string[] = [];
  let times: number[] = [];
  const invoke = vi.fn(async (_request: string, { title }: Notice) => {
    times = times.filter((time) => Date.now() - time < 60_000);
    if (times.length >= 5) throw refusal;
    times.push(Date.now());
    shown.push(title);
  });
  vi.stubGlobal("window", { __TAURI_INTERNALS__: { invoke } });
  return { shown, invoke };
}

function workspace(base = "/w/a") {
  const now = {
    open: [] as InboxRow[],
    ok: true,
    wanted: true as boolean | undefined,
    at: "",
  };
  const held = createHeld({
    list: async () =>
      now.ok
        ? { ok: true, rows: now.open, earlier: false }
        : { ok: false, message: "No." },
    isWanted: () => now.wanted,
    isLookedAt: ({ id }) => id === now.at,
    manyNotice: (count) => manyNotice(count, base),
    show: showInApp,
  });
  /** Something new in the inbox, which gets a notification of its own. */
  async function get(...ids: string[]) {
    for (const id of ids) {
      now.open = [
        { id, kind: "mention", createdAt: "", done: false },
        ...now.open,
      ];
      await held.show({ id, title: id, text: "", page: base }, [id]);
    }
  }
  const settle = (id: string) => {
    now.open = now.open.filter((row) => row.id !== id);
  };
  return { now, held, get, settle };
}

const minute = () => vi.advanceTimersByTimeAsync(60_000);

test("what the app leaves out comes a minute later as one, without what was read meanwhile", async () => {
  const { shown } = desktop();
  const { get, settle, now } = workspace();
  await get("1", "2", "3", "4", "5", "6", "7", "8", "9");
  expect(shown).toEqual(["1", "2", "3", "4", "5"]);
  settle("7");
  now.at = "8";
  await vi.advanceTimersByTimeAsync(59_999);
  expect(shown).toHaveLength(5);
  await vi.advanceTimersByTimeAsync(1);
  expect(shown.slice(5)).toEqual(["2 new things in your inbox"]);
  await minute();
  expect(shown).toHaveLength(6);
});

test("a mention still counts when a newer reply stands for its thread, and a group counts each item once", async () => {
  const { shown } = desktop();
  const { get, held, now } = workspace();
  await get("1", "2", "3", "4", "5", "6", "7");
  await held.show(manyNotice(4, "/w/a"), ["6", "7", "8", "9"]);
  const [seven, six] = now.open;
  now.open = [
    {
      ...six,
      id: "9",
      kind: "reply",
      group: { mention: { id: "6" } },
    } as InboxRow,
    seven as InboxRow,
  ];
  await minute();
  expect(shown.slice(5)).toEqual(["3 new things in your inbox"]);
});

test("nothing follows if all of it is read, notifications are paused, or the person has left", async () => {
  for (const leave of ["read", "pause", "sign out"]) {
    const { shown } = desktop();
    const { get, settle, now, held } = workspace();
    await get("1", "2", "3", "4", "5", "6");
    if (leave === "read") settle("6");
    if (leave === "pause") now.wanted = false;
    if (leave === "sign out") held.stop();
    await minute();
    await minute();
    expect(shown, leave).toHaveLength(5);
  }
});

test("if notifications are turned off on the computer, nothing is tried again", async () => {
  const { invoke } = desktop(off);
  const { get } = workspace();
  await get("1", "2", "3", "4", "5", "6");
  await minute();
  expect(invoke).toHaveBeenCalledTimes(6);
});

test("it waits while the page doesn't know the person's choice, as after a lost connection", async () => {
  const { shown } = desktop();
  const { get, now } = workspace();
  await get("1", "2", "3", "4", "5", "6");
  now.wanted = undefined;
  await minute();
  expect(shown).toHaveLength(5);
  now.wanted = true;
  await minute();
  expect(shown.slice(5)).toEqual(["1 new thing in your inbox"]);
});

test("it waits longer while the server can't be reached, or the app still has too many", async () => {
  const { shown } = desktop();
  const [a, b] = [workspace(), workspace("/w/b")];
  await a.get("1", "2", "3", "4", "5", "6");
  await b.get("7");
  a.now.ok = false;
  await minute();
  expect(shown.slice(5)).toEqual(["1 new thing in your inbox"]); // of b
  a.now.ok = true;
  await b.get("8", "9", "10", "11");
  await vi.advanceTimersByTimeAsync(59_000);
  await b.get("12"); // it takes the last place again
  await minute();
  await minute();
  expect(
    shown.filter((title) => title === "1 new thing in your inbox").length,
  ).toBeGreaterThanOrEqual(2);
});
