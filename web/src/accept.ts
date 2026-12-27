import { type Agent, usableAgents } from "./agents";
import type { AnswerResult } from "./asking";
import { nameInList } from "./people";
import type { Run, Ticket, Work } from "./tickets";

export type AcceptResult = AnswerResult;

/** Whether the result of this run waits for someone's decision. The server checks it too. */
export const waitsForDecision = (
  run: Run,
  status: Ticket["status"],
): run is Run & { work: Work } =>
  run.state === "finished" &&
  status === "in_review" &&
  !run.accepted &&
  run.work?.saved === true;

/** It ended before any computer took it. So it changed nothing, and the run before it still counts. */
const neverBegan = (run: Run) =>
  run.endedAt !== undefined && run.takenAt === undefined;

/** The run whose result people can decide about, from the newest first. */
export const newestOf = (runs: Run[]): Run | undefined =>
  runs.find((run) => !neverBegan(run)) ?? runs[0];

/** The newest finished run, if every run after it has ended without a result. People can still accept it. */
export function resultOf(runs: Run[]): Run | undefined {
  const last = runs.find((run) => !run.endedAt || run.state === "finished");
  return last?.state === "finished" ? last : undefined;
}

/** The run that went on from this one. */
export const nextOf = (run: Run, runs: Run[]): Run | undefined =>
  runs.find((one) => one.continues === run.number && !neverBegan(one));

/** A run names the computer that holds its work, even after the agent moves. */
export const moved = (run: Run, agent: Agent | undefined) =>
  !!run.computerName &&
  !!agent &&
  (agent.status === "needs_computer" ||
    (!!agent.computerName && agent.computerName !== run.computerName));

export function reviewWords(
  run: Run,
  agent: Agent | undefined,
  earlier: boolean,
) {
  if (agent?.archived)
    return `${agent.name} is archived. Its owner, ${agent.ownerName}, can restore it.`;
  return earlier || moved(run, agent)
    ? mayDoWords(agent, "accept this result")
    : decidersWords(agent);
}

export const movedWords = (run: Run) =>
  `The work is on ${run.computerName}. ${run.agent.name} no longer works there.`;

/** Whether this person can say now that the result is good. "latest" is about the results of the ticket. */
export const mayAccept = (
  run: Run,
  latest: boolean,
  status: Ticket["status"],
  agents: Agent[],
  me: string,
) =>
  latest &&
  waitsForDecision(run, status) &&
  usableAgents(agents, me).some((one) => one.id === run.agent.id);

/**
 * Whether this person can let the agent go on after a run that didn't finish. If the run never got to
 * work, it takes up the work that it was to go on with itself. The server checks it too.
 */
export const mayContinue = (
  run: Run,
  newest: boolean,
  status: Ticket["status"],
  agents: Agent[],
  me: string,
) =>
  newest &&
  !moved(
    run,
    agents.find((one) => one.id === run.agent.id),
  ) &&
  run.reason !== "branch-gone" &&
  ["failed", "stopped", "interrupted"].includes(run.state) &&
  !["todo", "done", "cancelled"].includes(status) &&
  (run.work ? run.work.saved : run.continues !== undefined) &&
  usableAgents(agents, me).some((one) => one.id === run.agent.id);

/** Tells someone who can't use the agent who can, such as "Sam and Ana can answer." */
export function mayDoWords(agent: Agent | undefined, what: string): string {
  const names =
    agent && !agent.archived
      ? [...new Set([agent.ownerName, ...agent.users.map((one) => one.name)])]
          .filter(Boolean)
          .map(nameInList)
      : [];
  if (names.length === 0)
    return `Only people who may use this agent can ${what}.`;
  const last = names.pop();
  return `${names.length > 0 ? `${names.join(", ")} and ${last}` : last} can ${what}.`;
}
export const decidersWords = (agent: Agent | undefined) =>
  mayDoWords(agent, "accept this result or send it back");

/** Says on the ticket whose turn it is, because the buttons are on the page with the changes. */
export function turnWords(
  run: Run,
  status: Ticket["status"],
  agents: Agent[],
  me: string,
): string {
  if (!waitsForDecision(run, status) || run.work.files === 0) return "";
  const agent = agents.find((one) => one.id === run.agent.id);
  return mayAccept(run, true, status, agents, me)
    ? moved(run, agent)
      ? ` ${movedWords(run)} You can still read the changes and accept this result.`
      : " It's your turn: read the changes, then accept this result or send it back."
    : ` ${reviewWords(run, agent, false)}`;
}

/**
 * What Git needs to bring in the accepted work. If the agent went on afterwards, the branch has more than
 * people accepted, so then it's the commit.
 */
export function mergeWords(run: Run, wentOn: boolean) {
  const { branch = "", commit = "" } = run.work ?? {};
  const accepted = run.accepted?.commit || commit;
  // Git can't name a branch with spaces. The saved commit still works.
  if (branch.includes(" "))
    return {
      merge: `git merge ${accepted}`,
      push: `git push origin ${accepted}:refs/heads/accepted-${accepted}`,
    };
  const word = /^[\w./-]+$/.test(branch)
    ? branch
    : `'${branch.replaceAll("'", "'\\''")}'`;
  return wentOn
    ? {
        merge: `git merge ${accepted}`,
        push: `git push origin ${accepted}:refs/heads/${word}-accepted`,
      }
    : { merge: `git merge ${word}`, push: `git push origin ${word}` };
}

/** Where the accepted work is, and who can bring it into the project. */
export function whereWords(run: Run, me: string): string {
  const { work, computerOwner } = run;
  const on = run.computerName ?? "its computer";
  const commit = run.accepted?.commit.slice(0, 7);
  const place = `The work is on ${on}, on the branch ${work?.branch}${commit ? `, commit ${commit}` : ""}.`;
  const who =
    computerOwner && computerOwner.id !== me
      ? `Only ${computerOwner.name} can merge it, in the project's folder there:`
      : "To merge it, do this in the project's folder there:";
  return `${place} ${who}`;
}

/** Comments help as long as the agent could still get them. */
export const canTalk = (run: Run, newest: boolean) =>
  newest && run.endedAt !== undefined && !run.accepted;
