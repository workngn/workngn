import { Fragment } from "react";
import { Link } from "react-router";
import { GroupSign, Icon, PersonSign, SideHeading, SideList } from "./design";
import { type Conversation, namesOf } from "./direct";
import { NotSent, useUnsentPlaces } from "./NotSent";
import type { Outbox } from "./outbox";
import { SideLink } from "./SideLink";
import type { UnreadPlace } from "./unread";

type Props = {
  base: string; // the workspace's address, such as "/w/123"
  conversations: Conversation[];
  /** Where something is new. */
  places: UnreadPlace[];
  outbox: Outbox;
};

const most = 8; // more would push the rest of the side out of view

/** The person's newest conversations, and all with something new or unsent in them. */
export function DirectLinks({ base, conversations, places, outbox }: Props) {
  const unsent = useUnsentPlaces(outbox);
  const newIn = (id: string) => places.filter((one) => one.channelId === id);
  const shown = conversations.filter(
    ({ id }, place) => place < most || newIn(id).length > 0 || unsent.has(id),
  );
  return (
    <SideList name="Direct messages">
      <SideHeading
        end={
          <Link
            className="w-side-add"
            to={`${base}/direct`}
            state={{ write: true }}
            aria-label="New message"
            title="New message"
          >
            <Icon name="add" />
          </Link>
        }
      >
        Direct messages
      </SideHeading>
      {shown.map((conversation) => {
        const { id, closed } = conversation;
        const here = newIn(id);
        const threads = here
          .filter((place) => place.threadId)
          .sort((a, b) => a.first - b.first);
        return (
          <Fragment key={id}>
            <SideLink
              to={`${base}/c/${id}`}
              unread={here.some((place) => !place.threadId)}
              quiet={closed}
              count={unsent.has(id) ? <NotSent /> : closed && "Closed"}
            >
              <ConversationSign conversation={conversation} small />
              <span className="direct-names">{namesOf(conversation)}</span>
            </SideLink>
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
                  <span className="w-hidden-text">
                    {" "}
                    with {namesOf(conversation)}
                  </span>
                </span>
              </Link>
            )}
          </Fragment>
        );
      })}
      <SideLink to={`${base}/direct`}>All direct messages</SideLink>
    </SideList>
  );
}

/** The sign of the other person, or how many others there are. */
export function ConversationSign(props: {
  conversation: Conversation;
  small?: boolean;
}) {
  const { people } = props.conversation;
  const [one] = people;
  return people.length === 1 && one ? (
    <PersonSign name={one.name} small={props.small} />
  ) : (
    <GroupSign count={people.length} small={props.small} />
  );
}
