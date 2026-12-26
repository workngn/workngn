import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import type { Computer } from "./computers";
import type { IconName, LabelKind } from "./design";
import type { Person } from "./members";
import { failure, hasTexts, limit } from "./replies";

export type Agent = components["schemas"]["Agent"];
export type AgentDetails = components["schemas"]["NewAgent"];
export type AgentChange = components["schemas"]["AgentChange"];
type Failure = { ok: false; message: string };
/** "defaultId" is the agent that this person wants suggested first, while they may use it. */
export type AgentList =
  { ok: true; agents: Agent[]; defaultId?: string } | Failure;
export type AgentResult = { ok: true; agent: Agent } | Failure;
export type Agents = ReturnType<typeof createAgents>;

const everyone = "/api/v1/workspaces/{workspaceId}/agents";
const one = `${everyone}/{agentId}` as const;
const user = `${one}/users/{personId}` as const;
const first = `${one}/default` as const;

/** Everything the page can ask about the agents of one workspace. Nothing here throws. */
export function createAgents(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const here = () => ({ params: { path: { workspaceId } }, ...limit() });
  const at = (agentId: string) => ({
    params: { path: { workspaceId, agentId } },
    ...limit(),
  });

  const about = (agentId: string, personId: string) => ({
    params: { path: { workspaceId, agentId, personId } },
    ...limit(),
  });

  /** Every change is answered with the agent as it is now. */
  async function changed(
    reply: Promise<{ data?: unknown; error?: unknown }>,
  ): Promise<AgentResult> {
    try {
      const { data, error } = await reply;
      return isAgent(data) ? { ok: true, agent: data } : failure(error);
    } catch {
      return failure();
    }
  }

  return {
    async list(): Promise<AgentList> {
      try {
        const { data, error } = await client.GET(everyone, here());
        const agents: unknown = data?.agents;
        if (Array.isArray(agents) && agents.every(isAgent)) {
          const defaultId = data?.defaultAgentId;
          return { ok: true, agents, ...(defaultId && { defaultId }) };
        }
        return failure(error);
      } catch {
        return failure();
      }
    },
    create: (body: AgentDetails) =>
      changed(client.POST(everyone, { body, ...here() })),
    change: (agentId: string, body: AgentChange) =>
      changed(client.PATCH(one, { body, ...at(agentId) })),
    archive: (agentId: string) =>
      changed(client.PUT(`${one}/archive`, at(agentId))),
    restore: (agentId: string) =>
      changed(client.DELETE(`${one}/archive`, at(agentId))),
    /** Deletes the instructions from all earlier runs. The agent keeps those of today. */
    async takeInstructionsOut(
      agentId: string,
    ): Promise<{ ok: true } | Failure> {
      try {
        const { error, response } = await client.DELETE(
          `${one}/earlier-instructions`,
          at(agentId),
        );
        return response.ok ? { ok: true } : failure(error);
      } catch {
        return failure();
      }
    },
    async setDefault(
      agentId: string,
      on: boolean,
    ): Promise<{ ok: true } | Failure> {
      try {
        const { response, error } = await (on
          ? client.PUT(first, at(agentId))
          : client.DELETE(first, at(agentId)));
        return response.ok ? { ok: true } : failure(error);
      } catch {
        return failure();
      }
    },
    share: (agentId: string, personId: string) =>
      changed(client.PUT(user, about(agentId, personId))),
    unshare: (agentId: string, personId: string) =>
      changed(client.DELETE(user, about(agentId, personId))),
  };
}

type StateWords = { words: string; kind: LabelKind; icon: IconName };

/** What to call an agent's state. Never "ready", because no agent can work yet. */
export function stateWords(agent: Agent): StateWords {
  if (agent.archived)
    return { words: "Archived", kind: "plain", icon: "stopped" };
  const states: Record<Agent["status"], StateWords> = {
    online: { words: "Online", kind: "good", icon: "online" },
    offline: { words: "Computer is offline", kind: "plain", icon: "offline" },
    needs_computer: {
      words: "Needs a computer",
      kind: "plain",
      icon: "disconnected",
    },
  };
  return states[agent.status];
}

/** Whether this person can use someone else's agent, or whom to ask. */
export function sharedWords(
  agent: Agent,
  accountId: string,
): string | undefined {
  if (agent.archived || agent.ownerId === accountId) return undefined;
  return agent.users.some((person) => person.id === accountId)
    ? "You can use it"
    : `Ask ${agent.ownerName} to use it`;
}

/** The agents that a person may give work to. The server checks it too. */
export const usableAgents = (agents: Agent[], accountId: string): Agent[] =>
  agents.filter(
    (agent) =>
      !agent.archived &&
      [agent.ownerId, ...agent.users.map((one) => one.id)].includes(accountId),
  );

/** The same agents, with the person's default before the others. */
export const defaultFirst = (agents: Agent[], defaultId?: string): Agent[] => [
  ...agents.filter((one) => one.id === defaultId),
  ...agents.filter((one) => one.id !== defaultId),
];

/** The members who can't use an agent yet. */
export function peopleToAdd(members: Person[], agent: Agent): Person[] {
  const already = [agent.ownerId, ...agent.users.map((person) => person.id)];
  return members.filter((person) => !already.includes(person.id));
}

/** The computers that this person may put an agent on. The server checks it too. */
export function ownComputers(
  computers: Computer[],
  accountId: string,
): Computer[] {
  return computers.filter(
    (computer) =>
      computer.ownerId === accountId && computer.status !== "disconnected",
  );
}

/** Puts an agent as it is now into the list, until the server sends a new one. */
export function putAgent(list: Agent[], agent: Agent): Agent[] {
  return list.some((old) => old.id === agent.id)
    ? list.map((old) => (old.id === agent.id ? agent : old))
    : [...list, agent];
}

function isAgent(value: unknown): value is Agent {
  return (
    hasTexts(value, [
      "id",
      "name",
      "instructions",
      "tool",
      "ownerId",
      "ownerName",
      "computerId",
      "computerName",
      "lastSeenAt",
    ]) &&
    ["online", "offline", "needs_computer"].includes((value as Agent).status) &&
    typeof (value as Agent).archived === "boolean" &&
    Array.isArray((value as Agent).users) &&
    (value as Agent).users.every((person) => hasTexts(person, ["id", "name"]))
  );
}
