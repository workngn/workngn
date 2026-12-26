import { expect, test } from "vitest";
import { runnerName, runnersFor } from "./runnerName";

test("each computer has its own runner, and an unknown one the normal one", () => {
  expect(runnerName(undefined)).toBe("workngn-runner");
  expect(runnerName({})).toBe("workngn-runner");
  expect(runnerName({ channel: "nightly" as "beta" })).toBe("workngn-runner");
  expect(runnerName({ channel: "beta" })).toBe("workngn-runner-beta");
  expect(runnerName({ channel: "canary" })).toBe("workngn-runner-canary");
});

test("without a computer, the server's version decides", () => {
  for (const version of [undefined, "dev", "0.1.0", "0.1.0-rc.1"])
    expect(runnersFor(version).own).toBe("workngn-runner");
  const { own, others } = runnersFor("0.1.0-beta.3");
  expect(own).toBe("workngn-runner-beta");
  expect(others.map((one) => one.program)).toEqual([
    "workngn-runner",
    "workngn-runner-canary",
  ]);
  expect(runnersFor("0.1.0-canary.812").own).toBe("workngn-runner-canary");
  const pull = runnersFor("0.1.0-pull.549");
  expect(pull.own).toBe("workngn-runner-pull");
  expect(pull.others).toHaveLength(3);
});
