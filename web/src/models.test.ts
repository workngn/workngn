import { expect, test } from "vitest";
import {
  levelChoices,
  modelChoices,
  modelWords,
  runModelWords,
  toolWarning,
} from "./models";

test("an empty model is the tool's own choice", () => {
  expect(modelWords("claude", { model: "", level: "" })).toBe(
    "Model: Tool's default. Thinking level: Tool's default",
  );
  expect(modelWords("claude", { model: "opus", level: "xhigh" })).toBe(
    "Model: Opus. Thinking level: Extra high",
  );
  expect(modelWords("claude", { model: "claude-opus-5-6", level: "low" })).toBe(
    "Model: claude-opus-5-6. Thinking level: Low",
  );
});

test("a full name can only be chosen if the agent has it", () => {
  const short = ["", "fable", "opus", "sonnet", "haiku"];
  expect(modelChoices("claude", "").map((one) => one.value)).toEqual(short);
  expect(modelChoices("claude", "opus").map((one) => one.value)).toEqual(short);
  expect(
    modelChoices("claude", "claude-opus-5-6").map((one) => one.value),
  ).toEqual([...short, "claude-opus-5-6"]);
});

test("Codex has models and levels of its own", () => {
  const names = modelChoices("codex", "opus").map((one) => one.value);
  expect(names).toContain("gpt-6.2-sol");
  expect(names).not.toContain("opus");
  expect(levelChoices("codex").map((one) => one.value)).not.toContain("max");
  expect(levelChoices("claude").map((one) => one.value)).toContain("max");
  expect(modelWords("codex", { model: "", level: "" })).toMatch(
    /^Coding tool: Codex\. Model: /,
  );
});

test("a run says which model was chosen and which one was used", () => {
  expect(runModelWords({ model: "", level: "" })).toBe("");
  expect(runModelWords({ model: "opus", level: "" })).toBe("Model: Opus");
  expect(
    runModelWords({
      model: "opus",
      level: "high",
      usedModel: "claude-opus-5-6",
    }),
  ).toBe("Model: claude-opus-5-6 (chosen: Opus). Thinking level: High");
  expect(
    runModelWords({
      model: "claude-opus-5-6",
      level: "",
      usedModel: "claude-opus-5-6",
    }),
  ).toBe("Model: claude-opus-5-6");
  expect(
    runModelWords({ model: "", level: "", usedModel: "claude-opus-5-6" }),
  ).toBe("Model: claude-opus-5-6");
});

test("Kimi has its own models, and says what happens with what it reads", () => {
  expect(modelChoices("kimi", "opus").map((one) => one.value)).toEqual([
    "",
    "kimi-k3.1-pro",
    "kimi-k3.1-pro-highspeed",
    "kimi-k3",
  ]);
  expect(levelChoices("kimi").map((one) => one.value)).toEqual([""]);
  expect(toolWarning("kimi")).toContain("used to improve and train");
  expect(toolWarning("claude")).toBeUndefined();
});

test("OpenCode has only its own choice, made on the computer", () => {
  expect(modelChoices("opencode", "opus").map((one) => one.value)).toEqual([
    "",
  ]);
  expect(levelChoices("opencode").map((one) => one.value)).toEqual([""]);
});
