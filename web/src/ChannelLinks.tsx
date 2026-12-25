import { Fragment } from "react";
import { Link } from "react-router";
import { ChannelName } from "./ChannelName";
import type { Channel } from "./channels";
import { Icon } from "./design";
import { NotSent, useUnsentPlaces } from "./NotSent";
import type { Outbox } from "./outbox";
import { SideLink } from "./SideLink";
import type { UnreadPlace } from "./unread";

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
  return channels
    .filter((channel) => !channel.archived)
    .map((channel) => {
      const { id, name, joined } = channel;
      const muted = channel.notify === "muted";
      const here = places.filter((place) => place.channelId === id);
      const isNew = here.some((place) => !place.threadId);
      const threads = here
        .filter((place) => place.threadId)
        .sort((a, b) => a.first - b.first);
      return (
        <Fragment key={id}>
          {joined && (
            <SideLink
              to={`${base}/c/${id}`}
              unread={isNew && !muted}
              quiet={muted}
              count={unsent.has(id) ? <NotSent /> : muted && "Muted"}
            >
              <ChannelName channel={channel} />
            </SideLink>
          )}
          {threads[0] && (
            <Link
              className="w-row new-replies"
              to={`${base}/c/${id}/t/${threads[0].threadId}`}
            >
              <Icon name="reply" />
              <span>
                {threads.length === 1
                  ? "New replies in a thread"
                  : `New replies in ${threads.length} threads`}
                {joined ? (
                  <span className="w-hidden-text"> in #{name}</span>
                ) : (
                  ` in #${name}`
                )}
              </span>
            </Link>
          )}
        </Fragment>
      );
    });
}
