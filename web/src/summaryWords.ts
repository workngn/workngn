import type { Run } from "./tickets";

type Summary = NonNullable<Run["summary"]>;

/** Whose words they are. After a stop or an error, the last ones needn't be about the result. */
export const saidBy = (agent: string, state: Run["state"]) =>
  state === "finished" ? `${agent} says` : `The last words of ${agent}`;

/** What the computer saw itself. We don't guess which command is a test. */
export function seenWords(agent: string, summary: Summary): string {
  const { ran, commands, changedAfter } = summary;
  if (ran === 0) return `${agent} ran no commands, so nothing was tested.`;
  const count = ran === 1 ? "1 command" : `${ran} commands`;
  const last = commands.length < ran ? " The last ones:" : "";
  const after = changedAfter
    ? ` It changed files after the last one, so that change wasn't tested.`
    : "";
  return `${agent} ran ${count}.${after}${last}`;
}
