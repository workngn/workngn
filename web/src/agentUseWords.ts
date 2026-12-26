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

const short = new Intl.NumberFormat("en", {
  notation: "compact",
  maximumFractionDigits: 1,
  roundingMode: "trunc", // so "at least" is always true
} as Intl.NumberFormatOptions);

/** Such as "1.2M tokens in (900K from the cache), 40K out". Nobody knows all of them for some runs. */
export function tokenWords(line: AgentUseLine): string {
  const { unknownTokens, input, cached, output } = line;
  const partly = unknownTokens > 0;
  if (partly && input + output === 0) return "tokens not known";
  const kept = cached > 0 ? ` (${short.format(cached)} from the cache)` : "";
  return `${partly ? "at least " : ""}${short.format(input)} tokens in${kept}, ${short.format(output)} out`;
}

/** Such as "3 runs, 41 min". */
export const workWords = ({ runs, seconds }: AgentUseLine) =>
  `${runs.toLocaleString()} ${runs === 1 ? "run" : "runs"}, ${timeWords(seconds * 1000)}`;

/** Why some costs and tokens are only "at least". Empty if all are known. */
export function unknownWords(line: AgentUseLine): string {
  const words = (what: string, count: number) =>
    count === 0
      ? ""
      : `The ${what} of ${count.toLocaleString()} ${count === 1 ? "run" : "runs"} ${what === "cost" ? "isn't" : "aren't"} fully known, so the real sum can be higher. `;
  return words("cost", line.unknownCost) + words("tokens", line.unknownTokens);
}
