import { expect, test } from "vitest";
import { saidBy, seenWords } from "./summaryWords";

const summary = { said: "", cut: false, changedAfter: false };
const test1 = { text: "go test", failed: false };

test("without a command, nothing was tested, whatever the agent says", () => {
  const nothing = { ...summary, said: "All tests pass", ran: 0, commands: [] };
  expect(seenWords("Claude", nothing)).toBe(
    "Claude ran no commands, so nothing was tested.",
  );
});

test("a change after the last command is named", () => {
  const one = { ...summary, ran: 1, commands: [test1] };
  expect(seenWords("Claude", one)).toBe("Claude ran 1 command.");
  expect(seenWords("Claude", { ...one, changedAfter: true })).toContain(
    "changed files after the last one",
  );
  expect(seenWords("Claude", { ...one, ran: 9 })).toBe(
    "Claude ran 9 commands. The last ones:",
  );
});

test("only a finished run ends with words about its result", () => {
  expect(saidBy("Claude", "finished")).toBe("Claude says");
  expect(saidBy("Claude", "stopped")).toBe("The last words of Claude");
});
