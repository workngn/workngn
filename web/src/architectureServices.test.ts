import { readFileSync } from "node:fs";
import { expect, test } from "vitest";

const chapters = readFileSync("../docs/architecture.md", "utf8").split("\n## ");

test.each([
  [
    "How files work",
    "files/files",
    /MessageLimit\s+= (\d+)/,
    "up to # of those IDs",
  ],
  [
    "How files work",
    "files/files",
    /UnsentLimit\s+= (\d+)/,
    "have # unsent files",
  ],
  [
    "How a workspace is deleted",
    "workspaces/delete",
    /restoreDays = (\d+)/,
    "After # days",
  ],
  [
    "Workngn on one computer",
    "local/update",
    /spareSpace int64 = (\d+) << 20/,
    "uploaded files and # MB",
  ],
  [
    "How an AI service is asked",
    "ai/client",
    /replyLimit = (\d+) << 10/,
    "# KB for a text",
  ],
  [
    "How a connected tool is asked",
    "connected/connected",
    /mostTools = (\d+)/,
    "# tools in a workspace",
  ],
  [
    "How a connected tool is asked",
    "mcp/actions",
    /MostActions\s+= (\d+)/,
    "# actions of each",
  ],
  [
    "How an agent calls a connected tool",
    "runs/tools",
    /mostCalls = (\d+)/,
    "# calls in a run",
  ],
  [
    "How an agent calls a connected tool",
    "connected/call",
    /callLimit = (\d+) \* time\.Second/,
    "each for up to # seconds",
  ],
  [
    "How a thread is summarized",
    "prices/prices",
    /LongestInput = ([\d_]+)/,
    "budget of # bytes",
  ],
] as const)("%s matches %s.go for %s", (title, file, pattern, phrase) => {
  const source = readFileSync(`../internal/${file}.go`, "utf8");
  const value = source.match(pattern)?.[1];
  if (!value) throw new Error(`Missing ${pattern} in ${file}.go`);
  const chapter = chapters.find((part) => part.startsWith(`${title}\n`));
  const limit = Number(value.replaceAll("_", "")).toLocaleString("en-US");
  expect(chapter).toContain(phrase.replace("#", limit));
});
