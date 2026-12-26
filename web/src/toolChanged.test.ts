import { readFileSync } from "node:fs";
import { expect, test } from "vitest";
import type { Computer } from "./computers";
import { versionNotes } from "./readiness";

test("only newer ready tools get a version note", () => {
  const notes = (claude: string, codex: string) =>
    versionNotes({
      git: "ready",
      checkedAt: "2027-01-02T14:02:00Z",
      tools: [
        { tool: "claude", state: "ready", version: claude, key: "there" },
        { tool: "codex", state: "ready", version: codex, key: "unsupported" },
      ],
    } satisfies Computer["tools"]);
  expect(notes("2.1.358", "0.180.0")).toEqual([]);
  expect(notes("2.1.99", "0.99.9")).toEqual([]);
  expect(notes("2.1.1000", "0.181.0")).toEqual([
    "Claude Code is newer than the version that Workngn knows. You don't need to do anything.",
    "Codex is newer than the version that Workngn knows. You don't need to do anything.",
  ]);
});

test("the page knows the same versions as the runner", () => {
  for (const name of ["claude", "codex"] as const) {
    const code = readFileSync(
      new URL(`../../internal/runner/${name}/${name}.go`, import.meta.url),
      "utf8",
    );
    const version = /const OldestVersion = "([\d.]+)"/.exec(code)?.[1] ?? "";
    const newer = version.replace(/\d+$/, (last) => String(Number(last) + 1));
    const notes = (now: string) =>
      versionNotes({
        git: "ready",
        checkedAt: "2027-01-02T14:02:00Z",
        tools: [
          {
            tool: name,
            state: "ready",
            version: now,
            key: "there",
          },
        ],
      });
    expect(notes(version)).toEqual([]);
    expect(notes(newer)).toHaveLength(1);
  }
});
