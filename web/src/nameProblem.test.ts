import { expect, test } from "vitest";
import {
  channelNameProblem,
  nameProblem,
  skillNameProblem,
} from "./nameProblem";

test("the last character can be an emoji", () => {
  const name = `${"x".repeat(79)}🙂`;
  expect(nameProblem(name)).toBeUndefined();
  expect(nameProblem(`${name}x`)).toBe(
    "That's 81 characters. A name can have 80.",
  );
  expect(skillNameProblem(`${"x".repeat(63)}🙂`)).toBeUndefined();
  expect(skillNameProblem(`${"x".repeat(64)}🙂`)).toBe(
    "That's 65 characters. A name can have 64.",
  );
});

test("a channel's leading # doesn't use up a character", () => {
  const name = ` # ${"a".repeat(80)}`;
  expect(channelNameProblem(name)).toBeUndefined();
  expect(channelNameProblem(`${name}b`)).toBe(
    "That's 81 characters. A name can have 80.",
  );
});
