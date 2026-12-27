import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { byName } from "./nameOrder";
import { failure, hasTexts, limit } from "./replies";

export type Channel = components["schemas"]["Channel"];
/** What the person hears about from a channel. */
export type Notify = components["schemas"]["Notify"];
type Failure = { ok: false; message: string };
export type ChannelList = { ok: true; channels: Channel[] } | Failure;
export type ChannelResult = { ok: true; channel: Channel } | Failure;
export type Channels = ReturnType<typeof createChannels>;

const one = "/api/v1/workspaces/{workspaceId}/channels/{channelId}";

/** Everything the page can ask about the channels of one workspace. Nothing here throws. */
export function createChannels(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  let previous: Channel[] = [];
  const all = () => ({ params: { path: { workspaceId } }, ...limit() });
  const only = (channelId: string) => ({
    params: { path: { workspaceId, channelId } },
    ...limit(),
  });

  return {
    async list(): Promise<ChannelList> {
      try {
        const { data, error } = await client.GET(
          "/api/v1/workspaces/{workspaceId}/channels",
          all(),
        );
        const channels: unknown = data?.channels;
        if (Array.isArray(channels) && channels.every(isChannel)) {
          // A refresh can change membership or notifications without changing names.
          const fresh = new Map(channels.map((one) => [one.id, one]));
          if (
            previous.length === channels.length &&
            previous.every(({ id, name }) => fresh.get(id)?.name === name)
          ) {
            previous = previous.map(({ id }) => fresh.get(id) as Channel);
          } else {
            previous = channels.sort(byName);
          }
          return { ok: true, channels: previous };
        }
        return failure(error);
      } catch {
        return failure();
      }
    },
    create: (name: string, requestId: string) =>
      channelFrom(
        client.POST("/api/v1/workspaces/{workspaceId}/channels", {
          body: { name, requestId },
          ...all(),
        }),
      ),
    /** "nameFrom" is the name that the person saw. */
    rename: (id: string, name: string, nameFrom?: string) =>
      channelFrom(client.PATCH(one, { body: { name, nameFrom }, ...only(id) })),
    join: (id: string) =>
      channelFrom(client.PUT(`${one}/membership`, only(id))),
    leave: (id: string) =>
      channelFrom(client.DELETE(`${one}/membership`, only(id))),
    notify: (id: string, notify: Notify) =>
      channelFrom(
        client.PUT(`${one}/notify`, { body: { notify }, ...only(id) }),
      ),
    archive: (id: string) =>
      channelFrom(client.PUT(`${one}/archive`, only(id))),
    restore: (id: string) =>
      channelFrom(client.DELETE(`${one}/archive`, only(id))),
  };
}

/**
 * Adds a channel to a list, or replaces its older version. A private channel that the person left
 * only goes, because they can't see it any more.
 */
export function putChannel(list: Channel[], channel: Channel): Channel[] {
  const index = list.findIndex((one) => one.id === channel.id);
  if (channel.private && !channel.joined)
    return list.filter((one) => one.id !== channel.id);
  if (list[index]?.name === channel.name) return list.with(index, channel);
  const others = list.filter((one) => one.id !== channel.id);
  return others.concat(channel).sort(byName);
}

async function channelFrom(
  request: Promise<{ data?: unknown; error?: unknown }>,
): Promise<ChannelResult> {
  try {
    const { data, error } = await request;
    return isChannel(data) ? { ok: true, channel: data } : failure(error);
  } catch {
    return failure();
  }
}

function isChannel(value: unknown): value is Channel {
  if (!hasTexts(value, ["id", "name", "notify"])) return false;
  const {
    joined,
    archived,
    general,
    private: hidden,
  } = value as Record<string, unknown>;
  return [joined, archived, general, hidden].every(
    (one) => typeof one === "boolean",
  );
}
