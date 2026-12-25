import { Fragment } from "react";
import { ChannelName } from "./ChannelName";
import type { Channel } from "./channels";
import { NewReplies } from "./NewReplies";
import { NotSent, useUnsentPlaces } from "./NotSent";
import type { Outbox } from "./outbox";
import { SideLink } from "./SideLink";
import { mentionsYou, type UnreadPlace } from "./unread";

type Props = {
  base: string; // the workspace's address, such as "/w/123"
  channels: Channel[];
  /** Where something is new. */
  places: UnreadPlace[];
  outbox: Outbox;
};

/** The channels of the person, and what is new in them. */
export function ChannelLinks({ base, channels, places, outbox }: Props) {
  const unsent = useUnsentPlaces(outbox);
  const byChannel = new Map<string, UnreadPlace[]>();
  for (const place of places) {
    const { channelId } = place;
    const group = byChannel.get(channelId);
    if (group) group.push(place);
    else byChannel.set(channelId, [place]);
  }
  return channels
    .filter((channel) => !channel.archived)
    .map((channel) => {
      const { id, name, joined } = channel;
      const muted = channel.notify === "muted";
      const here = byChannel.get(id) ?? [];
      const inChannel = here.find((place) => !place.threadId);
      return (
        <Fragment key={id}>
          {joined && (
            <SideLink
              to={`${base}/c/${id}`}
              unread={inChannel !== undefined && !muted}
              // Also in a muted channel, because it reaches the inbox from there too.
              mention={inChannel && mentionsYou(inChannel)}
              quiet={muted}
              count={unsent.has(id) ? <NotSent /> : muted && "Muted"}
            >
              <ChannelName channel={channel} />
            </SideLink>
          )}
          <NewReplies
            address={`${base}/c/${id}`}
            here={here}
            where={`in #${name}`}
            shown={!joined}
          />
        </Fragment>
      );
    });
}
