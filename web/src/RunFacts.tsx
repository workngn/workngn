import { toolNames } from "./computers";
import { timeWords } from "./costWords";
import { endReason } from "./runWords";
import { sentWhen } from "./sentWhen";
import { showHidden } from "./showHidden";
import type { MyRun } from "./tickets";

const waits: Record<string, string> = {
  computer: "The agent needs a computer.",
  moved: "The agent moved to another computer. Stop this run and start again.",
  folder: "No folder is approved for this project on the agent's computer.",
  offline: "The agent's computer is offline.",
  "day-limit": "It would put the computer over its cost limit for today.",
  ...Object.fromEntries(
    Object.entries(toolNames).map(([tool, name]) => [
      `missing-${tool}`,
      `${name} is missing on the agent's computer.`,
    ]),
  ),
  turn: "It waits for its turn.",
};

/** Why a run waits or ended, when, and how long it worked. */
export function RunFacts({ run }: { run: MyRun }) {
  const { waiting, ended, reason, detail, since, workedSeconds } = run;
  const why = waiting
    ? run.ticket.blocked &&
      (waiting === "turn" || waiting.startsWith("missing-"))
      ? "Another ticket blocks it."
      : Object.hasOwn(waits, waiting)
        ? waits[waiting]
        : undefined
    : ended && reason !== "person"
      ? endReason(reason ?? "", showHidden(detail ?? ""), "the coding tool")
      : undefined;
  const at = new Date(since);
  return (
    <>
      {why && ` ${why}`}
      {Number.isFinite(at.getTime()) && (
        <>
          {" "}
          {waiting || run.question ? "Waiting since" : "Ended"}{" "}
          <time dateTime={since}>{sentWhen(at)}</time>.
        </>
      )}
      {workedSeconds !== undefined &&
        workedSeconds >= 60 &&
        ` Worked for ${timeWords(workedSeconds * 1000)}.`}
    </>
  );
}
