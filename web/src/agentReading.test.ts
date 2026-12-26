import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { FileOfRun } from "./ChangedFile";
import { RunLogView } from "./RunLogView";
import type { Talk } from "./RunTalk";
import type { Run, Tickets } from "./tickets";

const pieces = [
  {
    oldStart: 3,
    newStart: 3,
    lines: [
      { kind: "same", text: "first" },
      { kind: "removed", text: "old" },
      { kind: "added", text: "new" },
    ],
  },
];

// Draw the file after its lines arrived and the log after its initial catch-up.
vi.mock("./useNarrow", () => ({ useNarrow: () => true }));
vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return {
    ...react,
    useState(initial: unknown) {
      if (initial === undefined && readingFile) initial = { ok: true, pieces };
      return react.useState(initial === false ? true : initial);
    },
  };
});

let readingFile = false;
function file(open: boolean) {
  readingFile = true;
  try {
    return draw(
      make(FileOfRun, {
        file: {
          name: "one.txt",
          number: 1,
          kind: "changed",
          added: 1,
          removed: 1,
          executable: false,
          hidden: 0,
        },
        runId: "1",
        api: { list: vi.fn(), file: vi.fn(), remove: vi.fn() },
        view: "inline",
        branch: "",
        open: true,
        read: false,
        readable: true,
        toggle: vi.fn(),
        mark: vi.fn(),
        talk: {
          open,
          comments: [],
          writing: new Set<string>(),
        } as unknown as Talk,
      }),
    );
  } finally {
    readingFile = false;
  }
}

test("both the numbered buttons and read-only text say how each line changed", () => {
  const buttons = file(true);
  const text = file(false);
  for (const [number, words] of [
    ["3", "Unchanged: first"],
    ["4 before the change", "Removed: old"],
    ["4", "Added: new"],
  ] as const) {
    expect(buttons).toContain(`aria-label="Comment on line ${number}"`);
    expect(buttons).toContain(`${words}</span></button>`);
    expect(text).toContain(`${words.split(" ")[0]} </span><code>`);
  }
});

test("a narrow file can be scrolled even after comments close", () => {
  expect(file(false)).toMatch(/class="changes-scroll"[^>]*tabindex="0"/);
});

test("the caught-up log stays available without announcing every line", () => {
  const html = draw(
    make(RunLogView, {
      run: { id: "1", number: 1, state: "working" } as Run,
      api: {} as Tickets,
    }),
  );
  expect(html).toMatch(/role="log" aria-label="Log of run 1" aria-live="off"/);
});
