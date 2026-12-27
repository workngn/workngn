import {
  type FormEvent,
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
  useContext,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import { Link, type LinkProps, useParams } from "react-router";
import { AgentByline, AnswerBasis } from "./AgentAnswer";
import { howFar } from "./askingAgents";
import { HelpBeside } from "./CopyDetails";
import { BlockedLink, useCopyButton } from "./CopyLink";
import { deleteMessage } from "./confirmationWords";
import {
  AgentSign,
  AgentWord,
  Button,
  Buttons,
  fieldFeedback,
  Icon,
  Label,
  Note,
  PersonSign,
  Question,
  SendButton,
} from "./design";
import { insideApp } from "./desktopApp";
import { checkMessage } from "./excess";
import { FilesOf } from "./FilesOf";
import { FormattedText } from "./FormattedText";
import { focusOn, followMessage, messageNeighbor, onFocusLost } from "./focus";
import { KeptEdit } from "./KeptText";
import { addressFor, messagePath } from "./links";
import { localFormat } from "./localTime";
import { Meanwhile } from "./Meanwhile";
import { MessageActions } from "./MessageActions";
import { EmojiPicker, Reactions, useReacting } from "./MessageReactions";
import { type Message, type MessageResult, speakerOf } from "./messages";
import { toBox, toStored } from "./naming";
import { type Edit, editKey, type Outbox, type Place } from "./outbox";
import { LinksContext } from "./PlaceLink";
import { nameInList } from "./people";
import { withWishes } from "./reactions";
import { placeOfRun } from "./runWords";
import { SafetyNet } from "./SafetyNet";
import { sentWhen } from "./sentWhen";
import { hint } from "./shortcuts";
import { showHidden } from "./showHidden";
import {
  AddAsComment,
  type AnswerTarget,
  CommentQuestion,
  QuestionInThread,
  SendQuestion,
  SendToAgent,
  UseAsAnswer,
  UseQuestion,
} from "./ThreadAnswers";
import { TicketText } from "./TicketText";
import { replySummary } from "./threads";
import { sameText } from "./tickets";
import { useLocalDay } from "./useCalendar";
import { useMore } from "./useMore";
import { useNaming } from "./useNaming";
import { showAboveBox } from "./useScrolling";
import { useSubmit } from "./useSubmit";

/** How a message in a channel leads to its thread. */
export type ThreadLink = {
  canReply: boolean;
  unsent: boolean; // whether a reply of this person couldn't be sent
  unread?: boolean; // whether it has replies that are new for this person
  linkTo: (threadId: string) => Pick<LinkProps, "to" | "replace" | "state">;
};

type Props = {
  edits?: { outbox: Outbox; place: Place };
  message: Message;
  mine: boolean;
  owner: boolean;
  readOnly: boolean;
  me: string; // the ID of the person who looks at it
  channelId: string;
  canReact: boolean;
  thread?: ThreadLink; // not inside a thread
  /** Whether it stands below another one of the same person, without the name. */
  follows?: boolean;
  /** "from" is the text that the new one started from. */
  onEdit: (text: string, from: string) => Promise<MessageResult>;
  /** Asks to keep this row while the person changes the message, also if it's deleted meanwhile. */
  onHold: (message: Message, on: boolean) => void;
  onEdited: (message: Message) => void;
  onDelete: () => Promise<{ ok: true } | { ok: false; message: string }>;
  onDeleted: () => void;
  /** Opens the form for a ticket from this thread, if there can be one. */
  onTicket?: (() => void) | undefined;
  onReact: (
    emoji: string,
    wanted: boolean,
  ) => Promise<{ ok: true } | { ok: false; message: string }>;
};

const words = new Intl.ListFormat("en");

/** Leave Enter to the keyboard when it picks a word or adds a line. */
export function sendOnEnter(event: KeyboardEvent<HTMLTextAreaElement>) {
  if (event.key !== "Enter" || event.shiftKey) return;
  if (event.nativeEvent.isComposing || event.keyCode === 229) return;
  if (
    globalThis.matchMedia?.("(pointer: coarse) and (any-hover: none)").matches
  )
    return;
  event.preventDefault();
  event.currentTarget.form?.requestSubmit();
}

export function MessageRow(props: Props) {
  useLocalDay();
  const { message, mine, me, thread, edits } = props;
  const canEdit = !props.readOnly && !message.notice && mine;
  const kept = canEdit
    ? edits?.outbox.edit(edits.place, message.id)
    : undefined;
  const [chosen, setDoing] = useState<
    | "editing"
    | "deleting"
    | "reacting"
    | AnswerTarget
    | "expired"
    | "sending"
    | "commenting"
    | "linking"
    | undefined
  >(kept ? "editing" : undefined);
  // What they wrote stays, also if the message is deleted meanwhile.
  const doing =
    chosen === "expired" || (message.deleted && chosen !== "editing")
      ? undefined
      : chosen;
  const { onHold } = props;
  const row = useRef<HTMLLIElement>(null);
  const latest = useRef(message);
  useEffect(() => {
    latest.current = message;
  }, [message]);
  useEffect(() => {
    if (doing !== "editing") return;
    const held = latest.current;
    onHold(held, true);
    return () => onHold(held, false);
  }, [doing, onHold]);
  // The buttons of a form or a question would open behind the box to write in.
  useEffect(() => {
    if (doing && doing !== "reacting" && row.current) showAboveBox(row.current);
  }, [doing]);
  const stop = () => setDoing(undefined);
  const starts = useRef(0);
  function start(next?: typeof chosen) {
    starts.current++;
    forget();
    if (next !== "reacting") more.close();
    setDoing(next);
  }
  const sentAt = new Date(message.sentAt);
  const { unreached = [] } = message; // only right after sending
  const { answer, run, byAgent } = message;
  const speaker = speakerOf(message).name;
  const progress = message.asked && !message.deleted && howFar(message.asked);
  const notice = message.notice && !answer;
  // Who is behind what an agent wrote in a run.
  const behind = byAgent && (run?.starterId === me || run?.ownerId === me);
  // An answer also belongs to the agent's owner, whose files it can quote.
  const canDelete =
    !props.readOnly &&
    !notice &&
    (mine || behind || props.owner || answer?.ownerId === me);

  // What the product wrote, such as "Bo joined", needs neither an answer nor an emoji. What there
  // is already stays, and works as before.
  const canReply = thread?.canReply && !message.threadId && !notice;
  const offersReact = props.canReact && !notice;

  const more = useMore();
  const link = thread?.linkTo(message.id);
  const replyLink = link && { ...link, state: { ...link.state, reply: true } };
  const reactButton = useRef<HTMLButtonElement>(null);
  const editButton = useRef<HTMLButtonElement>(null);
  const deleteButton = useRef<HTMLButtonElement>(null);
  const copyButton = useRef<HTMLButtonElement>(null);
  const base = useContext(LinksContext)?.base;
  const address =
    base && !notice && addressFor(base, messagePath(props.channelId, message));
  const copying = useCopyButton(address || "", () => start("linking"));
  /** Where a finger is used, the buttons are behind the button for more. */
  function backTo(button: RefObject<HTMLButtonElement | null>) {
    const { current } = more.button;
    const visible = current?.getClientRects().length ? current : button.current;
    visible?.focus({ preventScroll: true });
  }
  const toReactButton = () => backTo(reactButton);

  useLayoutEffect(() => {
    if (row.current) return followMessage(row.current);
  }, []);
  /** Closes the form or the question. The keyboard goes on where it opened it. */
  function close(button: RefObject<HTMLButtonElement | null>, change = stop) {
    const inside = row.current?.contains(document.activeElement);
    flushSync(change);
    if (inside) backTo(button);
  }
  /** What the keyboard goes on with, if this message goes away. */
  const neighbor = useRef<HTMLElement>(undefined);
  function findNeighbor() {
    neighbor.current = row.current ? messageNeighbor(row.current) : undefined;
  }
  function finishDeletedEdit() {
    findNeighbor();
    focusOn(neighbor.current);
    stop();
  }
  function remove() {
    findNeighbor();
    return props.onDelete();
  }
  function removed() {
    const own = row.current; // the news can have come before the answer
    flushSync(props.onDeleted);
    const { activeElement } = document;
    if (activeElement && activeElement !== document.body) return; // they went on elsewhere
    focusOn(neighbor.current?.isConnected ? neighbor.current : own);
  }
  const { react, wishes, problem, forget } = useReacting(props.onReact);
  const { reactions = [] } = withWishes(message, wishes, me);
  async function pick(emoji: string) {
    const before = starts.current;
    const worked = await react(emoji, true);
    // Meanwhile the person can have opened it again, for another emoji.
    if (worked && starts.current === before) closePicker();
  }
  /** The answer can be slow. If the person does something else by then, it leaves that alone. */
  function closePicker() {
    const row = reactButton.current?.closest(".message");
    if (
      row?.querySelector(".reaction-picker")?.contains(document.activeElement)
    )
      toReactButton();
    more.close();
    setDoing((now) => (now === "reacting" ? undefined : now));
  }
  // Whoever changes a message sees the whole of it.
  const follows = props.follows && doing !== "editing";
  const time = (
    <time
      className="quiet"
      dateTime={message.sentAt}
      title={localFormat("message").format(sentAt)}
    >
      {sentWhen(sentAt)}
    </time>
  );
  const hasActions =
    (!doing || doing === "reacting") &&
    !message.deleted &&
    (canDelete || canReply || offersReact || address);
  const showsActions = more.open || doing === "reacting";
  return (
    <li
      className={rowClass(follows)}
      id={thread && rowId(message.id)}
      data-message-id={message.id}
      ref={row}
    >
      {follows ? (
        <>
          <time
            className="w-message-time"
            dateTime={message.sentAt}
            title={localFormat("message").format(sentAt)}
          >
            {shortTime(sentAt)}
          </time>
          <HiddenName name={speaker} />
        </>
      ) : notice ? (
        // In a channel, "Ana created APP-12" leads to the ticket. In its thread, the ticket is there.
        <SafetyNet name="a notice" size="line" place={message.text}>
          <Notice
            text={thread ? <TicketText text={message.text} /> : message.text}
            run={message.run}
          >
            {time}
          </Notice>
        </SafetyNet>
      ) : answer ? (
        <AgentByline name={speaker}>{time}</AgentByline>
      ) : (
        <Byline name={speaker} run={byAgent && run} agent={byAgent}>
          {time}
          {message.editedAt && <span className="quiet"> (edited)</span>}
        </Byline>
      )}
      {notice ? null : message.deleted && doing !== "editing" ? (
        <p className="quiet">Message deleted</p>
      ) : doing === "editing" ? (
        <EditForm
          edits={edits}
          kept={kept}
          message={message}
          channelId={props.channelId}
          send={props.onEdit}
          onDone={(edited) =>
            close(editButton, () => {
              props.onEdited(edited);
              stop();
            })
          }
          onCancel={() => close(editButton)}
          onDiscard={finishDeletedEdit}
          onNothingLeft={() => {
            if (row.current?.contains(document.activeElement))
              finishDeletedEdit();
            else stop();
          }}
        />
      ) : byAgent ? (
        // We don't trust what an agent writes, so nothing in it can be clicked.
        <p className="text">{showHidden(message.text)}</p>
      ) : (
        message.text && (
          // One message that can't be drawn must not close the channel for everyone.
          <SafetyNet name="a message" size="line" place={message.text}>
            <FormattedText
              text={message.text}
              mentions={message.mentions}
              me={me}
              tickets={!answer}
              plainLinks={answer !== undefined}
            />
          </SafetyNet>
        )
      )}
      {follows && message.editedAt && (
        <span className="w-message-edited">(edited)</span>
      )}
      {message.files && <FilesOf files={message.files} />}
      {answer && <AnswerBasis answer={answer} onTicket={props.onTicket} />}
      {progress && <p className="quiet answer-basis">{progress}</p>}
      {mine && unreached.length > 0 && (
        <p className="quiet">
          {words.format(unreached.map(({ name }) => nameInList(name)))} can't
          see this, so they weren't told.
        </p>
      )}
      <QuestionInThread message={message} />
      {chosen === "expired" && !message.deleted && (
        <p role="status">That question is no longer open.</p>
      )}
      {typeof doing === "object" && (
        <UseQuestion
          message={message}
          target={doing}
          onClose={stop}
          onExpired={() => setDoing("expired")}
        />
      )}
      {doing === "sending" && <SendQuestion message={message} onClose={stop} />}
      {doing === "commenting" && (
        <CommentQuestion message={message} onClose={stop} />
      )}
      {doing === "linking" && address && (
        <BlockedLink
          label="Link to this message"
          link={address}
          onClose={() => close(copyButton)}
        />
      )}
      {doing === "deleting" && (
        <Question
          text={deleteMessage}
          keep="Keep message"
          onKeep={() => close(deleteButton)}
        >
          <SendButton kind="danger" send={remove} onDone={removed}>
            Delete message
          </SendButton>
        </Question>
      )}
      {reactions.length > 0 && (
        <Reactions
          reactions={reactions}
          me={me}
          canReact={props.canReact}
          onChoose={react}
          onFocusLost={() => {
            if (reactButton.current) toReactButton();
            else focusOn(row.current);
          }}
        />
      )}
      {doing === "reacting" && props.canReact && (
        <EmojiPicker
          problem={problem}
          onChoose={pick}
          onClose={() => {
            forget();
            closePicker();
          }}
        />
      )}
      {problem && doing !== "reacting" && (
        <p className="w-field-problem reaction-problem" role="alert">
          {problem}
          <HelpBeside message={problem} />
        </p>
      )}
      {thread && <ThreadLinks message={message} thread={thread} />}
      {hasActions && (
        <button
          type="button"
          className="w-message-more"
          ref={more.button}
          aria-expanded={showsActions}
          onClick={() => {
            if (doing) start();
            if (!doing || more.open) more.toggle();
          }}
        >
          <Icon name="more" />
          <span className="w-hidden-text">More for {speaker}'s message</span>
        </button>
      )}
      {hasActions && (
        <MessageActions
          label={`${speaker}'s message`}
          open={showsActions}
          ref={more.actions}
        >
          {canReply && replyLink && (
            <Link {...replyLink} onClick={more.close}>
              Reply
            </Link>
          )}
          {offersReact && (
            <button
              type="button"
              ref={reactButton}
              aria-expanded={doing === "reacting"}
              onClick={() => start(doing ? undefined : "reacting")}
            >
              React
            </button>
          )}
          <UseAsAnswer message={message} onOpen={start} />
          <SendToAgent message={message} onOpen={() => start("sending")} />
          <AddAsComment message={message} onOpen={() => start("commenting")} />
          {address && (
            <button type="button" ref={copyButton} onClick={copying.press}>
              {copying.word}
            </button>
          )}
          {canEdit && (
            <button
              type="button"
              ref={editButton}
              onClick={() => start("editing")}
            >
              Edit
            </button>
          )}
          {canDelete && (
            <button
              type="button"
              ref={deleteButton}
              onClick={() => start("deleting")}
            >
              Delete
            </button>
          )}
        </MessageActions>
      )}
      {copying.status}
    </li>
  );
}

export const rowClass = (follows: boolean | undefined) =>
  `message w-message-row${follows ? " w-message-row-follows" : ""}`;

/** The hour and the minute, without "PM", because there is little room in front of a message. */
const shortTime = (time: Date) =>
  localFormat("time")
    .formatToParts(time)
    .filter(({ type }) => type === "hour" || type === "minute")
    .map(({ value }) => value)
    .join(":");

/** For screen readers, where the name stands only above an earlier message. */
export const HiddenName = (props: { name: string }) => (
  <span className="w-hidden-text">{nameInList(props.name)} </span>
);

/** Who wrote a message, above its text, with their sign in front. A notice comes from nobody. */
export function Byline(props: {
  name: string;
  agent?: boolean;
  run?: Message["run"] | false; // in which the agent wrote it
  children?: ReactNode;
}) {
  const { name, agent, run, children } = props;
  return (
    <>
      {agent ? <AgentSign name={name} /> : <PersonSign name={name} />}
      <p className="byline">
        <strong>{name}</strong> {agent && <AgentWord />} {children}
        {run && (
          <>
            {" "}
            <RunLink run={run} />
          </>
        )}
      </p>
    </>
  );
}

function RunLink({ run }: { run: NonNullable<Message["run"]> }) {
  const { workspaceId } = useParams();
  return (
    <Link to={`/w/${workspaceId}/${placeOfRun(run)}`}>
      See run {run.number}
    </Link>
  );
}

/**
 * A line that the product wrote, such as "Ana added Bo". What people write always has their name
 * above it, so nobody can type something that looks like this. A name in it isn't formatting.
 */
function Notice(props: {
  text: ReactNode;
  run: Message["run"];
  children: ReactNode;
}) {
  const { text, run, children } = props;
  return (
    <p className="from-product quiet">
      {run ? <AgentSign name={run.agent.name} small /> : <Icon name="about" />}
      <span className="w-hidden-text">From Workngn: </span>
      <span>
        {text}
        {run && (
          <>
            {" "}
            <AgentWord /> <RunLink run={run} />
          </>
        )}
      </span>{" "}
      {children}
    </p>
  );
}

/** The page finds a channel's message by this, to return to it from a thread. */
export const rowId = (messageId: string) => `message-${messageId}`;

type LinksProps = { message: Message; thread: ThreadLink };

function ThreadLinks({ message, thread }: LinksProps) {
  const link = thread.linkTo(message.threadId ?? message.id);
  const summary = message.threadId
    ? "Replied in a thread"
    : // Lines by the product are no replies, but news among them still needs a way there.
      replySummary(message) || (thread.unread ? "Open thread" : "");
  if (!summary && !thread.unsent) return null;
  return (
    <p className="thread-links">
      {summary && <Link {...link}>{summary}</Link>}
      {thread.unread && !message.threadId && (
        <Label kind="active" icon="new">
          New
        </Label>
      )}
      {thread.unsent && (
        <Link className="problem" {...link}>
          Your reply wasn't sent
        </Link>
      )}
    </p>
  );
}

type EditProps = {
  edits: Props["edits"];
  kept: Edit | undefined;
  message: Message;
  channelId: string;
  send: (text: string, from: string) => Promise<MessageResult>;
  onDone: (message: Message) => void;
  onCancel: () => void;
  /** The message was deleted, and the person gives up what they wrote. */
  onDiscard: () => void;
  /** The message was deleted before the person changed anything. */
  onNothingLeft: () => void;
};

function EditForm(props: EditProps) {
  const [start, setStart] = useState({
    round: 0,
    message: props.kept?.original ?? props.message,
    focus: !props.kept,
  });
  return (
    <EditBox
      key={start.round}
      {...props}
      kept={start.round === 0 ? props.kept : undefined}
      start={start.message}
      focus={start.focus}
      onRestart={(focus) =>
        setStart(({ round }) => ({
          round: round + 1,
          message: props.message,
          focus,
        }))
      }
    />
  );
}

type BoxProps = EditProps & {
  start: Message; // as it was when the person began
  focus: boolean;
  /** Begins again with the message as it is now. */
  onRestart: (focus: boolean) => void;
};

function EditBox({ message, channelId, start: began, ...props }: BoxProps) {
  const { onDone, onCancel, onRestart, onNothingLeft } = props;
  const [start] = useState(() => toBox(began.text, began.mentions));
  const { edits, kept } = props;
  const [initial] = useState(kept ?? start);
  const [seen, setSeen] = useState(kept?.seen ?? began.text); // what they know that they replace
  const [sent, setSent] = useState<string>();
  const form = useRef<HTMLFormElement>(null);
  const box = useRef<HTMLTextAreaElement>(null);
  const asked = useRef(false); // whether to tell everyone
  const naming = useNaming({
    field: box,
    channelId,
    start: initial,
    known: start.names,
  });
  function clear(edit = edits?.outbox.edit(edits.place, message.id)) {
    if (edit) edits?.outbox.clearEdits((one) => one === edit);
  }
  function hasChanges() {
    const { text, names } = naming.written();
    return text !== start.text || toStored(text, names) !== began.text;
  }
  function remember(from: string) {
    if (!edits) return;
    if (!hasChanges()) return clear();
    const { id, number, author, text, mentions, sentAt, threadId } = began;
    edits.outbox.keepEdit({
      place: edits.place,
      original: { id, number, author, text, mentions, sentAt, threadId },
      seen: from,
      ...naming.written(),
    });
  }
  const [discarding, setDiscarding] = useState(false);
  function cancel() {
    if (hasChanges()) return setDiscarding(true);
    discard();
  }
  function discard() {
    clear();
    onCancel();
  }
  // A save can work although its answer got lost. Then the new text is their own.
  const own = sent !== undefined && sameText(sent, message.text);
  const from = own ? message.text : seen;
  const { busy, problem, submit, forget } = useSubmit(
    async () => {
      const { text, names } = naming.toSend();
      const { text: stored, tooLong } = checkMessage(toStored(text, names));
      if (tooLong) return { ok: false as const, message: tooLong };
      setSent(stored);
      const saving = edits?.outbox.edit(edits.place, message.id);
      const result = await props.send(stored, from);
      // The form may have closed, or they may have written more since.
      if (result.ok && saving) clear(saving);
      return result;
    },
    (result) => onDone(result.message),
  );
  const changed = hasChanges();
  const gone = message.deleted === true;
  function backToEdit(button: HTMLButtonElement | null) {
    return onFocusLost(button, () => box.current?.focus());
  }
  const conflict = !busy && !gone && from !== message.text;
  const problemId = useId();
  const visibleProblem = !gone && !conflict && problem;
  function save(event: FormEvent<HTMLFormElement>) {
    if (gone || conflict) return event.preventDefault();
    const again = () => form.current?.requestSubmit();
    if (!asked.current && naming.mustWait(again, again))
      return event.preventDefault();
    if (!asked.current && naming.mustAsk()) return event.preventDefault();
    asked.current = false;
    submit(event);
  }
  const { focus } = props;
  useEffect(() => {
    if (focus) focusAtEnd(box.current);
  }, [focus]);
  // Without a change of their own, there is nothing to choose.
  const follows = !changed && !busy;
  useEffect(() => {
    if (!changed && gone) onNothingLeft();
    else if (follows && conflict)
      onRestart(form.current?.contains(document.activeElement) ?? false);
  }, [changed, follows, gone, conflict, onNothingLeft, onRestart]);
  return (
    <form className="edit" ref={form} onSubmit={save}>
      {conflict && changed && (
        <Meanwhile
          says={`You changed this message ${globalThis.window && insideApp() ? "elsewhere" : "in another tab"} while you were writing.`}
          onMine={() => {
            remember(message.text);
            setSeen(message.text);
            forget();
            focusAtEnd(box.current); // the buttons are gone
          }}
          onTheirs={() => {
            clear();
            onRestart(true);
          }}
        >
          <FormattedText text={message.text} mentions={message.mentions} />
        </Meanwhile>
      )}
      <div className="w-people-place">
        {naming.list}
        <textarea
          {...naming.fieldProps}
          ref={box}
          className="w-field-input"
          name="text"
          aria-label="Edit message"
          data-edit={edits && editKey(edits.place, message.id)}
          {...fieldFeedback(
            naming.describedBy,
            visibleProblem ? problemId : undefined,
          )}
          defaultValue={initial.text}
          rows={2}
          enterKeyHint="enter"
          onChange={() => {
            setDiscarding(false);
            naming.changed();
            remember(from);
            forget();
          }}
          onKeyDown={(event) => {
            if (naming.onKeyDown(event)) return;
            if (event.key === "Escape") {
              if (event.nativeEvent.isComposing || event.keyCode === 229)
                return;
              event.preventDefault(); // so that it doesn't close a thread too
              if (!gone) cancel();
            } else if (!gone) sendOnEnter(event);
          }}
        />
      </div>
      {gone ? (
        <KeptEdit
          original={start.text}
          changed={changed}
          text={naming.text}
          onDiscard={() => {
            clear();
            props.onDiscard();
          }}
        />
      ) : (
        <>
          {naming.line}
          {naming.question(() => {
            asked.current = true;
            form.current?.requestSubmit();
          })}
          {visibleProblem && (
            <Note id={problemId} kind="problem">
              {problem}
            </Note>
          )}
          <Buttons>
            <Button
              ref={backToEdit}
              type="submit"
              {...hint("send", "Save changes")}
              aria-disabled={busy || conflict}
            >
              Save changes
            </Button>
            {discarding ? (
              <Question
                text="Discard your changes to this message?"
                keep="Keep editing"
                onKeep={() => {
                  setDiscarding(false);
                  box.current?.focus();
                }}
              >
                <Button kind="danger" onClick={discard}>
                  Discard changes
                </Button>
              </Question>
            ) : (
              <Button ref={backToEdit} onClick={cancel}>
                Cancel
              </Button>
            )}
          </Buttons>
        </>
      )}
    </form>
  );
}

/** Puts the cursor after the text that is there already. */
export function focusAtEnd(box: HTMLTextAreaElement | null | undefined) {
  box?.focus();
  box?.setSelectionRange(box.value.length, box.value.length);
}
