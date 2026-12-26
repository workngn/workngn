import { type ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { CopyDetails } from "./CopyDetails";
import { SendButton } from "./design";
import type { Live } from "./live";
import { MessageList } from "./MessageList";
import { focusAtEnd, MessageRow } from "./MessageRow";
import {
  asDeleted,
  type Message,
  type Messages,
  type Thread,
  withHeld,
} from "./messages";
import { type Outbox, wordsOf } from "./outbox";
import { useNamedInTexts } from "./PlaceLink";
import { useThreadRuns } from "./ThreadAnswers";
import {
  addReply,
  applyThreadNews,
  deleteInThread,
  editInThread,
  isGone,
  mayStartFollowing,
  reactInThread,
} from "./threads";
import type { Unread } from "./unread";
import { type GoTo, useGoTo } from "./useGoTo";
import { useHeld } from "./useHeld";
import { type Source, useMessages } from "./useMessages";
import { useReading } from "./useReading";
import { StillView, useScrolling } from "./useScrolling";

type Props = {
  channelId: string;
  threadId: string; // the ID of its first message
  accountId: string;
  accountName: string;
  owner: boolean;
  readOnly: boolean;
  canWrite: boolean; // reply and react
  api: Messages;
  outbox: Outbox;
  live: Live;
  unread: Unread;
  /** The part that scrolls, if it isn't the whole page. */
  box?: HTMLElement;
  /** Where the button to follow the thread goes. Without it: under the first message. */
  followPlace?: HTMLElement | null;
  /** Gets the thread whenever it changes. */
  onThread?: (thread: Thread | undefined) => void;
  /** Opens the form for a ticket from this thread. An agent's answer offers it. */
  onTicket?: (() => void) | undefined;
  /** A message to show, also if it isn't loaded yet. Each new object asks once. */
  goTo?: GoTo | undefined;
  /** What to say while nobody has replied, such as who can read it. */
  empty?: string | undefined;
  /** What is below the replies, such as the box to write in. */
  children: ReactNode;
};

/** A message and its replies. It fits wherever there is a place for it. */
export function ThreadMessages(props: Props) {
  const { channelId, threadId, accountId, api, outbox, live } = props;
  const source = useMemo<Source<Thread>>(
    () => ({
      place: { channelId, threadId },
      load: (before) => api.thread(channelId, threadId, before),
      applyNews: applyThreadNews,
      needsReload: (old, news) => mayStartFollowing(old, news, accountId),
      addSent: addReply,
    }),
    [api, channelId, threadId, accountId],
  );
  const {
    history: thread,
    failure,
    waiting,
    update,
    change,
    loadEarlier,
    ...rest
  } = useMessages(source, outbox, live);

  const newest = waiting.at(-1)?.id ?? thread?.messages.at(-1)?.id;
  const unsent = waiting.filter((entry) => entry.problem).length;
  const keepPlace = useScrolling(newest, waiting.length > 0, unsent, props.box);
  const named = useNamedInTexts();
  // A question of an agent stands in the thread too, and comes with the runs, after the messages.
  const runs = useThreadRuns();
  const cards = useMemo(() => ({ named, runs }), [named, runs]);

  const { list, newFrom, bar, marks } = useReading({
    unread: props.unread,
    place: source.place,
    me: accountId,
    history: thread,
    linked: Boolean(props.goTo),
    hasGap: rest.hasGap,
    loading: rest.loading,
    problem: rest.problem,
    loadEarlier: () => loadEarlier(keepPlace),
    box: props.box,
  });

  const { onThread } = props;
  useEffect(() => onThread?.(thread), [onThread, thread]);
  const history = useRef<HTMLDivElement>(null);
  useGoTo({
    goTo: props.goTo,
    messages: thread && [thread.first, ...thread.messages],
    earlier: thread?.earlier ?? false,
    history,
    ...rest,
    loadEarlier: () => loadEarlier(keepPlace),
  });

  // The box to write in is only there once the thread is. Then it takes over the focus.
  const below = useRef<HTMLDivElement>(null);
  const failed = useRef(false);
  useEffect(() => {
    if (failed.current && !failure && document.activeElement === document.body)
      focusAtEnd(below.current?.querySelector("textarea"));
    failed.current = failure !== undefined;
  }, [failure]);

  const { held, hold } = useHeld(live, outbox, source.place);
  const row = (message: Message, follows = false) => (
    <MessageRow
      key={message.id}
      edits={{ outbox, place: source.place }}
      message={message}
      follows={follows}
      mine={message.author.id === accountId}
      owner={props.owner}
      readOnly={props.readOnly}
      onEdit={(text, from) => api.edit(channelId, message.id, text, from)}
      onHold={hold}
      onEdited={(edited) => update((old) => editInThread(old, edited))}
      onDelete={() => api.remove(channelId, message.id)}
      onDeleted={() => update((old) => deleteInThread(old, message.id))}
      me={accountId}
      channelId={channelId}
      canReact={props.canWrite}
      onTicket={props.onTicket}
      onReact={(emoji, wanted) =>
        change(
          message.id,
          () => api.react(channelId, message.id, emoji, wanted),
          (old) => reactInThread(old, message.id, emoji, accountId, wanted),
        )
      }
    />
  );
  // Nothing the person wrote disappears, even if the server won't take it any more.
  const hasDraft = () =>
    Boolean(wordsOf(outbox.draft({ channelId, threadId })));
  const written = waiting.length > 0 || hasDraft();
  // A thread that can't be loaded has no box to write in, unless there is something in it.
  const [hadDraft] = useState(hasDraft);
  const heldReplies = held.filter(({ id }) => id !== threadId);
  const gone = thread && isGone(thread) && !written && held.length === 0;
  const silent =
    thread && !thread.earlier && thread.messages.length + waiting.length === 0;
  const { followPlace } = props;
  const follow = thread && (
    <>
      <SendButton
        send={() => api.follow(channelId, threadId, !thread.following)}
        onDone={() =>
          update((old) => ({ ...old, following: !thread.following }))
        }
      >
        {thread.following ? "Stop following" : "Follow thread"}
      </SendButton>
      <span className="follow-hint w-quiet w-small">
        {thread.following
          ? "If you stop, mentions by name still reach you."
          : "Mentions by name still reach you. If you reply, you follow it."}
      </span>
    </>
  );
  return (
    <>
      <StillView content={thread} box={props.box} marks={marks} cards={cards} />
      <div className="history" ref={history}>
        {failure && (
          <p className="problem" role="alert" tabIndex={-1} ref={keepFocus}>
            {failure}
            <CopyDetails message={failure} />
          </p>
        )}
        {/* Once the last reply goes, the server no longer has the thread. */}
        {failure === "This message doesn't exist, or it was deleted." &&
          held.length > 0 && (
            <ol className="messages">
              {held.map((message) => row(asDeleted(message)))}
            </ol>
          )}
        {gone && (
          <p tabIndex={-1} ref={keepFocus}>
            This message was deleted.
          </p>
        )}
        {thread && !gone && (
          <>
            <ol className="messages">{row(thread.first)}</ol>
            {followPlace ? createPortal(follow, followPlace) : follow}
          </>
        )}
        {silent && !gone && props.empty && (
          <p className="quiet">{props.empty}</p>
        )}
        {!gone && (
          <MessageList
            history={thread && withHeld(thread, heldReplies)}
            waiting={waiting}
            outbox={outbox}
            me={accountId}
            myName={props.accountName}
            inThread
            loading={rest.loading || (!thread && !failure)}
            problem={rest.problem}
            onEarlier={() => loadEarlier(keepPlace)}
            earlierLabel="Show earlier replies"
            after={thread?.first}
            list={list}
            newFrom={newFrom}
            row={row}
          />
        )}
      </div>
      {!gone && (!failure || hadDraft) && (
        <div className="below" ref={below}>
          {bar}
          {props.children}
        </div>
      )}
    </>
  );
}

/** Takes over the focus if the box to write in had it, and is gone now. */
function keepFocus(text: HTMLElement | null) {
  if (document.activeElement === document.body) text?.focus();
}
