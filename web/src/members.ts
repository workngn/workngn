import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { failure, hasTexts, limit } from "./replies";

export type Person = components["schemas"]["Person"];
export type Role = components["schemas"]["Role"];
type Failure = { ok: false; message: string };
export type MemberList = { ok: true; members: Person[] } | Failure;
export type Members = ReturnType<typeof createMembers>;

const all = "/api/v1/workspaces/{workspaceId}/members";
const one = `${all}/{personId}` as const;

/** Everything the page can ask about the members of one workspace. Nothing here throws. */
export function createMembers(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const only = (personId: string) => ({
    params: { path: { workspaceId, personId } },
    ...limit(),
  });

  return {
    async list(): Promise<MemberList> {
      try {
        const { data, error } = await client.GET(all, {
          params: { path: { workspaceId } },
          ...limit(),
        });
        const members: unknown = data?.members;
        if (Array.isArray(members) && members.every(isPerson)) {
          return { ok: true, members };
        }
        return failure(error);
      } catch {
        return failure();
      }
    },
    changeRole: (personId: string, role: Role) =>
      done(client.PATCH(one, { body: { role }, ...only(personId) })),
    remove: (personId: string) => done(client.DELETE(one, only(personId))),
  };
}

/** Whether this person must stay, because nobody else owns the workspace. */
export function onlyOwner(members: Person[], person: Person): boolean {
  return (
    person.role === "owner" &&
    !members.some((other) => other.role === "owner" && other.id !== person.id)
  );
}

async function done(
  request: Promise<{ response: Response; error?: unknown }>,
): Promise<{ ok: true } | Failure> {
  try {
    const { response, error } = await request;
    return response.ok ? { ok: true } : failure(error);
  } catch {
    return failure();
  }
}

function isPerson(value: unknown): value is Person {
  return hasTexts(value, ["id", "name", "role", "joinedAt"]);
}
