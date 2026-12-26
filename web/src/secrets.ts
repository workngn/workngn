import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { failure, hasTexts, limit } from "./replies";
import type { Workspace } from "./workspaces";

export type Secret = components["schemas"]["AgentSecret"];
export type NewSecret = components["schemas"]["NewAgentSecret"];
export type SecretList =
  { ok: true; secrets: Secret[] } | { ok: false; message: string };
export type Secrets = ReturnType<typeof createSecrets>;

const all = "/api/v1/workspaces/{workspaceId}/agents/{agentId}/secrets";
const one = `${all}/{secretName}` as const;

/**
 * What an agent's owner can ask about its secrets. The server never sends a value back. Each answer
 * is the list as it is now. Nothing here throws.
 */
export function createSecrets(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  agentId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const here = () => ({
    params: { path: { workspaceId, agentId } },
    ...limit(),
  });
  const at = (secretName: string) => ({
    params: { path: { workspaceId, agentId, secretName } },
    ...limit(),
  });

  async function answered(
    reply: Promise<{ data?: { secrets?: unknown }; error?: unknown }>,
  ): Promise<SecretList> {
    try {
      const { data, error } = await reply;
      const secrets = data?.secrets;
      if (Array.isArray(secrets) && secrets.every(isSecret))
        return { ok: true, secrets };
      return failure(error);
    } catch {
      return failure();
    }
  }

  return {
    list: () => answered(client.GET(all, here())),
    add: (body: NewSecret) => answered(client.POST(all, { body, ...here() })),
    replace: (name: string, value: string) =>
      answered(client.PUT(one, { body: { value }, ...at(name) })),
    remove: (name: string) => answered(client.DELETE(one, at(name))),
  };
}

/**
 * What to know before an agent loses its secrets, to put behind a question. It's empty while nobody
 * can have secrets here.
 */
export const goneWords = (
  workspace: Workspace,
  whose: "Its" | "Its agents'" | "Your agents'" | "Their agents'",
) =>
  workspace.agentSecrets
    ? ` ${whose} secrets are deleted. Nobody can bring them back here. A computer could still have a copy, so also replace them at their websites.`
    : "";

const isSecret = (value: unknown): value is Secret =>
  hasTexts(value, ["name", "website", "changedAt"]);
