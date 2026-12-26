import { expect, test } from "vitest";
import {
  hint,
  isSingle,
  keyText,
  matchKey,
  nextUnread,
  shortcuts,
  singleKeys,
} from "./shortcuts";

const press = (
  key: string,
  extra: Partial<KeyboardEvent> = {},
  prefix = false,
  enabled = true,
  writing = false,
) => matchKey({ key, ...extra } as KeyboardEvent, prefix, enabled, writing);

test("each shortcut has its own keys", () => {
  // Those of one control never run across the page, so Escape can stand there more than once.
  const keys = shortcuts.filter((one) => !one.local).map((one) => one.keys);
  expect(new Set(keys).size).toBe(keys.length);
  expect(press("Enter")).toBeUndefined();
  expect(press("i", { isComposing: true }, true)).toBeUndefined();
  expect(press("i", {}, true, false)).toBeUndefined();
  expect(press("i", {}, true, true, true)).toBeUndefined();
  expect(press("?", { shiftKey: true })).toBe("help");
  expect(press("/")).toBe("search");
  expect(press("g")).toBe("prefix");
  expect(press("i", {}, true)).toBe("inbox");
  expect(press("M", {}, true)).toBe("mine");
  expect(press("m")).toBeUndefined();
  expect(press("Escape")).toBe("read");
  for (const [key, id] of Object.entries({
    c: "create",
    a: "assignee",
    p: "priority",
    s: "status",
    i: "take",
    l: "labels",
  })) {
    expect(press(key, { code: "KeyZ" })).toBe(id);
  }
  expect(keyText("jump", true)).toBe("⌘K");
  expect(keyText("jump", false)).toBe("Ctrl+K");
  expect(keyText("next", true)).toBe("⌥⇧↓");
  expect(keyText("previous", false)).toBe("Alt+Shift+↑");
  expect(keyText("inbox")).toBe("G then I");
  expect(keyText("actions", false)).toBe("← or →");
});

test("writing, composition, modifiers and the device switch protect plain keys", () => {
  for (const key of ["a", "s", "p", "i", "l", "c", "g", "?", "/"]) {
    expect(press(key, {}, false, true, true)).toBeUndefined();
    for (const flag of [
      "altKey",
      "metaKey",
      "ctrlKey",
      "isComposing",
      "repeat",
      "defaultPrevented",
    ])
      expect(press(key, { [flag]: true })).toBeUndefined();
    expect(press(key, { keyCode: 229 })).toBeUndefined();
    expect(press(key, {}, false, false)).toBeUndefined();
  }
  expect(press("Escape", {}, false, false)).toBeUndefined();
  for (const key of ["ArrowUp", "ArrowDown"]) {
    expect(press(key)).toBeUndefined();
    expect(
      press(key, { altKey: true, shiftKey: true }, false, false, true),
    ).toBe(key === "ArrowUp" ? "previous" : "next");
  }
});

test("wrap through unread places in menu order, skipping the current one", () => {
  const rows = [
    { href: "a", unread: true },
    { href: "b", unread: false },
    { href: "c", unread: true },
  ];
  expect(nextUnread(rows, "b", 1)).toBe("c");
  expect(nextUnread(rows, "b", -1)).toBe("a");
  expect(nextUnread(rows, "c", 1)).toBe("a");
  expect(nextUnread(rows, "a", -1)).toBe("c");
  expect(nextUnread(rows, "", -1)).toBe("c");
  expect(nextUnread(rows.slice(0, 2), "a", 1)).toBeUndefined();
});

test("a hint names the keys, and none that is switched off", () => {
  expect(hint("status")).toEqual({
    "data-shortcut": "status",
    "aria-keyshortcuts": "S",
    title: "Choose the status (S)",
  });
  // A space would mean "G or I" there.
  expect(hint("inbox")["aria-keyshortcuts"]).toBeUndefined();
  expect(hint("inbox").title).toBe("Go to the inbox (G then I)");
  singleKeys.turn(false);
  expect(hint("status").title).toBeUndefined();
  expect(hint("jump").title).toContain("K)");
  singleKeys.turn(true);
  expect(hint("status").title).toBeDefined();
  // Escape goes with the switch where it works on the whole page, and stays in a window.
  expect([isSingle("read"), isSingle("close"), isSingle("next")]).toEqual([
    true,
    false,
    false,
  ]);
});

test("the typed character counts, on every keyboard", () => {
  const shiftKey = true;
  for (const code of ["Slash", "Minus", "KeyM"]) // American, German, French
    expect(press("?", { code, shiftKey })).toBe("help");
  for (const code of ["Digit7", "Period"]) // German, French
    expect(press("/", { code, shiftKey })).toBe("search");
  expect(press("a", { code: "KeyQ" })).toBe("assignee"); // French
  expect(press("m", { code: "Semicolon" }, true)).toBe("mine"); // French
  expect(press("q", { code: "KeyA" })).toBeUndefined();
});
