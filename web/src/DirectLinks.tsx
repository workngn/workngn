import { Fragment } from "react";
import { Link, useMatch } from "react-router";
import { GroupSign, Icon, PersonSign, SideList } from "./design";
import { type Conversation, namesOf, type PersonNote } from "./direct";
import { type Fold, MenuHeading } from "./MenuHeading";
import { NewReplies } from "./NewReplies";
import { NotSent, useUnsentPlaces } from "./NotSent";
import type { Outbox } from "./outbox";
import { SideLink } from "./SideLink";
import { mentionsYou, type UnreadPlace } from "./unread";

type Props = {
  base: string; // the workspace's address, such as "/w/123"
  conversations: Conversation[];
  noteFor?: PersonNote;
  group?: Fold;
  problem?: React.ReactNode;
  /** Where something is new. */
  places: UnreadPlace[];
  outbox: Outbox;
};

const most = 8; // more would push the rest of the side out of view

/** The person's newest conversations, and all with something new or unsent in them. */
export function DirectLinks({
  base,
  conversations,
  noteFor,
  places,
  outbox,
  group,
  problem,
}: Props) {
  const open = useMatch(`${base}/c/:id/*`)?.params.id;
  const unsent = useUnsentPlaces(outbox);
  const newIn = (id: string) => places.filter((one) => one.channelId === id);
  const shown = conversations.filter(
    ({ id }, place) =>
      (!group?.folded && place < most) ||
      id === open ||
      newIn(id).length > 0 ||
      unsent.has(id),
  );
  return (
    <SideList name="Direct messages">
      <MenuHeading
        group={group}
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
      </MenuHeading>
      {problem}
      {shown.map((conversation) => {
        const { id, closed } = conversation;
        const names = namesOf(conversation, noteFor);
        const shared = conversation.people.some((person) => noteFor?.(person));
        const here = newIn(id);
        const inside = here.find((place) => !place.threadId);
        return (
          <Fragment key={id}>
            <SideLink
              to={`${base}/c/${id}`}
              unread={inside !== undefined}
              mention={inside && mentionsYou(inside)}
              quiet={closed}
              count={unsent.has(id) ? <NotSent /> : closed && "Closed"}
            >
              <ConversationSign conversation={conversation} small />
              <span className={shared ? "direct-shared" : "direct-names"}>
                {names}
              </span>
            </SideLink>
            <NewReplies
              address={`${base}/c/${id}`}
              here={here}
              where={`with ${names}`}
            />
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
