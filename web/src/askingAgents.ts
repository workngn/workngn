import type { components } from "./api/schema.gen";
import type { Somebody } from "./people";

/** The agents of a channel, whether each can answer there, and the most that an answer may take. */
export type AgentsToAsk = components["schemas"]["AgentsToAsk"];
export type AgentToAsk = components["schemas"]["AgentToAsk"];
/** What a message sends along if it asks an agent. */
export type Ask = components["schemas"]["AskAgent"];
type Asked = components["schemas"]["AskedAgent"];
type Project = AgentToAsk["projects"][number];

/** What sending a message would ask. The line stands under the box before anyone sends it. */
export type Asking =
  | { kind: "nobody"; line?: string }
  | { kind: "unknown"; line: string } // the server hasn't said yet who can answer
  | { kind: "choose"; line: string; projects: Project[] }
  | { kind: "agent"; line: string; ask: Ask; projects?: Project[] };

/** Finds out what a message asks. "named" are the agents in it, each one once. */
export function whatIsAsked(
  named: Somebody[],
  offers: AgentsToAsk | undefined,
  chosen: { projectId: string; files: boolean },
): Asking {
  const [first, second] = named;
  if (!first) return { kind: "nobody" };
  if (second)
    return {
      kind: "nobody",
      line: "A message can ask only one agent, so this asks none.",
    };
  const { name } = first;
  if (!offers)
    return {
      kind: "unknown",
      line: `The page doesn't know yet whether ${name} can answer here.`,
    };
  const agent = offers.agents.find(({ id }) => id === first.id);
  const [only, another] = agent?.projects ?? [];
  if (!agent || !only) {
    const why = agent ? `: ${whyNot(agent)}` : " any more";
    return {
      kind: "nobody",
      line: `${name} can't answer here${why}. This sends only your message.`,
    };
  }
  const { projects } = agent;
  const project = another
    ? projects.find(({ id }) => id === chosen.projectId)
    : only;
  if (!project)
    return {
      kind: "choose",
      line: `Choose the project that ${name} reads for its answer.`,
      projects,
    };
  const line = [
    `${name} answers here, on ${agent.computerName}, for up to US$${offers.cost}.`,
    !agent.online &&
      "That computer is offline, so your question waits for it, for up to an hour.",
    chosen.files && `${name} doesn't see your files.`,
  ];
  return {
    kind: "agent",
    line: line.filter(Boolean).join(" "),
    ask: {
      agentId: agent.id,
      projectId: project.id,
      computerId: agent.computerId,
    },
    ...(another && { projects }),
  };
}

function whyNot({ ownerName, problem }: AgentToAsk): string {
  switch (problem) {
    case "not-allowed":
      return `only people whom ${ownerName} has chosen can use it`;
    case "no-computer":
      return "its computer isn't connected";
    case "no-project":
      return "this channel belongs to no project";
    case "owner-outside":
      return `${ownerName} can't see this channel`;
    case "no-folder":
      return `${ownerName} hasn't approved a folder for this project`;
    case "off":
      return `${ownerName} hasn't switched on answers for this project`;
    default:
      return "something is missing";
  }
}

/** How far the answer to a question is. Nothing once it's there. */
export function howFar({ agent, state, reason }: Asked): string | undefined {
  const { name } = agent;
  if (state === "answered") return undefined;
  if (state === "waiting") return `Waiting for ${name}'s computer.`;
  if (state === "working") return `${name} is looking for an answer.`;
  switch (reason) {
    case "too-late":
      return `${name} couldn't answer in time.`;
    case "connection-lost":
    case "runner-stopped":
      return `${name}'s computer stopped answering, so there is no answer.`;
    case "day-limit":
      return `${name} has used up today's money for answers. Ask again tomorrow.`;
    case "no-branch":
      return `${name}'s owner hasn't chosen on the computer what it may read, so there is no answer.`;
    case "no-start":
      return `Claude Code doesn't work on ${name}'s computer, so there is no answer.`;
    case "time":
      return `${name} found no answer in the time it has.`;
    case "cost":
      return `${name} found no answer for the money it may use.`;
    case "gone":
    case "not-allowed":
    case "no-computer":
    case "no-project":
    case "owner-outside":
    case "no-folder":
    case "off":
      return `${name} can't answer here any more.`;
    default:
      return `${name} couldn't answer.`;
  }
}
