import type { LogLine } from "./tickets";

/** A line of the log, and what its command wrote. */
export type LogStep = { line: LogLine; output?: LogLine };

/** Puts the output of a command to the command, if it comes right after it. */
export function joinOutputs(lines: LogLine[]): LogStep[] {
  const steps: LogStep[] = [];
  for (const line of lines) {
    const before = steps.at(-1);
    if (line.kind === "output" && before?.line.kind === "ran" && !before.output)
      before.output = line;
    else steps.push({ line });
  }
  return steps;
}
