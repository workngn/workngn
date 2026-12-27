import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useState,
} from "react";
import { Link } from "react-router";
import { canTalk, moved, newestOf } from "./accept";
import { type Agent, usableAgents } from "./agents";
import { checkAfter, needsYes } from "./asking";
import { Card, Question, SendButton } from "./design";
import { focusOn, onFocusLost } from "./focus";
import type { Live } from "./live";
import { type Message, newId, type Thread } from "./messages";
import { toBox } from "./naming";
import { answeredWords, isAbout, openQuestion } from "./questions";
import { Exact, QuestionText } from "./RunQuestion";
import { placeOfComments } from "./runWords";
import { showHidden } from "./showHidden";
import type { Run, RunList, Status, Tickets } from "./tickets";
import { useAnswer } from "./useAnswer";
import "./questions.css";

/** What the thread of a ticket knows about the ticket's runs. */
type Context = {
  runs: Run[];
  agents: Agent[];
  accountId: string;
  api: Tickets;
  address: string; // of the ticket's page
  status: Status;
  /** Loads the runs again. */
  onChange: () => void;
};
export const ThreadAnswersContext = createContext<Context | undefined>(
  undefined,
);

/**
 * The runs, where people only read what an agent asks, such as in the channel. They answer on the
 * ticket's page, so none of the actions below come with it.
 */
export const ThreadRunsContext = createContext<Run[] | undefined>(undefined);

/** The runs of the ticket whose thread this is, wherever it's open. */
export function useThreadRuns() {
  const only = useContext(ThreadRunsContext);
  return useContext(ThreadAnswersContext)?.runs ?? only;
}

/** The server writes the line: "Claude has a question on APP-12". Until 26 December 2026 it was "needs you on". */
const asks = / (has a question|needs you) on /;

const isAsking = ({ notice, text }: Message) =>
  notice === true && asks.test(text);

const noRuns: RunList = { ok: true, runs: [] };
const isProblem = (result: RunList) => !result.ok;

/** The runs for a thread outside the ticket's page. It only asks for them once an agent asked something. */
export function useRunsOfThread(
  api: Pick<Tickets, "runs">,
  live: Live,
  thread: Thread | undefined,
  ticketId: string | undefined,
): Run[] | undefined {
  const wanted = thread?.messages.some(isAsking) ? ticketId : undefined;
  const ask = useCallback(
    async () => (wanted ? api.runs(wanted) : noRuns),
    [api, wanted],
  );
  const [result, , reload] = useAnswer<RunList>(ask, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["tickets", "channels", "reload"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  return wanted && result?.ok ? result.runs : undefined;
}

/** Below that line: what the agent asked, and who answered. Else nothing. */
export function QuestionInThread({ message }: { message: Message }) {
  const runs = useThreadRuns();
  if (!isAsking(message)) return null;
  const run = runs?.find((one) => one.number === message.run?.number);
  if (!run?.question) return null;
  // Only the last question comes with the run. Never repeat it under an older notice.
  if (!isAbout(message, run))
    return <p className="run-question-hint">This question is closed.</p>;
  const { question } = run;
  return (
    <div className="run-question-in-thread">
      <Card soft>
        {needsYes(question) ? (
          <Exact text={question.text} />
        ) : (
          <QuestionText question={question} />
        )}
        {question.answer && (
          <p className="run-question-hint">
            {answeredWords(question)}
            {question.answer.text && ` “${showHidden(question.answer.text)}”`}
          </p>
        )}
      </Card>
    </div>
  );
}

/** The run that a reply can answer, if this person may do that. Commands and actions never listen to a reply. */
function useWaitingRun(message: Message) {
  const context = useContext(ThreadAnswersContext);
  if (!context || !message.threadId || message.notice || message.deleted)
    return undefined;
  if (!message.text) return undefined; // only files
  const run = context.runs.find((one) => {
    const question = openQuestion(one);
    return question && !needsYes(question);
  });
  const mine = usableAgents(context.agents, context.accountId);
  return run && mine.some((one) => one.id === run.agent.id)
    ? { ...context, run }
    : undefined;
}

export type AnswerTarget = { runId: string; number: number };

/** In the actions of a reply. */
export function UseAsAnswer(props: {
  message: Message;
  onOpen: (target: AnswerTarget) => void;
}) {
  const run = useWaitingRun(props.message)?.run;
  if (!run?.question) return null;
  const target = { runId: run.id, number: run.question.number };
  return (
    <button type="button" onClick={() => props.onOpen(target)}>
      Use as answer
    </button>
  );
}

/** The run whose agent can get this message now, if this person may send it. The server checks it too. */
function useOpenRun(message: Message) {
  const context = useContext(ThreadAnswersContext);
  if (!context || message.notice || message.deleted || !message.text)
    return undefined;
  const run = context.runs.find(
    (one) => ["working", "paused"].includes(one.state) && !one.stopping,
  );
  const mine = usableAgents(context.agents, context.accountId);
  const has = run?.messages?.some(
    (one) => one.messageId === message.id && one.gone !== "changed",
  );
  return run && !has && mine.some((one) => one.id === run.agent.id)
    ? { ...context, run }
    : undefined;
}

/** In the actions of a message in the ticket's thread. */
export function SendToAgent(props: { message: Message; onOpen: () => void }) {
  const found = useOpenRun(props.message);
  if (!found) return null;
  return (
    <button type="button" onClick={props.onOpen}>
      Send to {found.run.agent.name}
    </button>
  );
}

/** The ended run that this message can be a comment on. No agent reads the thread after its end. */
function useEndedRun(message: Message) {
  const context = useContext(ThreadAnswersContext);
  if (!context || !message.threadId || message.notice || message.deleted)
    return undefined;
  if (!message.text || message.answer) return undefined;
  if (["done", "cancelled"].includes(context.status)) return undefined;
  const run = newestOf(context.runs);
  const agent = context.agents.find((one) => one.id === run?.agent.id);
  // Without it, nobody can send the result back. An archived project has no agents here.
  if (!agent || agent.archived) return undefined;
  return run?.endedAt &&
    !moved(run, agent) &&
    run.work?.saved &&
    canTalk(run, true) &&
    Date.parse(message.sentAt) > Date.parse(run.endedAt)
    ? { ...context, run }
    : undefined;
}

/** In the actions of a message that was written after the agent had ended. */
export function AddAsComment(props: { message: Message; onOpen: () => void }) {
  if (!useEndedRun(props.message)) return null;
  return (
    <button type="button" onClick={props.onOpen}>
      Add as a comment
    </button>
  );
}

function backToMessage(group: HTMLFieldSetElement | null) {
  const row = group?.closest<HTMLElement>(".message");
  return onFocusLost(group, () => focusOn(row));
}

// A live update can close the question before the request returns.
function useCloseWhenGone(open: boolean, onClose: () => void) {
  useEffect(() => {
    if (!open) onClose();
  }, [open, onClose]);
}

function MessagePreview({ message }: { message: Message }) {
  return (
    <Card soft>
      <p className="run-question-text">
        {showHidden(toBox(message.text, message.mentions).text)}
      </p>
      <p className="run-question-hint">By {message.author.name}</p>
    </Card>
  );
}

/** Shows exactly what the agent would get, before the person sends it. */
export function SendQuestion(props: { message: Message; onClose: () => void }) {
  const { message, onClose } = props;
  const found = useOpenRun(message);
  useCloseWhenGone(!!found, onClose);
  const [saw] = useState(message.text); // the server refuses it if it's another text by then
  if (!found) return null;
  const { run, api, onChange } = found;
  const { name } = run.agent;
  const changed = saw !== message.text;
  const asks = openQuestion(run);
  const when = asks
    ? "It gets this when it goes on. This doesn't answer its question."
    : run.state === "paused"
      ? "It gets this when it goes on."
      : "It reads this at its next step.";
  return (
    <Question
      ref={backToMessage}
      title={
        changed ? "This message has just changed" : `Send this to ${name}?`
      }
      text={
        changed
          ? "Read it again before you send it."
          : `${when} It's only text, and doesn't permit any command.`
      }
      detail={!changed && <MessagePreview message={message} />}
      keep={changed ? "Close" : "Don't send it"}
      onKeep={onClose}
    >
      {!changed && (
        <SendButton
          kind="main"
          send={() =>
            checkAfter(api.sendToAgent(run.id, message.id, saw), onChange)
          }
          onDone={() => {
            onClose();
            onChange();
          }}
        >
          Send to {name}
        </SendButton>
      )}
    </Question>
  );
}

/** Says that the agent doesn't know this message, and makes it a comment that it gets when it goes on. */
export function CommentQuestion(props: {
  message: Message;
  onClose: () => void;
}) {
  const { message, onClose } = props;
  const found = useEndedRun(message);
  useCloseWhenGone(!!found, onClose);
  const [id] = useState(newId); // trying again never makes two
  const [added, setAdded] = useState(false);
  if (!found) return null;
  const { run, api, accountId, address } = found;
  const { name } = run.agent;
  const { text } = toBox(message.text, message.mentions);
  const hasPage = run.work !== undefined && run.work.files > 0;
  return (
    <Question
      key={added ? "added" : "asks"} // the focus then goes to its button
      ref={backToMessage}
      title={
        added
          ? "It's a comment on the result now"
          : "Add this as a comment on the result?"
      }
      text={
        added
          ? `${name} gets it when somebody sends the result back or lets it continue.`
          : `${name} has ended, and doesn't read this thread. It gets the comments on its result when it goes on.`
      }
      detail={
        added ? (
          hasPage && (
            <Link to={placeOfComments(address, run.number)}>
              See the comments
            </Link>
          )
        ) : (
          <MessagePreview message={message} />
        )
      }
      keep={added ? "Close" : "Don't add it"}
      onKeep={onClose}
    >
      {!added && (
        <SendButton
          kind="main"
          send={() =>
            api.comments.add(
              run.id,
              id,
              message.author.id === accountId
                ? text
                : `${message.author.name} wrote: ${text}`,
            )
          }
          onDone={() => setAdded(true)}
        >
          Add as a comment
        </SendButton>
      )}
    </Question>
  );
}

/** Asks before a reply goes to the agent, because then it goes on and costs money. */
export function UseQuestion(props: {
  message: Message;
  target: AnswerTarget;
  onClose: () => void;
  onExpired: () => void;
}) {
  const { message, target, onClose, onExpired } = props;
  const found = useWaitingRun(message);
  const [saw] = useState(message.text); // the server refuses it if it's another text by then
  const expired =
    found?.run.id !== target.runId ||
    found.run.question?.number !== target.number;
  // The news of the person's own answer can be faster than the reply to it.
  const [answering, setAnswering] = useState(false);
  useEffect(() => {
    if (!expired) return;
    if (answering) onClose();
    else onExpired();
  }, [expired, answering, onClose, onExpired]);
  if (expired) return null;
  const { run, api, onChange } = found;
  const { name } = run.agent;
  const changed = saw !== message.text;
  return (
    <Question
      ref={backToMessage}
      title={
        changed
          ? "This reply has just changed"
          : `Give this reply to ${name} as the answer?`
      }
      text={
        changed
          ? "Read it again before you use it."
          : `${name} gets the text and the name ${message.author.name}, and goes on.`
      }
      detail={!changed && <MessagePreview message={message} />}
      keep={changed ? "Close" : "Don't use it"}
      onKeep={onClose}
    >
      {!changed && (
        <SendButton
          kind="main"
          send={async () => {
            setAnswering(true);
            const result = await api.answer(target.runId, {
              question: target.number,
              text: saw,
              messageId: message.id,
            });
            if (!result.ok) {
              if (result.unreachable) onChange();
              else setAnswering(false);
            }
            return result;
          }}
          onDone={() => {
            onClose();
            onChange();
          }}
        >
          Use as answer
        </SendButton>
      )}
    </Question>
  );
}
