import { memo, type ReactNode, useEffect, useMemo, useRef } from "react";
import { Link } from "react-router";
import { CopyDetails } from "./CopyDetails";
import type { Live } from "./live";
import { MessageList } from "./MessageList";
import { MessageRow, type ThreadLink } from "./MessageRow";
import {
  addNewest,
  applyChannelNews,
  deleteMessage,
  editMessage,
  type History,
  type Message,
  type Messages,
  type Place,
  withHeld,
} from "./messages";
import { keepsTrying } from "./NotLoaded";
import { type HiddenReply, hiddenReplies, type Outbox } from "./outbox";
import { useNamedInTexts } from "./PlaceLink";
import { reactInHistory } from "./reactions";
import type { Unread } from "./unread";
import { type GoTo, useGoTo } from "./useGoTo";
import { useHeld } from "./useHeld";
import { type Source, useMessages } from "./useMessages";
import { useReading } from "./useReading";
import { readByKeyboard, StillView, useScrolling } from "./useScrolling";

type Props = {
  channelId: string;
  accountId: string;
  accountName: string;
  owner: boolean;
  readOnly: boolean;
  api: Messages;
  outbox: Outbox;
  live: Live;
  unread: Unread;
  canWrite: boolean; // reply and react too
  openThread: string | undefined;
  linkToThread: ThreadLink["linkTo"];
  /** Hears which messages are new for this person, until they leave the channel. */
  onNew?: (fresh: Fresh | undefined) => void;
  /** The message to show. */
  goTo?: GoTo | undefined;
  /** For an empty channel that nobody else is in. It leads to adding people. */
  addPeople?: ReactNode;
  /** Until the page knows that, an empty channel says nothing. Else its words would change at once. */
  peopleUnknown?: boolean;
  /** What is below the messages, such as the box to write in. */
  children: ReactNode;
};

/** What is new: the messages from this number on. The page may not have all of them. */
export type Fresh = { from: number; history: History };

/** The messages of one channel. */
export function ChannelMessages(props: Props) {
  const { channelId, accountId, api, outbox, live, openThread } = props;
  const source = useMemo<Source<History>>(
    () => ({
      place: { channelId },
      load: (before) => api.list(channelId, before),
      applyNews: applyChannelNews,
      addSent: addNewest,
    }),
    [api, channelId],
  );
  const {
    history,
    failure,
    waiting,
    entries,
    update,
    change,
    loadEarlier,
    ...rest
  } = useMessages(source, outbox, live);

  const newest = waiting.at(-1)?.id ?? history?.messages.at(-1)?.id;
  const unsent = waiting.filter((entry) => entry.problem).length;
  const shown = new Set(history?.messages.map(({ id }) => id));
  const hidden = hiddenReplies(outbox, channelId, shown, openThread);
  const keepPlace = useScrolling(newest, waiting.length > 0, unsent);
  const cards = useNamedInTexts();
  const { list, newFrom, bar, marks, newInThreads } = useReading({
    unread: props.unread,
    place: source.place,
    me: props.accountId,
    history,
    linked: Boolean(props.goTo),
    hasGap: rest.hasGap,
    loading: rest.loading,
    problem: rest.problem,
    loadEarlier: () => loadEarlier(keepPlace),
  });
  const { onNew } = props;
  useEffect(
    () => onNew?.(history && newFrom ? { from: newFrom, history } : undefined),
    [onNew, history, newFrom],
  );
  const { held, hold } = useHeld(live, outbox, source.place);
  const area = useRef<HTMLDivElement>(null);
  useGoTo({
    goTo: props.goTo,
    messages: history?.messages,
    earlier: history?.earlier ?? false,
    history: area,
    ...rest,
    loadEarlier: () => loadEarlier(keepPlace),
  });

  // Replies that couldn't be sent, in threads that aren't open. Nobody would see them.
  const unsentReplies = new Set(
    entries
      .filter((entry) => entry.problem && entry.threadId !== openThread)
      .map((entry) => entry.threadId),
  );

  return (
    <>
      <StillView
        content={history}
        beside={openThread}
        marks={marks}
        cards={cards}
      />
      {/* biome-ignore lint/a11y/noStaticElementInteractions: it only keeps its place while the keyboard is inside */}
      <div
        className="history"
        ref={area}
        onFocus={({ currentTarget, target }) => {
          if (!target.matches(readByKeyboard)) return;
          // A short history sits at the bottom. Scrolling can't undo a shrinking gap above it.
          currentTarget.style.marginTop =
            getComputedStyle(currentTarget).marginTop;
        }}
        onBlur={({ currentTarget, relatedTarget }) => {
          if (!currentTarget.contains(relatedTarget))
            currentTarget.style.marginTop = "";
        }}
      >
        {failure && (
          <>
            <p className="problem" role="alert">
              {keepsTrying(failure)}
            </p>
            <CopyDetails message={failure} />
          </>
        )}
        <MessageList
          history={history && withHeld(history, held)}
          waiting={waiting}
          outbox={outbox}
          me={accountId}
          myName={props.accountName}
          openThread={openThread}
          loading={rest.loading || (!history && !failure)}
          problem={rest.problem}
          onEarlier={() => loadEarlier(keepPlace)}
          earlierLabel="Show earlier messages"
          empty={
            props.readOnly
              ? "There is nothing to read here."
              : props.peopleUnknown
                ? undefined
                : props.addPeople
                  ? "Only you are in this channel. Nobody else can read it until you add them."
                  : "The first one can be a question, a problem or a plan."
          }
          emptyAction={props.addPeople}
          list={list}
          newFrom={newFrom}
          row={(message, follows) => {
            const link = props.linkToThread(message.threadId ?? message.id);
            return (
              <ChannelRow
                message={message}
                follows={follows}
                place={source.place}
                outbox={outbox}
                api={api}
                accountId={accountId}
                owner={props.owner}
                readOnly={props.readOnly}
                canWrite={props.canWrite}
                unsent={unsentReplies.has(message.id)}
                unread={newInThreads.has(message.id)}
                to={link.to}
                replace={link.replace}
                fromChannel={link.state?.fromChannel}
                hold={hold}
                update={update}
                change={change}
              />
            );
          }}
        />
      </div>
      {history && hidden.length > 0 && (
        <HiddenReplies replies={hidden} linkTo={props.linkToThread} />
      )}
      {history && (
        <div className="below">
          {bar}
          {props.children}
        </div>
      )}
    </>
  );
}

type RowProps = Pick<
  Props,
  "outbox" | "api" | "accountId" | "owner" | "readOnly" | "canWrite"
> &
  Pick<ReturnType<typeof useMessages<History>>, "update" | "change"> & {
    message: Message;
    follows: boolean;
    place: Place;
    unsent: boolean;
    unread: boolean;
    to: ReturnType<ThreadLink["linkTo"]>["to"];
    replace: boolean | undefined;
    fromChannel: boolean | undefined;
    hold: ReturnType<typeof useHeld>["hold"];
  };

// Only build the buttons and their callbacks again when this row changes.
const ChannelRow = memo((props: RowProps) => {
  const {
    message,
    follows,
    place,
    outbox,
    api,
    accountId,
    hold,
    update,
    change,
  } = props;
  const { channelId } = place;
  return (
    <MessageRow
      edits={{ outbox, place }}
      message={message}
      follows={follows}
      mine={message.author.id === accountId}
      owner={props.owner}
      readOnly={props.readOnly}
      thread={{
        canReply: props.canWrite,
        unsent: props.unsent,
        unread: props.unread,
        linkTo: () => ({
          to: props.to,
          replace: props.replace,
          state: { fromChannel: props.fromChannel },
        }),
      }}
      onEdit={(text, from) => api.edit(channelId, message.id, text, from)}
      onHold={hold}
      onEdited={(edited) => update((old) => editMessage(old, edited))}
      onDelete={() => api.remove(channelId, message.id)}
      onDeleted={() => update((old) => deleteMessage(old, message.id))}
      me={accountId}
      channelId={channelId}
      canReact={props.canWrite}
      onReact={(emoji, wanted) =>
        change(
          message.id,
          () => api.react(channelId, message.id, emoji, wanted),
          (old) => reactInHistory(old, message.id, emoji, accountId, wanted),
        )
      }
    />
  );
});

type HiddenProps = { replies: HiddenReply[]; linkTo: ThreadLink["linkTo"] };

/** Leads to what the person wrote in threads that they can't reach from a message. */
function HiddenReplies({ replies, linkTo }: HiddenProps) {
  return (
    <ul className="hidden-replies">
      {replies.map(({ threadId, text, unsent, edit }) => (
        <li key={threadId}>
          <Link className={unsent ? "problem" : ""} {...linkTo(threadId)}>
            {edit
              ? "You didn't finish an edit"
              : unsent
                ? "Your reply wasn't sent"
                : "You didn't finish a reply"}
          </Link>
          <span className="quiet">{text}</span>
        </li>
      ))}
    </ul>
  );
}
