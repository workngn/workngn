import { count, numberText } from "./numbers";
import type { ToolCall } from "./tickets";

const reasons: Record<NonNullable<ToolCall["reason"]>, string> = {
  "no-right": "someone lost a right that this needs",
  private: "not everyone can see the ticket",
  removed: "the tool was removed",
  blocked: "blocked",
  approval: "needs approval",
  key: "there was a key in it",
  "too-long": "too long to ask a person",
  second: "another call was waiting for a yes",
  person: "refused",
  late: "nobody allowed it in time",
  changed: "the tool changed the action after the question",
  over: "the run ended before a yes",
  "needs-owner": "refused, until an owner puts the tool right",
  off: "needs approval, which the computer doesn't permit on the page",
};

const ends: Record<ToolCall["state"], string> = {
  refused: "refused",
  asked: "waits for a yes",
  sending: "no answer yet",
  done: "done",
  failed: "didn't work",
  unknown: "we don't know if this happened",
  limit: "too many calls",
};

/** How a call ended, in a few words. */
export function endOf({ state, reason, decidedBy }: ToolCall): string {
  if (reason === "person" && decidedBy) return `refused by ${decidedBy}`;
  const end = reason ? reasons[reason] : ends[state];
  return decidedBy ? `${end}, allowed by ${decidedBy}` : end;
}

/** Such as "Claude used connected tools, 12 calls, 1 refused". */
export function callsName(agent: string, all: ToolCall[]): string {
  const refused = all.filter((one) => one.state === "refused").length;
  const calls = count(all.length, "call");
  const used = all.some(
    (one) => !["asked", "refused", "limit"].includes(one.state),
  );
  return `${agent} ${used ? "used" : "asked to use"} connected tools, ${calls}${refused ? `, ${numberText(refused)} refused` : ""}`;
}
