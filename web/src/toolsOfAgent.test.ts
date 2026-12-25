import { expect, test } from "vitest";
import { type ActionLevel, usersOf } from "./connectedTools";
import { choicesFor, levelFor } from "./toolsOfAgent";

const action = (level: ActionLevel, limit?: ActionLevel) => ({
  name: "list",
  description: "",
  print: "x",
  fields: [],
  level,
  limit,
});

test("the stricter level counts, whoever chose it", () => {
  expect(levelFor(action("allowed"))).toBe("allowed");
  expect(levelFor(action("allowed", "blocked"))).toBe("blocked");
  expect(levelFor(action("blocked", "approval"))).toBe("blocked");
});

test("the owner of an agent can't choose more than the workspace's owners", () => {
  expect(choicesFor(action("allowed"))).toHaveLength(3);
  expect(choicesFor(action("approval"))).toEqual(["approval", "blocked"]);
  expect(choicesFor(action("blocked"))).toEqual(["blocked"]);
});

test("a ticket that not everyone can see has no name", () => {
  const tool = {
    usedBy: [{ agentName: "Claude", ticket: "APP-1" }, { agentName: "Codex" }],
  };
  expect(usersOf(tool as Parameters<typeof usersOf>[0])).toBe(
    "Claude on APP-1 and Codex",
  );
});
