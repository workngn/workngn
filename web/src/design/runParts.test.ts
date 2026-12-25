import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { expect, test } from "vitest";
import { RunFold, RunResult } from "./index";

test("an older run is one line that opens to the whole run", () => {
  const html = draw(
    make(
      RunFold,
      {
        agent: "Claude",
        number: 2,
        state: "stopped",
        detail: "yesterday",
        reason: "Somebody stopped it.",
      },
      "the whole run",
    ),
  );
  expect(html).toMatch(/^<details class="w-run-fold">/);
  const line = /<summary[^>]*>(.*)<\/summary>/.exec(html)?.[1] ?? "";
  expect(
    line.replace(/<svg.*?<\/svg>|<[^>]*>/g, " ").replace(/\s+/g, " "),
  ).toContain("Claude Run 2 Stopped yesterday");
  expect(html).toContain("the whole run");
  expect(html).toContain('<p class="w-run-reason">Somebody stopped it.</p>');
  expect(
    draw(
      make(
        RunFold,
        { agent: "A", number: 1, state: "finished", open: true },
        "x",
      ),
    ),
  ).toContain("<details");
});

test("a result is a short line, facts by name, and the branch can be copied", () => {
  const html = draw(
    make(
      RunResult,
      {
        facts: [
          { name: "Branch", value: "agent/PAY-1-1", copy: true },
          { name: "Folder", value: "PAY-1-1" },
        ],
        note: "Read the changes before you run them.",
      },
      "Changed 1 file. Nothing is merged yet.",
    ),
  );
  expect(html).toContain("Changed 1 file. Nothing is merged yet.");
  expect(html).toContain("<dt>Branch</dt>");
  expect(html).toContain("<code>agent/PAY-1-1</code>");
  expect(html.match(/<button/g)).toHaveLength(1); // only the branch
  expect(html).toContain('Copy<span class="w-hidden-text"> the branch</span>');
  expect(html).toContain("Read the changes before you run them.");
});

test("a run that works is always open and has nothing to close it", () => {
  const html = draw(
    make(
      RunFold,
      { agent: "Claude", number: 4, state: "working", fixed: true },
      "the log",
    ),
  );
  expect(html).not.toContain("<details");
  expect(html).not.toContain("<summary");
  expect(html).toContain("Working");
  expect(html).toContain("the log");
});

test("a result needs no facts, and a warning stands before the note", () => {
  const html = draw(
    make(
      RunResult,
      {
        facts: [],
        warning: "Git starts changed files by itself.",
        note: "Nothing is saved yet. The folder stays for a day.",
      },
      "Changed nothing.",
    ),
  );
  expect(html).not.toContain("<dl");
  expect(html.indexOf("w-note-warning")).toBeGreaterThan(0);
  expect(html.indexOf("Git starts")).toBeLessThan(html.indexOf("Nothing is"));
});
