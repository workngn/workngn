import { expect, test } from "vitest";
import { readyWords } from "./WriteBox";

test("a screen reader hears that files are ready only when all are ready", () => {
  const ready = { name: "plan.txt", state: "ready" } as const;
  expect(readyWords([ready])).toBe("plan.txt is ready to send.");
  expect(readyWords([ready, { name: "notes.txt", state: "failed" }])).toBe("");
});
