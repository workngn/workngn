import { expect, test } from "vitest";
import { runnerName, runnersFor } from "./runnerName";

test("each computer has its own runner, and an unknown one the normal one", () => {
  expect(runnerName(undefined)).toBe("workbench-runner");
  expect(runnerName({})).toBe("workbench-runner");
  expect(runnerName({ channel: "nightly" as "beta" })).toBe("workbench-runner");
  expect(runnerName({ channel: "beta" })).toBe("workbench-runner-beta");
  expect(runnerName({ channel: "canary" })).toBe("workbench-runner-canary");
});

test("without a computer, the server's version decides", () => {
  for (const version of [undefined, "dev", "0.1.0", "0.1.0-rc.1"])
    expect(runnersFor(version).own).toBe("workbench-runner");
  const { own, others } = runnersFor("0.1.0-beta.3");
  expect(own).toBe("workbench-runner-beta");
  expect(others.map((one) => one.program)).toEqual([
    "workbench-runner",
    "workbench-runner-canary",
  ]);
  expect(runnersFor("0.1.0-canary.812").own).toBe("workbench-runner-canary");
  const pull = runnersFor("0.1.0-pull.549");
  expect(pull.own).toBe("workbench-runner-pull");
  expect(pull.others).toHaveLength(3);
});
