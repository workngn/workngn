import { mayDoWords } from "./accept";
import { type Agent, usableAgents } from "./agents";
import { needsYes, type RunQuestion } from "./asking";
import type { Message } from "./messages";
import { runTime, serverNow } from "./runTime";
import type { Run } from "./tickets";

export const timeOf = (time: string) => runTime(time);

/** The question that still waits, or nothing. */
export const openQuestion = (run: Run): RunQuestion | undefined =>
  run.state === "paused" && !run.question?.answer ? run.question : undefined;

/**
 * Nobody decided about a command in time. The server writes it down a moment later. Only its clock counts. While
 * that isn't known, people can still answer, and the server says whether it's too late.
 */
export function isTooLate(run: Run) {
  const { until, answer } = run.question ?? {};
  const now = serverNow(run);
  return (
    !answer &&
    until !== undefined &&
    now !== undefined &&
    Date.parse(until) <= now
  );
}

/** Whether this person can answer. About a command or a tool, only the owner of the computer decides. */
const canAnswer = (run: Run, agents: Agent[], me: string) =>
  run.question && needsYes(run.question)
    ? run.computerOwner?.id === me
    : usableAgents(agents, me).some((one) => one.id === run.agent.id);

/**
 * A paused run says "Needs you" only to people who can answer. It says "Waiting" to all others, and if
 * it has its answer, or asks nothing, because then it only waits for its computer.
 */
export const lookOf = (run: Run, agents: Agent[], me: string) => {
  const { state, question } = run;
  if (state !== "paused") return state;
  return question &&
    !question.answer &&
    !isTooLate(run) &&
    canAnswer(run, agents, me)
    ? ("needs-you" as const)
    : ("waiting" as const);
};

/** Whole minutes, rounded up, so that it never says 0 while there is time. */
export function timeLeft(until: string, now: number): string {
  const minutes = Math.ceil((Date.parse(until) - now) / 60_000);
  if (minutes <= 0) return "Time is over";
  return minutes === 1 ? "Less than 1 min left" : `${minutes} min left`;
}

// Why the computer couldn't go on after the answer.
const holds: Record<string, string> = {
  "copy-changed":
    "It can't go on yet, because its copy has changes that aren't in a commit, or another branch is open there. The program on its computer says what to do.",
  "not-saved":
    "It can't go on yet, because its computer hasn't saved the earlier work. The program there says why.",
  "no-copy":
    "It can't go on yet, because its computer couldn't open the copy. The program there says why.",
  "no-skills":
    "It can't go on yet, because its computer couldn't get the agent's skills. The program there says why.",
  "no-secrets":
    "It can't go on yet, because its computer couldn't get the agent's secrets. The program there says why.",
};

/** Why a paused run waits. */
export function pausedWords(
  run: Run,
  agent: Agent | undefined,
  accountId: string,
): string {
  const { question, holdReason, pausedUntil, computerOwner } = run;
  if (question && isTooLate(run) && agent?.status === "offline") {
    const what = question.kind === "action" ? "this" : "the command";
    return `Nobody decided in time, so ${what} was refused. It waits for the computer to come online.`;
  }
  if (question && isTooLate(run))
    return question.kind === "action"
      ? "Nobody decided in time. It goes on without that in a moment."
      : "Nobody decided in time. It goes on without the command in a moment.";
  if (question && !question.answer)
    return `It has been waiting for an answer since ${timeOf(question.askedAt)}. Meanwhile, nothing runs.`;
  const on = run.computerName ?? agent?.computerName ?? "its computer";
  const next = () => {
    if (agent?.status === "offline") return `It goes on when ${on} is online.`;
    if (pausedUntil) {
      const raise =
        computerOwner?.id === accountId
          ? "you raise"
          : `${computerOwner?.name || "its owner"} raises`;
      return `The maximum cost of this run would put ${on} over its cost limit for today, so it goes on after ${timeOf(pausedUntil)}, or once ${raise} the limits there.`;
    }
    if (holdReason)
      return `${holds[holdReason] ?? "Its computer can't go on yet."} It tries again every few minutes.`;
    return "It goes on in a moment.";
  };
  return next(); // who answered stands below it, see decidedWords
}

/** The line after a decision, such as "You answered" and "The older one". "mine" if this person just did it. */
export function decidedWords(
  question: RunQuestion,
  mine: boolean,
): { who: string; what: string } | undefined {
  const { answer, text } = question;
  if (!answer) return undefined;
  const { author, chosenBy, decision, gone } = answer;
  const who = mine ? "You" : chosenBy || author;
  if (needsYes(question)) {
    if (!author)
      return { who: "Nobody decided in time, so this was refused", what: text };
    if (decision === "refused") return { who: `${who} refused`, what: text };
    const long = decision === "run" ? " for this run" : "";
    return { who: `${who} allowed${long}`, what: text };
  }
  const by = chosenBy ? ` with a reply by ${author}` : "";
  return {
    who: `${who} answered${by}`,
    what: gone ? `That reply was ${gone} later.` : answer.text,
  };
}

/** Who decided, and what. */
export function answeredWords(question: RunQuestion): string {
  const { answer, kind } = question;
  if (!answer) return "";
  const { author, chosenBy, decision, gone } = answer;
  if (!needsYes(question)) {
    const who = chosenBy
      ? `${chosenBy} answered with a reply by ${author}.`
      : `${author} answered.`;
    return gone ? `${who} That reply was ${gone} later.` : who;
  }
  const it = kind === "command" ? "the command" : "this";
  if (!author) return `Nobody decided in time, so ${it} was refused.`;
  if (decision === "refused") return `${author} refused ${it}.`;
  return `${author} allowed ${it} ${decision === "run" ? "for this run" : "once"}.`;
}

/** Whether a line in the thread is about this question, and not an earlier one of the same run. */
export const isAbout = (
  { run, sentAt }: Pick<Message, "run" | "sentAt">,
  asking: Run,
) =>
  asking.question !== undefined &&
  run?.number === asking.number &&
  Date.parse(sentAt) >= Date.parse(asking.question.askedAt);

/** For somebody who can't decide: who can. */
export function whoDecides(run: Run, agent: Agent | undefined): string {
  const { question, computerOwner } = run;
  if (!question || !needsYes(question)) return mayDoWords(agent, "answer");
  const until = question.until ? ` until ${timeOf(question.until)}` : "";
  return `Only ${computerOwner?.name ?? "the owner of the computer"} can decide this${until}.`;
}

/** What the agent gets: the choice, and what the person wrote. */
export const answerFrom = (choice: string, text: string) =>
  [choice, text.trim()].filter(Boolean).join("\n");

/**
 * The fields of a call, one by one. A text stands there as it is, and everything else as JSON. If the page
 * couldn't show exactly what is sent, such as a very long number, there is nothing, and people get the JSON.
 */
export function fieldsOf(json: string): { name: string; value: string }[] {
  try {
    const all: unknown = JSON.parse(json);
    if (JSON.stringify(all) !== json || typeof all !== "object" || !all)
      return [];
    return Object.entries(all).map(([name, value]) => ({
      name,
      value: typeof value === "string" ? value : JSON.stringify(value),
    }));
  } catch {
    return [];
  }
}
