import { remembered } from "./remembered";

/** The one list of all shortcuts. The window, the hints and the keys themselves read it. */
export const groups = [
  "Everywhere",
  "Conversations",
  "Tickets",
  "Writing",
] as const;
type Group = (typeof groups)[number];
/**
 * "keys" are held together with a plus: "Alt+Shift+ArrowDown". Those with a space between them
 * are pressed one after the other: "G I". A shortcut that is "local" belongs to the control with
 * the keyboard, which listens itself. Its keys with a space are a choice: "ArrowUp ArrowDown".
 */
function shortcut<T extends string>(
  group: Group,
  id: T,
  keys: string,
  what: string,
  local = false,
) {
  return { group, id, keys, what, local };
}

export const shortcuts = [
  shortcut("Everywhere", "jump", "Mod+K", "Jump to any place"),
  shortcut("Everywhere", "search", "/", "Search"),
  shortcut("Everywhere", "inbox", "G I", "Go to the inbox"),
  shortcut("Everywhere", "mine", "G M", "Go to My work"),
  shortcut("Everywhere", "help", "?", "Show these shortcuts"),
  shortcut("Everywhere", "close", "Escape", "Close a window or panel", true),
  shortcut("Conversations", "next", "Alt+Shift+ArrowDown", "Next unread"),
  shortcut("Conversations", "previous", "Alt+Shift+ArrowUp", "Previous unread"),
  shortcut("Conversations", "read", "Escape", "Mark as read"),
  shortcut(
    "Conversations",
    "actions",
    "ArrowLeft ArrowRight",
    "Move along a message's buttons",
    true,
  ),
  shortcut("Tickets", "create", "C", "Create a ticket in this project"),
  shortcut("Tickets", "take", "I", "Assign it to yourself"),
  shortcut("Tickets", "assignee", "A", "Choose who does it"),
  shortcut("Tickets", "status", "S", "Choose the status"),
  shortcut("Tickets", "priority", "P", "Choose the priority"),
  shortcut("Tickets", "labels", "L", "Choose labels"),
  shortcut("Tickets", "move", "Space", "Pick up a ticket to move it", true),
  shortcut("Writing", "send", "Enter", "Send, or save an edit", true),
  shortcut("Writing", "line", "Shift+Enter", "Start a new line", true),
  shortcut("Writing", "pick", "Tab", "Take the marked name after @", true),
  shortcut("Writing", "cancel", "Escape", "Cancel an edit", true),
];
export type Action = (typeof shortcuts)[number]["id"];
export const onMac = /Mac|iPhone|iPad/.test(
  globalThis.navigator?.userAgent ?? "",
);
const pageKeys = shortcuts.filter((one) => !one.local);
function entry(id: Action) {
  const one = shortcuts.find((one) => one.id === id);
  if (!one) throw new Error("Unknown shortcut");
  return one;
}
/** Whether it goes with the switch in the window: a key without Cmd, Ctrl or Alt, for the whole page. */
export const isSingle = (id: Action) =>
  !entry(id).local && !/^(Mod|Alt)\+/.test(entry(id).keys);

type Cap = { sign: string; word: string };
const same = (sign: string): Cap => ({ sign, word: sign });
function capOf(key: string, mac: boolean): Cap {
  if (key === "Mod") return mac ? { sign: "⌘", word: "Command" } : same("Ctrl");
  if (key === "Alt") return mac ? { sign: "⌥", word: "Option" } : same("Alt");
  if (key === "Shift" && mac) return { sign: "⇧", word: "Shift" };
  if (key === "Escape") return { sign: "Esc", word: "Escape" };
  if (key === "?") return { sign: "?", word: "Question mark" };
  if (key === "/") return { sign: "/", word: "Slash" };
  const arrows: Record<string, string> = {
    Up: "↑",
    Down: "↓",
    Left: "←",
    Right: "→",
  };
  const way = key.replace("Arrow", "");
  const sign = arrows[way];
  return sign ? { sign, word: `${way} arrow` } : same(key);
}
/** What to draw for a shortcut: groups of keys that are held together, and what stands between. */
export function capsOf(id: Action, mac = onMac) {
  const { keys, local } = entry(id);
  return {
    between: local ? "or" : "then",
    chords: keys
      .split(" ")
      .map((chord) => chord.split("+").map((key) => capOf(key, mac))),
  };
}

/** The keys in one short text, for a hint: "⌘K", "Ctrl+K" or "G then I". */
export function keyText(id: Action, mac = onMac) {
  const { between, chords } = capsOf(id, mac);
  return chords
    .map((caps) => caps.map(({ sign }) => sign).join(mac ? "" : "+"))
    .join(` ${between} `);
}

const setting = "single-key-shortcuts";
const listeners = new Set<() => void>();
let inMemory: boolean | undefined; // where the browser keeps nothing
let lastKnown = true;
/** Whether keys without Cmd, Ctrl or Alt work on this device. */
export const singleKeys = {
  on() {
    if (inMemory !== undefined) return inMemory;
    try {
      lastKnown = window.localStorage.getItem(setting) !== "off";
      return lastKnown;
    } catch {
      return lastKnown;
    }
  },
  turn(on: boolean) {
    lastKnown = on;
    try {
      window.localStorage.setItem(setting, on ? "on" : "off");
      inMemory = undefined;
    } catch {
      inMemory = on;
      remembered.failure();
    }
    for (const listener of listeners) listener();
  },
  subscribe(listener: () => void) {
    listeners.add(listener);
    const update = (event: StorageEvent) => {
      if (event.key !== setting && event.key !== null) return;
      inMemory = undefined;
      listener();
    };
    window.addEventListener("storage", update);
    return () => {
      listeners.delete(listener);
      window.removeEventListener("storage", update);
    };
  },
};

/**
 * For the control that a shortcut leads to. "what" is its hint, where the words of the list
 * don't fit. While single keys are off, it names none.
 */
export function hint(id: Action, what = entry(id).what) {
  if (isSingle(id) && !singleKeys.on()) return { "data-shortcut": id };
  const { keys } = entry(id);
  return {
    "data-shortcut": id,
    // Here a space would mean "or", so it can't say "G, then I". The hint does.
    "aria-keyshortcuts": keys.includes(" ")
      ? undefined
      : keys.replace("Mod", onMac ? "Meta" : "Control"),
    title: `${what} (${keyText(id)})`,
  };
}
type Keys = Pick<
  KeyboardEvent,
  "key" | "code" | "metaKey" | "ctrlKey" | "altKey" | "shiftKey"
> &
  Partial<Pick<KeyboardEvent, "isComposing" | "keyCode" | "getModifierState">>;

/** Cmd+K on a Mac, and Ctrl+K elsewhere. On a Mac, Ctrl+K deletes the rest of a line. */
export function isShortcut(keys: Keys, mac: boolean): boolean {
  if (keys.isComposing || keys.keyCode === 229) return false;
  if (keys.altKey || keys.shiftKey || keys.getModifierState?.("AltGraph"))
    return false;
  if (mac ? !keys.metaKey || keys.ctrlKey : !keys.ctrlKey || keys.metaKey)
    return false;
  // A Russian or Greek keyboard has another letter on that key.
  const letter = entry("jump").keys.split("+").at(-1);
  const latin = /^[a-z]$/i.test(keys.key);
  return latin
    ? keys.key.toUpperCase() === letter
    : keys.code === `Key${letter}`;
}

/**
 * The shortcut of the whole page that a key means, or "prefix" for the first of two. The control
 * with the keyboard gets the key first. "Jump to" has its own listener, even inside a field.
 */
export function matchKey(
  event: KeyboardEvent,
  prefix: boolean,
  enabled: boolean,
  writing: boolean,
) {
  if (
    event.defaultPrevented ||
    event.repeat ||
    event.isComposing ||
    event.keyCode === 229 ||
    event.getModifierState?.("AltGraph") ||
    event.ctrlKey ||
    event.metaKey
  )
    return;
  if (event.altKey) {
    if (event.shiftKey)
      return pageKeys.find((one) => one.keys === `Alt+Shift+${event.key}`)?.id;
    return;
  }
  if (!enabled || writing || (event.shiftKey && event.key.length !== 1)) return;
  const key = event.key.length === 1 ? event.key.toUpperCase() : event.key;
  if (prefix) return pageKeys.find((one) => one.keys.endsWith(` ${key}`))?.id;
  if (pageKeys.some((one) => one.keys.startsWith(`${key} `))) return "prefix";
  return pageKeys.find((one) => one.keys === key)?.id;
}

export function nextUnread(
  rows: { href: string; unread: boolean }[],
  current: string,
  step: number,
) {
  const start = rows.findIndex((row) => row.href === current);
  let at = start < 0 && step < 0 ? rows.length : start;
  for (let count = 0; count < rows.length; count++) {
    at = (at + step + rows.length) % rows.length;
    const row = rows[at];
    if (row?.unread && row.href !== current) return row.href;
  }
}
