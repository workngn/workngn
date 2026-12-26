import { expect, test } from "vitest";
import type { Computer } from "./computers";
import { otherTools, programLines, readiness } from "./readiness";

const now = new Date("2027-01-02T15:00:00");
const claude = {
  tool: "claude",
  model: "",
  level: "",
  state: "ready",
  version: "2.1.400",
  key: "there",
} as const;
const checkedAt = "2027-01-02T14:02:00";
const found = { git: "ready", tools: [claude], checkedAt } as const;

/** The same, with something else about Claude Code. */
const but = (change: object) => ({
  ...found,
  tools: [{ ...claude, ...change }],
});

/** What the page says about an answer, as one text. */
function said(tools: unknown, status: Computer["status"] = "online") {
  const { lines, checked } = readiness(
    { status, tools } as Computer,
    now,
    "en-GB",
  );
  const words = lines.flatMap(({ text, command = [] }) => [text, command]);
  return [...words.flat(), checked].join(" ").trim();
}

test("both programs are there", () => {
  expect(said(found)).toBe(
    "Git and Claude Code 2.1.400 are installed. Checked 14:02",
  );
  expect(said(found, "offline")).toBe(
    "Git and Claude Code 2.1.400 were installed at the last check. Last checked 14:02",
  );
});

test("each problem says what to do", () => {
  const { lines } = readiness(
    {
      status: "online",
      tools: {
        ...found,
        git: "missing",
        tools: [{ ...claude, state: "missing", version: "" }],
      },
    },
    now,
  );
  expect(lines.map((line) => line.link?.address)).toEqual([
    "https://git-scm.com/downloads",
    "https://code.claude.com/docs/en/setup",
  ]);
  expect(said(but({ state: "tooOld", version: "2.1.99" }))).toContain(
    "Claude Code 2.1.99 is too old. Update it",
  );
  expect(said(but({ state: "needsPackages" }))).toContain(
    "Node and Sandbox Runtime",
  );
  // Then nothing else matters.
  expect(said({ ...but({ state: "unsupported" }), git: "unknown" })).toBe(
    "Agents can't work on this system yet, only on macOS and Linux. Checked 14:02",
  );
});

test("a version that can't use Claude Code yet sends nobody to check it again", () => {
  expect(said(but({ state: "found", key: "unsupported" }))).toBe(
    "Agents can't use Claude Code on this computer yet. So far, that takes a Mac without a Workngn of its own, and the newest Workngn app or runner there. Checked 14:02",
  );
});

test("the key", () => {
  const good = "Git and Claude Code 2.1.400 are installed. ";
  for (const key of ["there", "unsupported", undefined]) {
    expect(said(but({ key }))).toBe(`${good}Checked 14:02`);
  }
  expect(said(but({ key: "missing" }))).toBe(
    `${good}There's no key for Claude Code yet. To save one, open “This Computer…” in the Workngn app there, then “Check programs”. Without the app, type this on the computer: workngn-runner key Checked 14:02`,
  );
  for (const key of ["unknown", "locked"]) {
    expect(said(but({ key }))).toContain("couldn't check whether");
  }
  expect(said(but({ state: "missing", key: "missing" }))).toMatch(
    /didn't find Claude Code\. There's no key/,
  );
});

test("what we don't know never looks like ready", () => {
  for (const strange of [
    undefined,
    null,
    {},
    "ready",
    { ...found, git: undefined },
    { ...found, git: "unknown" },
    { ...found, tools: undefined },
    { ...found, tools: [] },
    { ...found, tools: ["claude"] },
    but({ state: "unknown" }),
    but({ state: "signedIn" }), // from a newer server
  ]) {
    expect(said(strange)).toMatch(/don't know yet|couldn't check/);
    expect(said(strange)).not.toMatch(/are installed\./);
  }
});

test("the tools that agents can't use yet", () => {
  const other = (tool: string, state: string) => ({
    tool,
    state,
    version: "",
    key: "unsupported",
  });
  const say = (...others: object[]) =>
    otherTools({ ...found, tools: [...others, claude] } as Computer["tools"]);
  expect(say(other("codex", "found"), other("opencode", "missing"))).toBe(
    "We found Codex. We didn't find OpenCode. Agents can only use Claude Code so far.",
  );
  expect(say(other("codex", "unknown"))).toBe(
    "We couldn't look for Codex. Agents can only use Claude Code so far.",
  );
  expect(say(other("opencode", "needsPackages"))).toBe(
    "OpenCode needs another program on the computer. Agents can only use Claude Code so far.",
  );
  const ready = (tool: string) => ({ ...other(tool, "ready"), version: "1.2" });
  expect(say(ready("opencode"))).toBe(
    "OpenCode 1.2 is installed. Agents can only use Claude Code and OpenCode so far.",
  );
  expect(say(ready("codex"), ready("opencode"))).toBe(
    "Codex 1.2 is installed. OpenCode 1.2 is installed. Agents can use Claude Code, Codex and OpenCode.",
  );
  expect(say({ ...ready("codex"), connected: false })).toBe(
    "Codex 1.2 is installed, but not connected. Agents can only use Claude Code so far.",
  );
  expect(say({ ...ready("codex"), connected: true })).toBe(say(ready("codex")));
  expect(say(ready("codex"), ready("opencode"), other("kimi", "found"))).toBe(
    "Codex 1.2 is installed. OpenCode 1.2 is installed. We found Kimi. Agents can only use Claude Code, Codex and OpenCode so far.",
  );
  expect(say(ready("kimi"))).toBe(
    "Kimi 1.2 is installed. Agents can only use Claude Code and Kimi so far.",
  );
  expect(say(other("cursor", "found"))).toBeUndefined(); // from a newer server
  expect(say()).toBeUndefined(); // from an older runner
  expect(otherTools(undefined)).toBeUndefined();
});

test("a check announces the result or the first problem in one sentence", () => {
  const result = (tools: unknown) =>
    readiness({ status: "online", tools } as Computer, now).result;
  expect(result(found)).toBe("Git and Claude Code 2.1.400 are installed.");
  expect(result({ ...found, git: "missing" })).toBe("Git isn't installed.");
  expect(result({ ...found, git: "tooOld", gitVersion: "2.30.0" })).toBe(
    "Git 2.30.0 is too old.",
  );
  expect(result(but({ key: "missing" }))).toBe(
    "There's no key for Claude Code yet.",
  );
  expect(result(but({ state: "tooOld", version: "2.1.99" }))).toBe(
    "Claude Code 2.1.99 is too old.",
  );
});

test("a tool that works but isn't connected says who connects it", () => {
  expect(said(but({ connected: false }))).toContain(
    "Claude Code isn't connected. The computer's owner connects it there",
  );
  expect(
    programLines(
      but({ connected: false }) as Computer["tools"],
      false,
      "claude",
      "workngn-runner-beta",
    ),
  ).toMatchObject([
    { command: "workngn-runner-beta coding-tools connect claude" },
  ]);
  expect(said(but({ connected: true }))).toBe(said(found));
  // First it has to work at all.
  expect(
    said(but({ connected: false, state: "missing", version: "" })),
  ).not.toContain("isn't connected");
});
