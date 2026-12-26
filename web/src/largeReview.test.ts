import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { ChangesView } from "./ChangesView";
import { type ChangedFile, readPart } from "./changes";
import { type RunComment, reviewLine } from "./comments";
import { createLive } from "./live";
import { memory } from "./pretendStorage";
import { createRemembered, type Owner } from "./remembered";

const files: ChangedFile[] = Array.from({ length: 60 }, (_, i) => ({
  number: i + 1,
  name: `part ${i + 1}.txt`,
  kind: "changed",
  added: 1,
  removed: 1,
  hidden: 0,
  executable: false,
}));

vi.mock("./useNarrow", () => ({ useNarrow: () => false }));
vi.mock("./useAnswer", () => ({
  useAnswer: () => [{ ok: true, changes: { state: "here", files } }],
}));

const comment: RunComment = {
  id: "a",
  text: "Why?",
  author: { id: "bo", name: "Bo" },
  createdAt: "2026-01-01",
  changed: false,
  file: "part 1.txt",
  line: 1,
  side: "new",
  quote: "after",
};

function page(owner?: Owner) {
  const texts = { get: vi.fn(), set: vi.fn(), delete: vi.fn(), all: vi.fn() };
  return renderToStaticMarkup(
    createElement(ChangesView, {
      owner,
      runId: "one",
      agent: "Claude",
      computer: "Laptop",
      branch: "",
      runner: "runner",
      api: { list: vi.fn(), file: vi.fn(), remove: vi.fn() },
      live: createLive("", "1", "2", vi.fn()),
      talk: {
        runId: "one",
        accountId: "ana",
        api: { list: vi.fn(), add: vi.fn(), change: vi.fn(), remove: vi.fn() },
        open: true,
        writing: new Set<string>(),
        write: vi.fn(),
        reload: vi.fn(),
        problem: "",
        edits: texts,
        drafts: texts,
        sent: texts,
        comments: [
          comment,
          { ...comment, id: "b", author: { id: "ana", name: "Ana" } },
          { ...comment, id: "c", sentWith: 2 },
        ],
      },
      newer: createElement("a", { href: "/changes/2" }, "New result in run 2"),
      foot: () => null,
    }),
  );
}

test("progress counts both writers on the same line and leaves out sent comments", () => {
  expect(page()).toContain("2 comments waiting");
});

test("the next result is reachable from the progress bar while reading", () => {
  expect(page()).toMatch(
    /changes-progress.*?New result in run 2.*?Next unread file/s,
  );
});

test("closing a file leaves it in this browser's opening history across tabs", () => {
  const storage = memory();
  const owner = { accountId: "ana", workspaceId: "one" };
  const reading = { read: [1], open: [], visited: [1, 2], offset: 0 };
  createRemembered(() => storage).saveReading(owner, "one", reading);
  expect(createRemembered(() => storage).reading(owner, "one")).toEqual(
    reading,
  );
  expect(page()).toContain("60 files you haven&#x27;t opened");
});

test("a previous comment links only to the same side, number and complete quote", () => {
  const start = { oldStart: 1, newStart: 1, hidden: [] };
  const pieces = [
    readPart({ ...start, lines: ["-before", "+after", "+other"] }),
  ];
  expect(reviewLine(pieces, comment, true)).toBe(2);
  expect(
    reviewLine(pieces, { ...comment, quote: "other" }, true),
  ).toBeUndefined();
  expect(
    reviewLine(pieces, { ...comment, side: "old", quote: "before" }, true),
  ).toBe(1);
  expect(
    reviewLine(pieces, { ...comment, quote: undefined }, true),
  ).toBeUndefined();
  const long = readPart({ ...start, lines: ["+x".padEnd(20001, "x")] });
  expect(
    reviewLine([long], { ...comment, quote: `${"x".repeat(500)}…` }, true),
  ).toBeUndefined();
  expect(reviewLine([long], comment, false)).toBe(1);
});

test("files read before openings were kept, and files that can't be shown, aren't called unopened", () => {
  const storage = memory();
  vi.stubGlobal("window", { localStorage: storage });
  const owner = { accountId: "ana", workspaceId: "one" };
  const reading = { read: [1, 2], open: [], offset: 0 };
  createRemembered(() => storage).saveReading(owner, "one", reading);
  const [last] = files.slice(-1);
  if (last) last.missing = "large";
  expect(page(owner)).toContain("57 files you haven&#x27;t opened");
  if (last) delete last.missing;
  vi.unstubAllGlobals();
});
