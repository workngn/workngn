import { type CodingTool, type Computer, toolNames } from "./computers";
import { Note } from "./design";
import { mustWait } from "./readiness";

/**
 * Where agents can't work yet: with an older runner, on a system without a place for the API key, or beside a Workngn on
 * the same Mac. Every page that offers an agent there says it, so that nobody waits for nothing.
 */
export function NotYet({
  computer,
  tool,
  start,
}: {
  computer: Computer | undefined;
  tool: CodingTool;
  /** The name of the agent that somebody is about to start. */
  start?: string;
}) {
  if (!computer || !mustWait(computer.tools, tool)) return null;
  return (
    <Note>
      Agents can't work on {computer.name} with {toolNames[tool]} yet.{" "}
      {start
        ? `If you start ${start}, it waits until they can.`
        : "“Computers” says why."}
    </Note>
  );
}

/** Tells who can change an agent, on the page of one that this person can't change. */
export function WhoEdits(agent: { ownerName?: string; archived: boolean }) {
  if (agent.archived) return <Note>An archived agent can't be edited.</Note>;
  return (
    agent.ownerName && <Note>Only {agent.ownerName} can edit this agent.</Note>
  );
}
