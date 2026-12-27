import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { type CodingTool, type Computer, toolNames } from "./computers";
import {
  type ActionLevel,
  areActions,
  type ToolAction,
} from "./connectedTools";
import { toolOn } from "./readiness";
import { failure, hasTexts, limit } from "./replies";

export type AgentTool = components["schemas"]["AgentTool"];
export type AgentToolList =
  { ok: true; tools: AgentTool[] } | { ok: false; message: string };
export type AgentTools = ReturnType<typeof createAgentTools>;

const all = "/api/v1/workspaces/{workspaceId}/agents/{agentId}/tools";
const one = `${all}/{toolId}` as const;

/** What an agent's owner can ask about its connected tools. Each answer is the list as it is now. */
export function createAgentTools(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  agentId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const at = (toolId: string) => ({
    params: { path: { workspaceId, agentId, toolId } },
    ...limit(),
  });

  async function answered(
    reply: Promise<{ data?: { tools?: unknown }; error?: unknown }>,
  ): Promise<AgentToolList> {
    try {
      const { data, error } = await reply;
      const tools = data?.tools;
      return Array.isArray(tools) && tools.every(isAgentTool)
        ? { ok: true, tools }
        : failure(error);
    } catch {
      return failure();
    }
  }

  return {
    list: () =>
      answered(
        client.GET(all, {
          params: { path: { workspaceId, agentId } },
          ...limit(),
        }),
      ),
    turn: (toolId: string, on: boolean) =>
      answered(client.PUT(one, { body: { on }, ...at(toolId) })),
    setLimit: (toolId: string, action: string, level: ActionLevel) =>
      answered(
        client.PUT(`${one}/limit`, { body: { action, level }, ...at(toolId) }),
      ),
  };
}

export function unsupportedTools(
  tool: CodingTool,
  computer?: Computer,
): string {
  if (tool !== "claude") return `${toolNames[tool]} can't use connected tools.`;
  const key = toolOn(computer?.tools, tool)?.key;
  return key && key !== "unsupported"
    ? "Claude Code can't use connected tools on this computer yet."
    : "";
}

/** Search what the tool says. A match never guarantees that an action only reads. */
export function matchingActions(actions: ToolAction[], query: string) {
  const words = query.trim().toLowerCase();
  return actions.filter(
    (action) =>
      action.name.toLowerCase().includes(words) ||
      action.description.toLowerCase().includes(words),
  );
}

const strictness: ActionLevel[] = ["allowed", "approval", "blocked"];

/** What counts for this agent: the stricter one of what both owners chose. */
export const levelFor = ({ level, limit }: ToolAction): ActionLevel =>
  limit && strictness.indexOf(limit) > strictness.indexOf(level)
    ? limit
    : level;

/** What the agent's owner can choose. It is never less strict than what the workspace's owners chose. */
export const choicesFor = ({ level }: ToolAction): ActionLevel[] =>
  strictness.slice(strictness.indexOf(level));

function isAgentTool(value: unknown): value is AgentTool {
  if (!hasTexts(value, ["id", "name", "address"])) return false;
  const { on, actions } = value as AgentTool;
  return typeof on === "boolean" && areActions(actions);
}
