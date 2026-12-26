import type { LogLine } from "./tickets";

/** A line of the log, and what its command wrote. */
export type LogStep = { line: LogLine; output?: LogLine };

/** Append one page. A command can be the last step of the previous page. */
export function joinOutputs(
  lines: LogLine[],
  steps: LogStep[] = [],
): LogStep[] {
  for (const line of lines) {
    const before = steps.at(-1);
    if (
      line.kind === "output" &&
      before?.line.kind === "ran" &&
      before.line.number + 1 === line.number &&
      !before.output
    ) {
      // A view of the earlier page may still be on screen.
      steps[steps.length - 1] = { line: before.line, output: line };
    } else steps.push({ line });
  }
  return steps;
}
