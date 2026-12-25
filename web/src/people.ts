import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import type { Channel, ChannelResult } from "./channels";
import type { Person } from "./members";
import { failure, hasTexts, limit } from "./replies";

/** Someone in a channel. */
export type Somebody = components["schemas"]["Author"];
type Failure = { ok: false; message: string };
export type PeopleList = { ok: true; people: Somebody[] } | Failure;
export type ChannelPeopleApi = ReturnType<typeof createChannelPeople>;

const channel = "/api/v1/workspaces/{workspaceId}/channels/{channelId}";
const all = `${channel}/members` as const;
const one = `${all}/{personId}` as const;

/** Everything the page can ask about who is in a channel. Nothing here throws. */
export function createChannelPeople(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const inside = (channelId: string) => ({
    params: { path: { workspaceId, channelId } },
    ...limit(),
  });
  const only = (channelId: string, personId: string) => ({
    params: { path: { workspaceId, channelId, personId } },
    ...limit(),
  });

  return {
    async list(channelId: string): Promise<PeopleList> {
      try {
        const { data, error } = await client.GET(all, inside(channelId));
        const people: unknown = data?.people;
        if (Array.isArray(people) && people.every(isSomebody)) {
          return { ok: true, people };
        }
        return failure(error);
      } catch {
        return failure();
      }
    },
    add: (channelId: string, personId: string) =>
      done(client.PUT(one, only(channelId, personId))),
    remove: (channelId: string, personId: string) =>
      done(client.DELETE(one, only(channelId, personId))),
    /** Hides a channel from everyone who isn't in it. This can't be undone. */
    makePrivate: (channelId: string) =>
      privateFrom(client.PUT(`${channel}/private`, inside(channelId))),
    /** Creates a channel that only this person can see, until they add others. */
    createPrivate: (name: string, requestId: string) =>
      privateFrom(
        client.POST("/api/v1/workspaces/{workspaceId}/channels", {
          params: { path: { workspaceId } },
          body: { name, private: true, requestId },
          ...limit(),
        }),
      ),
  };
}

/** The members of the workspace who aren't in the channel yet, by name. */
export function whoCanBeAdded(members: Person[], people: Somebody[]): Person[] {
  const here = new Set(people.map((person) => person.id));
  return members
    .filter((member) => !here.has(member.id))
    .sort((a, b) => a.name.localeCompare(b.name));
}

/** What to ask before a channel becomes private. The count includes the person who is asked. */
export function privateQuestion(name: string, count: number): string {
  const who = count === 1 ? "Only you" : `Only the ${count} people in it`;
  return `Make #${name} private? ${who} will see it and its messages. Nobody can make it public again.`;
}

async function privateFrom(
  request: Promise<{ data?: unknown; error?: unknown }>,
): Promise<ChannelResult> {
  try {
    const { data, error } = await request;
    return isPrivate(data) ? { ok: true, channel: data } : failure(error);
  } catch {
    return failure();
  }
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

function isSomebody(value: unknown): value is Somebody {
  return hasTexts(value, ["id", "name"]);
}

function isPrivate(value: unknown): value is Channel {
  return hasTexts(value, ["id", "name"]) && (value as Channel).private === true;
}
