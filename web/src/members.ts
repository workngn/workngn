import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { nameInList } from "./people";
import { done, failure, hasTexts, limit } from "./replies";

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

export function inviteHint(members: Person[]): string {
  const owners = members.filter((person) => person.role === "owner");
  const who =
    owners.length > 2
      ? "The owners"
      : owners.map((owner) => nameInList(owner.name)).join(" and ");
  return `${who} can invite people and change roles.`;
}

/** Whom a member asks for what only owners can do. */
export function askOwner(members: Person[], people?: { id: string }[]): string {
  let owners = members.filter((person) => person.role === "owner");
  if (people) {
    const here = new Set(people.map((person) => person.id));
    const joined = owners.filter((owner) => here.has(owner.id));
    if (!joined.length) {
      const who =
        owners.length && owners.length <= 2
          ? owners.map((owner) => owner.name).join(" or ")
          : "a workspace owner";
      return `Add ${who} first.`;
    }
    owners = joined;
  }
  return owners.length > 2 || owners.length === 0
    ? "Ask one of them."
    : `Ask ${owners.map((owner) => nameInList(owner.name)).join(" or ")}.`;
}

function isPerson(value: unknown): value is Person {
  return hasTexts(value, ["id", "name", "role", "joinedAt"]);
}
