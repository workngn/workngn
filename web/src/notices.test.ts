import { expect, test, vi } from "vitest";
import {
  claimIn,
  isWanted,
  morningAfter,
  permissionIn,
  permissionNow,
  readChoice,
} from "./notices";

const asked = (permission: string) => ({ Notification: { permission } });

test("what this browser allows", () => {
  const safe = { isSecureContext: true, navigator: { userAgent: "Mac" } };
  expect(permissionIn({ ...safe, ...asked("default") })).toBe("ask");
  expect(permissionIn({ ...safe, ...asked("granted") })).toBe("granted");
  expect(permissionIn({ ...safe, ...asked("denied") })).toBe("denied");
  expect(permissionIn(safe)).toBe("missing");
  // Over plain HTTP, browsers say "denied", but the person never said no.
  const plain = { ...safe, isSecureContext: false, ...asked("denied") };
  expect(permissionIn(plain)).toBe("insecure");
  const android = { ...safe, navigator: { userAgent: "Linux; Android 16" } };
  expect(permissionIn({ ...android, ...asked("granted") })).toBe("missing");
});

test("off and pauses", () => {
  const now = Date.parse("2027-01-02T09:00:00Z");
  expect(isWanted(undefined, now)).toBe(false); // the server hasn't said it yet
  expect(isWanted({ off: false, hideText: false }, now)).toBe(true);
  expect(isWanted({ off: true, hideText: false }, now)).toBe(false);
  const until = (pausedUntil: string) =>
    isWanted({ off: false, hideText: false, pausedUntil }, now);
  expect(until("2027-01-02T09:01:00Z")).toBe(false);
  expect(until("2027-01-02T08:59:00Z")).toBe(true);
});

test("until tomorrow morning", () => {
  const morning = new Date(2027, 0, 3, 8);
  expect(morningAfter(new Date(2027, 0, 2, 17, 0))).toEqual(morning);
  expect(morningAfter(new Date(2027, 0, 2, 7, 30, 30))).toEqual(morning);
});

test("the choice is found in the state", () => {
  const notifications = { off: true, hideText: false };
  expect(readChoice({ notifications })).toEqual(notifications);
  for (const bad of [undefined, null, {}, { notifications: { off: "no" } }])
    expect(readChoice(bad)).toBeUndefined();
});

test("each item is taken once, and old ones are forgotten", () => {
  let kept: string | null = null;
  const store = {
    getItem: () => kept,
    setItem: (_: string, value: string) => {
      kept = value;
    },
  };
  expect(claimIn(store, ["1", "2"])).toEqual(["1", "2"]);
  expect(claimIn(store, ["2", "3"])).toEqual(["3"]);
  claimIn(
    store,
    Array.from({ length: 500 }, (_, n) => `x${n}`),
  );
  expect(JSON.parse(kept ?? "")).toHaveLength(200);
  kept = "broken";
  expect(claimIn(store, ["1"])).toEqual(["1"]);
});

test("inside the desktop app, the browser is never asked", () => {
  vi.stubGlobal("window", { __TAURI_INTERNALS__: {} });
  expect(permissionNow()).toBe("app");
  vi.unstubAllGlobals();
});
