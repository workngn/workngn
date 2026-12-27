import { cent } from "./money";
import { serverNow } from "./runTime";
import type { Run } from "./tickets";

/** How long a run worked and what it cost, such as "after 12 min, about US$1.40". Nothing if it never worked. */
export function costWords(run: Run, now: Date): string | undefined {
  if (!run.takenAt) return undefined;
  if (run.state === "working") return `for ${timeWords(workedFor(run, now))}`;
  const cost = run.cost === undefined ? "cost unknown" : moneyWords(run.cost);
  return `after ${timeWords(workedFor(run, now))}, ${cost}`;
}

/** All runs of a ticket together. Nothing if there is only one, because it already says this itself. */
export function totalWords(runs: Run[]): string | undefined {
  const worked = runs.filter((run) => run.takenAt && run.endedAt);
  if (worked.length < 2) return undefined;
  const known = worked.flatMap((run) => run.cost ?? []);
  const cost = known.reduce((sum, one) => sum + one, 0);
  const unknown = worked.length - known.length;
  const long = worked.reduce((sum, run) => sum + workedFor(run), 0);
  const now = runs.some(
    (run) => run.state === "working" || run.state === "paused",
  );
  const start = `${worked.length} runs${now ? " before this one" : ""}, ${timeWords(long)}`;
  if (unknown === 0) return `${start}, ${moneyWords(cost)}`;
  // Add in billionths of a dollar, as the usage report does. Even 0.29 * 100 falls short of 29.
  const billionths = known.reduce(
    (sum, one) => sum + Math.floor(one * 1_000_000_000),
    0,
  );
  const cents = Math.floor(billionths / cent);
  if (cents === 0) return `${start}. Their cost isn't known`;
  return `${start}, at least ${dollars(cents / 100)}. The cost of ${unknown} ${unknown === 1 ? "run" : "runs"} isn't known`;
}

/**
 * In milliseconds, without the time that the agent waited for an answer. What is still open counts until
 * now, by the server's clock. If that isn't known, it's this computer's, which can be wrong.
 */
function workedFor(run: Run, now = new Date()) {
  const end = serverNow(run) ?? now.getTime();
  const since = run.workingSince ? Date.parse(run.workingSince) : end;
  return (run.workedSeconds ?? 0) * 1000 + Math.max(0, end - since);
}

export function timeWords(milliseconds: number): string {
  const minutes = Math.floor(milliseconds / 60_000);
  if (minutes < 1) return "less than 1 min";
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  return [hours && `${hours} h`, rest && `${rest} min`]
    .filter(Boolean)
    .join(" ");
}

export function moneyWords(cost: number): string {
  if (cost === 0) return "no cost";
  return cost < 0.01 ? "less than US$0.01" : `about ${dollars(cost)}`;
}

const dollars = (cost: number) => `US$${cost.toFixed(2)}`;
