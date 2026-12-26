import { expect, test } from "vitest";
import { sumWords, tokenWords, unknownWords, workWords } from "./agentUseWords";

const line = {
  name: "",
  runs: 3,
  unknownCost: 0,
  seconds: 2460,
  cost: 0,
  unknownTokens: 0,
  input: 0,
  cached: 0,
  output: 0,
};
const dollar = 1_000_000_000;

test("an unknown cost is never shown as nothing", () => {
  expect(sumWords(line)).toBe("$0.00");
  expect(sumWords({ ...line, cost: 1.35 * dollar })).toBe("about $1.35");
  expect(sumWords({ ...line, unknownCost: 3 })).toBe("cost unknown");
  const partly = { ...line, unknownCost: 1, cost: 2.1 * dollar };
  expect(sumWords(partly)).toBe("at least $2.10");
  // A known cost below a cent isn't "at least $0.00".
  expect(sumWords({ ...partly, cost: 1000 })).toBe("cost unknown");
  expect(unknownWords(line)).toBe("");
  expect(unknownWords(partly)).toContain(
    `The cost of ${(1).toLocaleString()} run isn't`,
  );
  expect(unknownWords({ ...line, unknownCost: 2 })).toContain(
    `${(2).toLocaleString()} runs isn't`,
  );
});

test("runs and their time", () => {
  expect(workWords(line)).toBe(`${(3).toLocaleString()} runs, 41 min`);
  expect(workWords({ ...line, runs: 1, seconds: 20 })).toBe(
    `${(1).toLocaleString()} run, less than 1 min`,
  );
});

test("a partial cost counts only whole cents", () => {
  const partial = { ...line, unknownCost: 1 };
  expect(sumWords({ ...partial, cost: 19_999_999 })).toBe("at least $0.01");
  expect(sumWords({ ...partial, cost: 9_999_999 })).toBe("cost unknown");
});

test("unknown tokens are never shown as nothing", () => {
  expect(tokenWords(line)).toBe("0 tokens in, 0 out");
  expect(tokenWords({ ...line, unknownTokens: 3 })).toBe("tokens not known");
  const some = { ...line, input: 1_290_000, cached: 900_000, output: 40_100 };
  expect(tokenWords(some)).toBe(
    "1.2M tokens in (900K from the cache), 40.1K out",
  );
  expect(tokenWords({ ...some, cached: 0, unknownTokens: 1 })).toBe(
    "at least 1.2M tokens in, 40.1K out",
  );
  expect(unknownWords({ ...line, unknownTokens: 1 })).toContain(
    `The tokens of ${(1).toLocaleString()} run aren't`,
  );
});
