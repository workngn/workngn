import { expect, test } from "vitest";
import { joinOutputs } from "./runLog";
import type { LogLine } from "./tickets";

const line = (number: number, kind: LogLine["kind"]): LogLine => ({
  number,
  kind,
  happenedAt: "2026-12-24T10:00:00Z",
  text: `${number}`,
  file: "",
  added: 0,
  removed: 0,
  failed: false,
  cut: false,
});

test("an output belongs to the command right before it", () => {
  const steps = joinOutputs([
    line(1, "ran"),
    line(2, "output"),
    line(3, "output"),
    line(4, "ran"),
    line(5, "said"),
    line(6, "output"),
  ]);
  expect(steps.map((one) => [one.line.number, one.output?.number])).toEqual([
    [1, 2],
    [3, undefined],
    [4, undefined],
    [5, undefined],
    [6, undefined],
  ]);
});

test("a missing command never gets another command's output", () => {
  expect(joinOutputs([line(1, "ran"), line(3, "output")])).toHaveLength(2);
});

test("live pages keep earlier steps and join a split command like a reload", () => {
  const lines = [line(1, "note"), line(2, "ran"), line(3, "output")];
  const steps = joinOutputs(lines.slice(0, 2));
  const first = steps[0];
  joinOutputs(lines.slice(2), steps);
  expect(steps).toEqual(joinOutputs(lines));
  expect(steps[0]).toBe(first);
});
