import { Fragment } from "react";
import { useMatch } from "react-router";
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
  folded?: boolean;
  /** Where something is new. */
  places: UnreadPlace[];
  outbox: Outbox;
};

/** The channels of the person, and what is new in them. */
export function ChannelLinks({
  base,
  channels,
  places,
  outbox,
  folded,
}: Props) {
  const open = useMatch(`${base}/c/:id/*`)?.params.id;
  const unsent = useUnsentPlaces(outbox);
  const byChannel = new Map<string, UnreadPlace[]>();
  for (const place of places) {
    const { channelId } = place;
    const group = byChannel.get(channelId);
    if (group) group.push(place);
    else byChannel.set(channelId, [place]);
  }
  return channels
    .filter((channel) => !channel.archived || channel.id === open)
    .map((channel) => {
      const { id, name, joined } = channel;
      const muted = channel.notify === "muted";
      const level = muted ? (
        "Muted"
      ) : channel.notify === "all" ? (
        // The whole name of the choice would leave a long channel no room.
        <>
          All<span className="w-hidden-text"> messages</span>
        </>
      ) : undefined;
      const here = byChannel.get(id) ?? [];
      const inChannel = here.find((place) => !place.threadId);
      const show =
        id === open ||
        unsent.has(id) ||
        here.some((place) => place.threadId || !muted || mentionsYou(place));
      if (folded && !show) return null;
      const listed = joined || id === open || unsent.has(id);
      return (
        <Fragment key={id}>
          {listed && (
            <SideLink
              to={`${base}/c/${id}`}
              unread={inChannel !== undefined && !muted}
              // Also in a muted channel, because it reaches the inbox from there too.
              mention={inChannel && mentionsYou(inChannel)}
              quiet={muted}
              count={unsent.has(id) ? <NotSent /> : level}
            >
              <ChannelName channel={channel} />
            </SideLink>
          )}
          <NewReplies
            address={`${base}/c/${id}`}
            here={here}
            where={`in #${name}`}
            shown={!listed}
          />
        </Fragment>
      );
    });
}
