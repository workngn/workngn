import { type ReactNode, useEffect, useMemo, useState } from "react";
import {
  Link,
  useLocation,
  useNavigate,
  useNavigationType,
  useParams,
} from "react-router";
import { DirectList, type DirectListProps } from "./BrowseDirect";
import { CannotReply } from "./CannotReply";
import { ChannelMessages } from "./ChannelMessages";
import type { Chat } from "./ChannelPages";
import { CreateHead } from "./CreateHead";
import { ConversationSign } from "./DirectLinks";
import {
  type Conversation,
  type ConversationList,
  type Direct,
  emptyConversation,
  freshFrom,
  freshState,
  namesOf,
  whyClosed,
} from "./direct";
import type { Live } from "./live";
import { createMembers, type MemberList } from "./members";
import { NewConversation } from "./NewConversation";
import { CantShow, Loading } from "./NotLoaded";
import { ThreadMessages } from "./Thread";
import { ThreadPanel } from "./ThreadPanel";
import { useAddress } from "./useAddress";
import { useAnswer } from "./useAnswer";
import { useLinkedMessage } from "./useLinkedMessage";
import { WorkspaceTitle } from "./WorkspaceTitle";
import { WriteBox } from "./WriteBox";
import { personChoices } from "./whoToName";
import "./direct.css";

type PlaceProps = Chat & {
  base: string; // the workspace's address, such as "/w/123"
  channels: { id: string }[];
  /** Missing until the server has answered. */
  list: ConversationList | undefined;
  /** What to show if the address isn't one of a conversation. */
  children: ReactNode;
};

/** The conversation at this address. A conversation has the same kind of address as a channel. */
export function ConversationPage(all: PlaceProps) {
  const { channels, list, children, ...props } = all;
  const { channelId } = useParams();
  const { state } = useLocation();
  if (channels.some(({ id }) => id === channelId)) return children;
  const one =
    (list?.ok && list.conversations.find(({ id }) => id === channelId)) ||
    freshFrom(props, state, channelId);
  if (one) return <OpenConversation key={one.id} {...props} open={one} />;
  if (!list?.ok)
    return (
      <div className="stack">
        <WorkspaceTitle>All direct messages</WorkspaceTitle>
        <h1>All direct messages</h1>
        {list ? (
          <CantShow
            title="Your direct messages can't be shown"
            message={list.message}
          />
        ) : (
          <Loading />
        )}
      </div>
    );
  return children;
}

type OpenProps = Chat & { base: string; open: Conversation };

function OpenConversation({ base, open, ...chat }: OpenProps) {
  const members = useDirectMembers(chat, !open.lastAt);
  if (!open.lastAt && members?.ok)
    open = emptyConversation(open, members.members);
  const { id, closed } = open;
  const names = namesOf(open);
  const address = `${base}/c/${id}`;
  const { threadId, opened, goTo, linkTo, close } = useAddress(address);
  // Whoever just started a conversation writes at once. Going back to it or reloading doesn't count.
  const { state } = useLocation();
  const started =
    useNavigationType() === "PUSH" && freshFrom(chat, state, id) !== undefined;
  // Only once, so coming back from a thread later doesn't jump there again.
  const [shown, setShown] = useState(threadId ? undefined : goTo);
  const { reply, note } = useLinkedMessage({
    channelId: id,
    threadId,
    api: chat.messages,
    onChannel: setShown,
  });
  const messages = {
    channelId: id,
    accountId: chat.accountId,
    accountName: chat.accountName,
    owner: chat.owner,
    readOnly: closed,
    canWrite: !closed,
    api: chat.messages,
    outbox: chat.outbox,
    live: chat.live,
    unread: chat.unread,
  };
  return (
    <div className="beside">
      <div className="channel">
        {/* Without the names, because the browser's history keeps the titles of pages. */}
        <WorkspaceTitle>{`${threadId ? "Thread in a direct" : "Direct"} message`}</WorkspaceTitle>
        <header>
          {/* On a phone the menu is closed, so the way back to the others stands here too. */}
          <Link className="narrow" to={`${base}/direct`}>
            All direct messages
          </Link>
          <h1 id="channel-name" className="direct-title">
            <ConversationSign conversation={open} />
            <span>{names}</span>
          </h1>
        </header>
        <ChannelMessages
          {...messages}
          goTo={shown}
          openThread={threadId}
          linkToThread={(first) => linkTo(`t/${first}`)}
        >
          {!threadId && note}
          {closed ? (
            <CannotReply place={{ channelId: id }} outbox={chat.outbox}>
              <p>{whyClosed(open)}</p>
            </CannotReply>
          ) : (
            <WriteBox
              place={{ channelId: id }}
              label={`Message ${names}`}
              atOnce={started}
              outbox={chat.outbox}
            />
          )}
        </ChannelMessages>
      </div>
      {threadId && (
        <ThreadPanel
          key={threadId}
          title={`Thread with ${names}`}
          opened={opened}
          onClose={close}
        >
          {(box, followPlace) => (
            <ThreadMessages
              {...messages}
              threadId={threadId}
              box={box}
              followPlace={followPlace}
              goTo={reply ?? goTo}
            >
              {note}
              {closed ? (
                <CannotReply
                  place={{ channelId: id, threadId }}
                  outbox={chat.outbox}
                >
                  <p>{whyClosed(open)}</p>
                </CannotReply>
              ) : (
                <WriteBox
                  place={{ channelId: id, threadId }}
                  label="Reply"
                  outbox={chat.outbox}
                  alsoLabel="Also send to the conversation"
                />
              )}
            </ThreadMessages>
          )}
        </ThreadPanel>
      )}
    </div>
  );
}

type AllProps = Pick<
  DirectListProps,
  "owner" | "places" | "outbox" | "writeToPerson"
> & {
  base: string;
  workspaceId: string;
  accountId: string;
  api: Direct;
  list: ConversationList | undefined;
  live: Live;
  onSessionEnded: () => void;
};

const isProblem = (result: MemberList) => !result.ok;

const noMembers = async (): Promise<MemberList> => ({ ok: true, members: [] });

function useDirectMembers(
  {
    workspaceId,
    accountId,
    live,
    onSessionEnded,
  }: Pick<AllProps, "workspaceId" | "accountId" | "live" | "onSessionEnded">,
  needed = true,
) {
  const members = useMemo(
    () =>
      createMembers(
        window.location.origin,
        workspaceId,
        accountId,
        onSessionEnded,
      ),
    [workspaceId, accountId, onSessionEnded],
  );
  const [people, , reload] = useAnswer<MemberList>(
    needed ? members.list : noMembers,
    isProblem,
  );
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["members", "reload"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  return people;
}

/** Starts a conversation, and shows every one there is. */
export function DirectPage(props: AllProps) {
  const { base, workspaceId, accountId, api, list } = props;
  const people = useDirectMembers(props);
  const navigate = useNavigate();
  // Whoever came through "New message" in the menu writes at once.
  const { key, state } = useLocation();
  const wanted = state?.write && !state.listPlace ? key : undefined;
  const others = people?.ok
    ? people.members.filter(({ id }) => id !== accountId)
    : [];
  const problem = [people, list].find((result) => result && !result.ok);
  return (
    <div className="stack direct-page">
      <WorkspaceTitle>All direct messages</WorkspaceTitle>
      <CreateHead
        title="All direct messages"
        button="New message"
        wanted={wanted}
      >
        {people?.ok && others.length > 0
          ? (close) => (
              <NewConversation
                people={personChoices(others)}
                start={api.start}
                onDone={({ conversation }) =>
                  navigate(`${base}/c/${conversation.id}`, {
                    state: freshState({ accountId, workspaceId }, conversation),
                  })
                }
                onCancel={close}
              />
            )
          : undefined}
      </CreateHead>
      {!problem && !(people && list) && <Loading />}
      {problem && !problem.ok && (
        <CantShow
          title="Your direct messages can't be shown"
          message={problem.message}
        />
      )}
      {(list?.ok || others.length > 0) && (
        <DirectList
          {...props}
          conversations={list?.ok ? list.conversations : undefined}
          members={others}
          ready={!!people?.ok && !!list?.ok}
        />
      )}
    </div>
  );
}
