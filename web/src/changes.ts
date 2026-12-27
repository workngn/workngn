// What an agent changed in its files, and how the page shows it. All texts come from an agent, so
// they are only ever shown as plain text.

import type { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { failure, hasTexts, isProblem, limit } from "./replies";

export type ChangeList = components["schemas"]["RunChanges"];
export type ChangedFile = components["schemas"]["ChangedFile"];
type ChangePart = components["schemas"]["ChangePart"];
type Missing = NonNullable<ChangedFile["missing"]>;

export type ChangedLine = {
  kind: "same" | "added" | "removed";
  text: string;
  hidden?: boolean; // something in it was hidden
  noBreak?: boolean; // the file ends here without a line break
};

/** Lines that follow each other in the file. */
export type Piece = {
  oldStart: number;
  newStart: number;
  lines: ChangedLine[];
};

/** "missing" says that there is no such run, at least not for this person. */
type Failure = { ok: false; message: string; missing?: true };
export type ChangeListResult = { ok: true; changes: ChangeList } | Failure;
export type PiecesResult = { ok: true; pieces: Piece[] } | Failure;
export type RemoveResult = { ok: true } | { ok: false; message: string };
/** What the page asks about the changes of runs. */
export type Changes = {
  list: (runId: string) => Promise<ChangeListResult>;
  file: (runId: string, number: number) => Promise<PiecesResult>;
  /** Deletes them from the server for good. The branch on the computer stays. */
  remove: (runId: string) => Promise<RemoveResult>;
};

const all = "/api/v1/workspaces/{workspaceId}/runs/{runId}/changes" as const;

/** Reads the changes of the runs in one workspace. Nothing here throws. */
export function createChanges(
  client: ReturnType<typeof connect>,
  workspaceId: string,
): Changes {
  return {
    async list(runId) {
      try {
        const { data, error } = await client.GET(all, {
          params: { path: { workspaceId, runId } },
          ...limit(),
        });
        return isChangeList(data)
          ? { ok: true, changes: data }
          : problem(error);
      } catch {
        return failure();
      }
    },
    async file(runId, number) {
      try {
        const { data, error } = await client.GET(`${all}/{number}`, {
          params: { path: { workspaceId, runId, number: String(number) } },
          ...limit(),
        });
        const parts: unknown = data?.parts;
        return Array.isArray(parts) && parts.every(isPart)
          ? { ok: true, pieces: parts.map(readPart) }
          : problem(error);
      } catch {
        return failure();
      }
    },
    async remove(runId) {
      try {
        const { response, error } = await client.DELETE(all, {
          params: { path: { workspaceId, runId } },
          ...limit(),
        });
        return response.ok ? { ok: true } : failure(error);
      } catch {
        return failure();
      }
    },
  };
}

const problem = (error: unknown): Failure => ({
  ...failure(error),
  ...(isProblem(error) && error.code === "not_found" && { missing: true }),
});

const areNumbers = (values: unknown[]) =>
  values.every((one) => typeof one === "number");

function isChangeList(value: unknown): value is ChangeList {
  if (!hasTexts(value, ["state"])) return false;
  const files: unknown = (value as ChangeList).files;
  return Array.isArray(files) && files.every(isFile);
}

function isFile(value: unknown): value is ChangedFile {
  if (!hasTexts(value, ["name", "kind"])) return false;
  const { number, added, removed, hidden, prepared } = value as ChangedFile;
  return (
    areNumbers([number, added, removed, hidden]) &&
    (prepared === undefined || typeof prepared === "boolean")
  );
}

function isPart(value: unknown): value is ChangePart {
  const { oldStart, newStart, lines, hidden } = (value ?? {}) as ChangePart;
  return (
    areNumbers([oldStart, newStart]) &&
    Array.isArray(lines) &&
    lines.every((line) => typeof line === "string") &&
    Array.isArray(hidden)
  );
}

/** The first character of a line says what it is. After a last line without a break, Git writes a "\\" line. */
export function readPart({
  oldStart,
  newStart,
  lines,
  hidden,
}: ChangePart): Piece {
  const read: ChangedLine[] = [];
  lines.forEach((line, at) => {
    const last = read.at(-1);
    if (line.startsWith("\\")) {
      if (last) last.noBreak = true;
      return;
    }
    read.push({
      kind: line[0] === "+" ? "added" : line[0] === "-" ? "removed" : "same",
      text: line.slice(1),
      ...(hidden.includes(at) && { hidden: true }),
    });
  });
  return { oldStart, newStart, lines: read };
}

/** A line with its place in the file. A removed one has the old number, all others the new one. */
export type NumberedLine = ChangedLine & {
  key: string;
  old: number;
  now: number;
};
/** Two places side by side. One is empty where the other side has more lines. */
export type Pair = { key: string; old?: NumberedLine; now?: NumberedLine };
export type NumberedPiece = {
  key: string;
  skipped: number; // unchanged lines before it, which aren't shown
  lines: NumberedLine[];
};

/** Gives every line its number, and counts what lies between the pieces. */
export function numbered(pieces: Piece[]): NumberedPiece[] {
  let end = 1; // the first line that wasn't shown yet, in the new file
  return pieces.map((piece) => {
    let old = piece.oldStart;
    let now = piece.newStart;
    const skipped = Math.max(0, now - end);
    const lines = piece.lines.map((line) => {
      const place = { ...line, old, now };
      if (line.kind !== "added") old += 1;
      if (line.kind !== "removed") now += 1;
      const isOld = line.kind === "removed";
      return { ...place, key: isOld ? `old-${place.old}` : `new-${place.now}` };
    });
    end = now;
    return { key: `${piece.oldStart}-${piece.newStart}`, skipped, lines };
  });
}

/** The first lines, over all pieces, and how many are left. */
export function firstLines(pieces: NumberedPiece[], most: number) {
  const shown: NumberedPiece[] = [];
  let room = most;
  let left = 0;
  for (const piece of pieces) {
    if (room > 0) shown.push({ ...piece, lines: piece.lines.slice(0, room) });
    left += Math.max(0, piece.lines.length - room);
    room = Math.max(0, room - piece.lines.length);
  }
  return { shown, left };
}

/** Puts the removed lines beside the added ones that follow them. */
export function sideBySide(lines: NumberedLine[]): Pair[] {
  const pairs: Pair[] = [];
  let old: NumberedLine[] = [];
  let now: NumberedLine[] = [];
  const flush = () => {
    for (let at = 0; at < Math.max(old.length, now.length); at += 1)
      pairs.push({
        key: (old[at] ?? now[at])?.key ?? "",
        old: old[at],
        now: now[at],
      });
    old = [];
    now = [];
  };
  for (const line of lines) {
    if (line.kind === "added") now.push(line);
    else {
      if (line.kind === "same" || now.length > 0) flush();
      if (line.kind === "removed") old.push(line);
      else pairs.push({ key: line.key, old: line, now: line });
    }
  }
  flush();
  return pairs;
}

export function lineDescription(text: string): string {
  const shown = withMarks(text)
    .map((part) => part.text)
    .join("")
    .trim();
  if (!shown) return "Blank line";
  const limit = 120;
  const characters = [...shown];
  return characters.length > limit
    ? `${characters.slice(0, limit).join("")}…`
    : shown;
}

// Characters that nobody sees, or that turn the reading direction. They can make code look different
// from what it does. A tab is fine.
const unseen = /[\p{Cf}\p{Zl}\p{Zp}\p{Co}]|[^\P{Cc}\t]/gu;

/** Cuts a text where it holds such a character, which becomes a mark like "[U+202E]". */
export function withMarks(text: string): { text: string; mark: boolean }[] {
  const parts: { text: string; mark: boolean }[] = [];
  let end = 0;
  for (const found of text.matchAll(unseen)) {
    if (found.index > end)
      parts.push({ text: text.slice(end, found.index), mark: false });
    const code = found[0].codePointAt(0) ?? 0;
    const name = code.toString(16).toUpperCase().padStart(4, "0");
    parts.push({ text: `[U+${name}]`, mark: true });
    end = found.index + found[0].length;
  }
  if (end < text.length) parts.push({ text: text.slice(end), mark: false });
  return parts;
}

/** Files from Windows end each line with one more character. If all lines have it, nobody needs to see it. */
export function withoutReturns(pieces: Piece[]): Piece[] {
  const all = pieces.flatMap((piece) => piece.lines);
  if (!all.every((line) => line.noBreak || line.text.endsWith("\r")))
    return pieces;
  return pieces.map((piece) => ({
    ...piece,
    lines: piece.lines.map((line) => ({
      ...line,
      text: line.text.replace(/\r$/, ""),
    })),
  }));
}

const openLines = 400;
const openFiles = 20;

/** The files that are open from the start: the first ones, as long as they are quick to read. */
export function openAtFirst(files: ChangedFile[]): Set<number> {
  const open = new Set<number>();
  let lines = 0;
  for (const file of files) {
    if (file.missing) continue;
    lines += file.added + file.removed;
    if (lines > openLines || open.size === openFiles) break;
    open.add(file.number);
  }
  return open;
}

/** Why a file has no lines, and where to find them. */
export function missingWords(why: Missing, branch: string): string {
  const look = branch ? ` Look on the branch ${branch}.` : "";
  switch (why) {
    case "off":
      return ""; // the page says it once, for all files
    case "large":
      return `Too large to show.${look}`;
    case "secret":
      return `Not shown, because files like this usually hold passwords or keys.${look}`;
    case "binary":
      return `This file isn't text, so there are no lines to show.${look}`;
    default:
      return `Not shown, because this run changed too much.${look}`;
  }
}

/** Everything that the reader doesn't see, for the top of the page. Empty if all is there. */
export function notShown({ files, more = 0 }: ChangeList): string[] {
  const words: string[] = [];
  const hidden = files.reduce((sum, file) => sum + file.hidden, 0);
  if (hidden > 0)
    words.push(
      `Something was hidden in ${count(hidden, "line")}, because it looks like a key.`,
    );
  const missing = files.filter((file) => file.missing).length;
  if (missing > 0)
    words.push(`The lines of ${count(missing, "file")} aren't shown.`);
  if (more > 0)
    words.push(
      `${count(more, "more file")} changed, but ${more === 1 ? "isn't" : "aren't"} in this list.`,
    );
  return words;
}

export const count = (number: number, what: string) =>
  `${number.toLocaleString("en")} ${what}${number === 1 ? "" : "s"}`;

export type View = "inline" | "beside";
type Store = Pick<Storage, "getItem" | "setItem">;

/** How this person likes to read changes. This browser remembers it. */
export function readView(store?: Store): View {
  try {
    const saved = (store ?? window.localStorage).getItem("changes-view");
    return saved === "beside" ? "beside" : "inline";
  } catch {
    return "inline"; // some browsers block storage, even just looking at it
  }
}

export function saveView(view: View, store?: Store): void {
  try {
    (store ?? window.localStorage).setItem("changes-view", view);
  } catch {
    // The choice still works until the page is closed.
  }
}

/** The index is alphabetical. Reading follows the files as they stand on the page. */
export function byFolder(files: ChangedFile[]) {
  const groups = new Map<string, ChangedFile[]>();
  for (const file of files) {
    const folder = file.name.substring(0, file.name.lastIndexOf("/"));
    const group = groups.get(folder) ?? [];
    group.push(file);
    groups.set(folder, group);
  }
  for (const group of groups.values())
    group.sort((a, b) => a.name.localeCompare(b.name, "en"));
  return [...groups].sort(([a], [b]) => a.localeCompare(b, "en"));
}

export function nextUnread(
  files: ChangedFile[],
  read: Set<number>,
  current?: number,
) {
  const start = files.findIndex((file) => file.number === current) + 1;
  return [...files.slice(start), ...files.slice(0, start)].find(
    (file) => !read.has(file.number),
  )?.number;
}
