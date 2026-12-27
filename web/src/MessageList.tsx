import { Fragment, type ReactNode, type RefObject } from "react";
import { Discard } from "./Discard";
import { Button, EmptyState, NewLine, Note, Scene } from "./design";
import { FilesOf } from "./FilesOf";
import { FormattedText } from "./FormattedText";
import { focusOn, followSent, onFocusLost } from "./focus";
import { firstOfGroups } from "./groups";
import { messageStart } from "./inbox";
import { JustArrived } from "./JustArrived";
import { LargePicture } from "./LargePicture";
import { localFormat } from "./localTime";
import { Byline, focusAtEnd, HiddenName, rowClass } from "./MessageRow";
import type { History, Message } from "./messages";
import { Loading } from "./NotLoaded";
import { messagePlace, type Outbox, type Outgoing } from "./outbox";
import { unreachable } from "./replies";
import { useLocalDay } from "./useCalendar";

type Props = {
  history: History | undefined;
  waiting: Outgoing[]; // still on their way
  outbox: Outbox;
  /** The person who looks at it, for what they are still sending. */
  me: string;
  myName: string;
  /** The thread beside the list. */
  openThread?: string | undefined;
  inThread?: boolean;
  loading: boolean; // whether the first or an earlier page is on its way
  problem: string; // why they didn't come
  onEarlier: () => void;
  earlierLabel: string;
  /** What to say if there is nothing yet, such as how to start. */
  empty?: ReactNode;
  /** What to do then. */
  emptyAction?: ReactNode;
  /** What comes before the list. Its day isn't repeated above the first message. */
  after?: Message;
  /** The number of the first new message. A line above it says so. */
  newFrom?: number | undefined;
  list?: RefObject<HTMLOListElement | null>;
  /** "follows" says that it stands below another one of the same person, without the name. */
  row: (message: Message, follows: boolean) => ReactNode;
};

const dayOf = (message: Message) =>
  localFormat("full").format(new Date(message.sentAt));

/** The channel and its thread can each have a box open. */
export function backToWriter(button: HTMLButtonElement | null) {
  if (!button) return;
  const area = button.closest(".history, .below")?.parentElement;
  return onFocusLost(button, () => {
    focusAtEnd(
      area?.querySelector<HTMLTextAreaElement>(
        ":scope > .below .write textarea",
      ),
    );
  });
}

/** Messages under the days they were sent, with the ones that are still being sent at the end. */
export function MessageList(props: Props) {
  useLocalDay();
  const { history, waiting, outbox, loading, problem } = props;
  const nothing =
    history && !history.earlier && history.messages.length + waiting.length < 1;
  const line = lineBefore(history, props.newFrom, props.me);
  // What is still being sent stands where it will be once it's sent.
  const now = new Date().toISOString();
  const author = { id: props.me, name: props.myName };
  const groups = firstOfGroups(
    [
      ...(history?.messages ?? []),
      ...waiting.map(({ id }) => ({ id, author, sentAt: now })),
    ],
    line,
    props.inThread,
  );
  const follows = (id: string) => groups.get(id)?.id !== id;
  const savedOf = ({ files = [] }: Outgoing) =>
    files.flatMap(({ saved }) => saved ?? []);
  let day = props.after ? dayOf(props.after) : "";
  return (
    <LargePicture
      groups={[
        ...(history?.messages ?? []).map(({ files = [] }) => files),
        ...waiting.map(savedOf),
      ]}
    >
      {history?.earlier && (
        <Button
          aria-disabled={loading}
          onClick={props.onEarlier}
          ref={(button) =>
            onFocusLost(button, () => {
              focusOn(
                props.list?.current?.querySelector<HTMLElement>(
                  ":scope > .message",
                ),
              );
            })
          }
        >
          {props.earlierLabel}
        </Button>
      )}
      {/* Not for earlier ones: the messages on the page would jump down and back. */}
      {loading && !history && <Loading />}
      {problem && <Note kind="problem">{problem}</Note>}
      {nothing && props.empty && (
        <EmptyState
          title="No messages yet"
          picture={<Scene name="two-chairs" size="small" />}
          action={props.emptyAction}
        >
          {props.empty}
        </EmptyState>
      )}
      <ol className="messages" ref={props.list}>
        {history?.messages.map((message) => {
          const today = dayOf(message);
          const first = today !== day;
          day = today;
          return (
            <Fragment key={message.id}>
              {first && <li className="day">{today}</li>}
              {message.id === line && (
                // biome-ignore lint/a11y/noNoninteractiveTabindex: let readers start at the line with Tab
                <li className="new-line" tabIndex={0} ref={followLine}>
                  <NewLine />
                </li>
              )}
              {props.row(message, follows(message.id))}
            </Fragment>
          );
        })}
        {waiting.map((entry) => (
          <li
            key={entry.id}
            className={rowClass(follows(entry.id) && !entry.problem)}
            data-message-id={entry.id}
            ref={followSent}
          >
            {follows(entry.id) && !entry.problem ? (
              <HiddenName name={props.myName} />
            ) : (
              <Byline name={props.myName} />
            )}
            <div className="quiet">
              {entry.text && (
                <FormattedText
                  text={entry.text}
                  me={props.me}
                  mentions={entry.mentions}
                />
              )}
              <FilesOf files={savedOf(entry)} />
            </div>
            {entry.problem ? (
              <div className="unsent">
                <Note kind="problem">
                  {entry.problem === unreachable
                    ? `No reply from the server. Your message may have been sent. Try again in this ${messagePlace()}. Workngn won't post it twice.`
                    : entry.waits
                      ? entry.problem
                      : `Not sent. ${entry.problem} It's only in this ${messagePlace()}.`}
                </Note>
                <Button
                  ref={backToWriter}
                  aria-label={`Try again: ${messageStart(entry)}`}
                  onClick={() => outbox.retry(entry.id)}
                >
                  Try again
                </Button>
                <Discard
                  label="Discard"
                  about={messageStart(entry)}
                  question="Discard this unsent message and its files?"
                  keep="Keep message"
                  confirm="Discard message"
                  buttonRef={backToWriter}
                  onDiscard={() => outbox.remove(entry.id)}
                />
              </div>
            ) : (
              <p className="quiet">Sending…</p>
            )}
          </li>
        ))}
      </ol>
      <JustArrived
        history={history}
        me={props.me}
        openThread={props.openThread}
      />
    </LargePicture>
  );
}

/** When the line moves, stay with the message we were about to read. */
function followLine(line: HTMLLIElement | null) {
  const next = line?.nextElementSibling;
  const list = line?.parentElement;
  return onFocusLost(line, () => {
    focusOn(next instanceof HTMLElement && next.isConnected ? next : list);
  });
}

/** The message that the line is above. It may be a later one, if the first new one was deleted. */
function lineBefore(
  history: History | undefined,
  newFrom: number | undefined,
  me: string,
) {
  if (!history || newFrom === undefined) return undefined;
  const { messages, earlier } = history;
  if (earlier && messages[0] && messages[0].number > newFrom) return undefined;
  return messages.find(
    ({ number, deleted, author, answer }) =>
      number >= newFrom &&
      !deleted &&
      (author.id !== me || answer !== undefined),
  )?.id;
}
