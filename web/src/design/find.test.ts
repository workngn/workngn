import { expect, test } from "vitest";
import { foundWords, holdsWords } from "./find";

test("every typed word has to be there, in any order", () => {
  expect(holdsWords("José Bo", " bo JOSE ".trim())).toBe(true);
  expect(holdsWords("José Bo", "jose ana")).toBe(false);
  expect(holdsWords("database-changes", "changes data")).toBe(true);
  expect(holdsWords("anything", "")).toBe(true);
});

test("one line says how many rows there are, in the same words everywhere", () => {
  const words = ["agent", "agents"] as const;
  expect(foundWords(12, words, false, 12)).toBe("12 agents");
  expect(foundWords(1, words, false, 1)).toBe("1 agent");
  expect(foundWords(1, words, true, 12)).toBe("1 of 12 agents");
  expect(foundWords(0, words, true, 12)).toBe("No agents found.");
  expect(foundWords(0, words, false, 0)).toBe(""); // the page says "No agents yet"
});
