import { expect, test } from "vitest";
import { callsName } from "./callWords";
import { toolWords } from "./runWords";
import { matchingActions, unsupportedTools } from "./toolsOfAgent";

test("find a read among 25 actions by the tool's own words or name", () => {
  const actions = Array.from({ length: 25 }, (_, i) => ({
    name: `action_${i}`,
    description: i === 23 ? "Read only. Lists errors." : "Changes a project.",
    level: "approval" as const,
    print: "x",
    fields: [],
  }));
  expect(matchingActions(actions, " READ ")).toEqual([actions[23]]);
  expect(matchingActions(actions, "ACTION_20")).toEqual([actions[20]]);
  expect(matchingActions(actions, "missing")).toEqual([]);
  expect(matchingActions(actions, "")).toEqual(actions);
});

test("a private ticket explains why no tools appear before starting", () => {
  const text = { parts: [], leftOut: 0 };
  expect(toolWords({ ...text, toolsLeftOut: true })).toContain(
    "they don't work on tickets in private channels",
  );
  expect(toolWords(text)).toBe(""); // an agent without tools misses nothing
});

test("the agent names the coding tool that cannot use connected tools", () => {
  expect(unsupportedTools("codex")).toBe("Codex can't use connected tools.");
  expect(unsupportedTools("opencode")).toContain("OpenCode");
  expect(unsupportedTools("kimi")).toContain("Kimi");
  expect(unsupportedTools("claude")).toBe("");
  const tools = [{ name: "Sentry", toolId: "s", takenAway: false }];
  const text = { parts: [], leftOut: 0 };
  expect(toolWords({ ...text, tools }, "codex")).toBe(
    "Codex can't use connected tools.",
  );
  expect(toolWords(text, "codex")).toBe("");
});

test("asking or being refused does not mean the agent used a tool", () => {
  const call = {
    tool: "Sentry",
    action: "list_errors",
    fields: "{}",
    askedAt: "2026-12-25T10:00:00Z",
    number: 1,
  };
  expect(callsName("Claude", [{ ...call, state: "asked" }])).toBe(
    "Claude asked to use connected tools, 1 call",
  );
  expect(callsName("Claude", [{ ...call, state: "refused" }])).toBe(
    "Claude asked to use connected tools, 1 call, 1 refused",
  );
});
