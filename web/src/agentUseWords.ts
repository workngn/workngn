import type { AgentUseLine } from "./ai";
import { timeWords } from "./costWords";
import { about, cent, dollars } from "./money";

/** The estimated cost of some runs. What nobody knows is never shown as nothing. */
export function sumWords({ cost, unknownCost }: AgentUseLine): string {
  if (unknownCost === 0) return about(cost);
  return cost < cent
    ? "cost unknown"
    : `at least ${dollars(cost - (cost % cent))}`;
}

/** Such as "3 runs, 41 min". */
export const workWords = ({ runs, seconds }: AgentUseLine) =>
  `${runs.toLocaleString()} ${runs === 1 ? "run" : "runs"}, ${timeWords(seconds * 1000)}`;

/** Why some costs are only "at least". Empty if all are known. */
export function unknownWords({ unknownCost }: AgentUseLine): string {
  if (unknownCost === 0) return "";
  return unknownCost === 1
    ? "The cost of 1 run isn't fully known, so the real sum can be higher. "
    : `The cost of ${unknownCost.toLocaleString()} runs isn't fully known, so the real sum can be higher. `;
}
