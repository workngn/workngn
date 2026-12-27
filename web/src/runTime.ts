import { localFormat } from "./localTime";
import type { Run } from "./tickets";

// How far the server's clock is from the time that this page counts since it was opened. This computer's own clock
// can be wrong, or be set right in between.
const offsets = new WeakMap<Run, number>();

/** Remembers the server's time, which stands in every answer. */
export function dateRuns(runs: Run[], response: Response) {
  const date = Date.parse(response.headers.get("Date") ?? "");
  if (!Number.isFinite(date)) return;
  const offset = date - performance.now();
  for (const run of runs) offsets.set(run, offset);
}

/** The server's time in milliseconds, or nothing if it isn't known. */
export function serverNow(run: Run) {
  const offset = offsets.get(run);
  return offset === undefined ? undefined : offset + performance.now();
}

/**
 * The time of something inside a run, whose day stands above it. A run can cross New Year, even
 * between two events in the same log. For anything else, see sentWhen.
 */
export function runTime(text: string, style: "time" | "log" = "time") {
  const when = new Date(text);
  const sameYear = when.getFullYear() === new Date().getFullYear();
  const clock = style === "log" ? "log" : "clock";
  return localFormat(sameYear ? clock : "year").format(when);
}
