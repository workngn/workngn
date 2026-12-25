import { expect, test } from "vitest";
import { inWords } from "./arrived";
import type { Message } from "./messages";

const says = (text: string, more = {}): Message => ({
  id: text,
  number: 1,
  author: { id: "2", name: "Bo" },
  text,
  sentAt: "2026-12-25T10:00:00Z",
  ...more,
});

test("a few new messages are read out with their names", () => {
  expect(inWords([says("Hello"), says("Are you there?")])).toEqual([
    "Bo: Hello",
    "Bo: Are you there?",
  ]);
});

test("what the product wrote comes from nobody", () => {
  expect(inWords([says("Bo joined", { notice: true })])).toEqual(["Bo joined"]);
});

test("many at once are only counted", () => {
  expect(inWords(["a", "b", "c", "d"].map((text) => says(text)))).toEqual([
    "4 new messages",
  ]);
});

test("an answer comes from the agent, not from who asked", () => {
  const answer = { agent: { id: "a", name: "Claude" } } as Message["answer"];
  expect(inWords([says("In login.go", { notice: true, answer })])).toEqual([
    "Claude, an agent: In login.go",
  ]);
});
