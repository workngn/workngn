import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import type { AppLinks } from "./desktopApp";
import { failure, hasTexts, limit } from "./replies";

export type ConnectedTool = components["schemas"]["ConnectedTool"];
export type ToolAction = components["schemas"]["ToolAction"];
export type ActionLevel = components["schemas"]["ActionLevel"];
/** What somebody got when they registered Workngn at the service of a tool. */
export type EnteredProgram = components["schemas"]["NewToolProgram"];
/** A service that only lets in programs that somebody registered there. */
export type UnknownProgram = components["schemas"]["UnknownProgram"];
export type SignInAnswer =
  | { ok: true; address: string }
  | { ok: true; unknown: UnknownProgram }
  | Failure;
type List = components["schemas"]["ConnectedToolList"];
type Failure = { ok: false; message: string };
export type ToolList = ({ ok: true } & List) | Failure;
export type ToolAnswer = { ok: true; tool: ConnectedTool } | Failure;
export type ConnectedTools = ReturnType<typeof createConnectedTools>;

/** What an owner enters for a key. Both are empty if the tool needs none. */
export type EnteredKey = { header: string; key: string };

export const levels: { id: ActionLevel; name: string }[] = [
  { id: "approval", name: "Needs approval" },
  { id: "allowed", name: "Allowed" },
  { id: "blocked", name: "Blocked" },
];

const all = "/api/v1/workspaces/{workspaceId}/connected-tools";
const one = `${all}/{toolId}` as const;

/** Everything the page can ask about the connected tools of one workspace. Nothing here throws. */
export function createConnectedTools(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const here = { params: { path: { workspaceId } } };
  const only = (toolId: string) => ({
    params: { path: { workspaceId, toolId } },
  });
  return {
    async list(): Promise<ToolList> {
      try {
        const { data, error } = await client.GET(all, { ...here, ...limit() });
        const tools: unknown = data?.tools;
        if (data && Array.isArray(tools) && tools.every(isTool))
          return { ok: true, secretsKey: data.secretsKey, tools };
        return failure(error);
      } catch {
        return failure();
      }
    },
    add: (name: string, address: string, entered: EnteredKey) =>
      saved(
        client.POST(all, {
          ...here,
          body: { name, address, ...entered },
          ...limit(),
        }),
      ),
    replaceKey: (toolId: string, entered: EnteredKey) =>
      saved(
        client.PUT(`${one}/key`, {
          ...only(toolId),
          body: entered,
          ...limit(),
        }),
      ),
    /** Asks the tool for its actions. The server waits for up to 30 seconds, and the page a little longer. */
    check: (toolId: string) =>
      saved(
        client.POST(`${one}/check`, {
          ...only(toolId),
          signal: AbortSignal.timeout(40_000),
        }),
      ),
    /** Where the person signs in at the tool. The server asks the tool first, so it takes as long as a check. */
    async signIn(
      toolId: string,
      app?: AppLinks,
      program?: EnteredProgram,
    ): Promise<SignInAnswer> {
      try {
        const { data, error } = await client.POST(`${one}/sign-in`, {
          ...only(toolId),
          body: { page: baseUrl, app, program },
          signal: AbortSignal.timeout(40_000),
        });
        // The app opens no other addresses in the browser.
        if (app && data?.address?.startsWith("http:"))
          return {
            ok: false,
            message: `The app can't open this tool's page, because its address starts with http://. Open ${baseUrl} in your browser, and sign in to the tool there.`,
          };
        if (data?.address && /^https?:\/\//.test(data.address))
          return { ok: true, address: data.address };
        if (hasTexts(data?.unknown, ["service", "returnTo"]))
          return { ok: true, unknown: data?.unknown as UnknownProgram };
        return failure(error);
      } catch {
        return failure();
      }
    },
    /** Ends a sign-in that began in this app, with the word that the browser gave it. */
    async finishSignIn({ toolId, word }: Handover): Promise<Arrival> {
      try {
        const { data, error } = await client.POST(`${one}/sign-in/finish`, {
          ...only(toolId),
          body: { word },
          signal: AbortSignal.timeout(40_000),
        });
        const how = outcomes.find((one) => one === data?.outcome);
        if (how) return { toolId, how };
        return { toolId, how: "failed", words: failure(error).message };
      } catch {
        return { toolId, how: "failed", words: failure().message };
      }
    },
    /** The server refuses if the tool changed the action since this page showed it. */
    setLevel: (toolId: string, action: ToolAction, level: ActionLevel) =>
      saved(
        client.PUT(`${one}/level`, {
          ...only(toolId),
          body: { action: action.name, print: action.print, level },
          ...limit(),
        }),
      ),
    /** Runs at work keep the tool, unless "now" deletes its key at once. */
    async remove(
      toolId: string,
      now: boolean,
    ): Promise<{ ok: true } | Failure> {
      try {
        const { response, error } = await client.DELETE(one, {
          params: {
            path: { workspaceId, toolId },
            query: now ? { now: "true" } : {},
          },
          ...limit(),
        });
        return response.ok ? { ok: true } : failure(error);
      } catch {
        return failure();
      }
    },
  };
}

/** Who uses a tool right now, such as "Claude on APP-12". Empty if nobody does. */
export function usersOf({ usedBy = [] }: ConnectedTool): string {
  const all = usedBy.map(({ agentName, ticket }) =>
    ticket ? `${agentName} on ${ticket}` : agentName,
  );
  return new Intl.ListFormat("en").format(all);
}

const outcomes = ["done", "refused", "failed", "changed"] as const;
export type Arrival = {
  toolId: string;
  how: (typeof outcomes)[number];
  words?: string; // from the server, if it said more
};

/** What the person's browser gives to the app after a sign-in at a tool. */
export type Handover = { toolId: string; word: string };

/** It comes in a link that opens the app. Any website can make one, so the server decides whether it counts. */
export function handoverFrom(hash: string): Handover | undefined {
  const [, toolId, word] = /^#sign-in-app=([\w-]+)\.(\w+)$/.exec(hash) ?? [];
  return toolId && word ? { toolId, word } : undefined;
}

/** How a sign-in went. The server writes it behind the "#" when a person comes back from a tool. */
export function arrivalFrom(hash: string): Arrival | undefined {
  const [, word, toolId] = /^#sign-in=(\w+)\.([\w-]+)$/.exec(hash) ?? [];
  const how = outcomes.find((one) => one === word);
  return how && toolId ? { toolId, how } : undefined;
}

/** What to say about a sign-in that didn't work. Empty if it did. */
export function problemOf({ how, words }: Arrival, name: string): string {
  if (words) return words;
  switch (how) {
    case "done":
      return "";
    case "refused":
      return `${name} didn't let you in, or you stopped there. Nothing changed here.`;
    case "changed":
      return `Someone else changed ${name} here while you signed in, so your sign-in wasn't used.`;
    case "failed":
      return `The sign-in at ${name} didn't work. Nothing changed here. Try again.`;
  }
}

/** The state of a tool: a few words, with the kind and sign of its label. */
export function stateOf(tool: ConnectedTool) {
  if (tool.signIn === "ended")
    return { word: "Sign in again", kind: "problem", icon: "failed" } as const;
  if (tool.signIn === "offered")
    return { word: "Sign-in needed", kind: "plain", icon: "waiting" } as const;
  if (!tool.keyReadable)
    return { word: "Key needed", kind: "problem", icon: "failed" } as const;
  if (!tool.checkedAt)
    return { word: "Not checked", kind: "plain", icon: "waiting" } as const;
  return tool.problem
    ? ({ word: "Doesn't work", kind: "problem", icon: "failed" } as const)
    : ({ word: "Works", kind: "good", icon: "finished" } as const);
}

async function saved(
  request: Promise<{ data?: unknown; error?: unknown }>,
): Promise<ToolAnswer> {
  try {
    const { data, error } = await request;
    return isTool(data) ? { ok: true, tool: data } : failure(error);
  } catch {
    return failure();
  }
}

function isTool(value: unknown): value is ConnectedTool {
  if (!hasTexts(value, ["id", "name", "address", "keyAddedBy", "keyAddedAt"]))
    return false;
  return areActions((value as ConnectedTool).actions);
}

export const areActions = (value: unknown): value is ToolAction[] =>
  Array.isArray(value) &&
  value.every(
    (action) =>
      hasTexts(action, ["name", "description", "print", "level"]) &&
      Array.isArray(action.fields) &&
      action.fields.every((field: unknown) => hasTexts(field, ["name"])),
  );
