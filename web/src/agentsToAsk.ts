import { connect } from "./api/client";
import type { AgentsToAsk } from "./askingAgents";
import { limit } from "./replies";

/** Gets the agents that people can ask in a channel. Nothing if the server doesn't answer. */
export function createAgentsToAsk(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  return async (channelId: string): Promise<AgentsToAsk | undefined> => {
    try {
      const { data } = await client.GET(
        "/api/v1/workspaces/{workspaceId}/channels/{channelId}/agents",
        { params: { path: { workspaceId, channelId } }, ...limit() },
      );
      return Array.isArray(data?.agents) ? data : undefined;
    } catch {
      return undefined;
    }
  };
}
