import { createContext, useContext, useState } from "react";
import { type Agent, usableAgents } from "./agents";
import { needsYes } from "./asking";
import { Card, Question, SendButton } from "./design";
import type { Message } from "./messages";
import { toBox } from "./naming";
import { answeredWords, isAbout, openQuestion } from "./questions";
import { Exact, QuestionText } from "./RunQuestion";
import { showHidden } from "./showHidden";
import type { Run, Tickets } from "./tickets";
import "./questions.css";

/** What the thread of a ticket knows about the ticket's runs. */
type Context = {
  runs: Run[];
  agents: Agent[];
  accountId: string;
  api: Tickets;
  /** Loads the runs again. */
  onChange: () => void;
};
export const ThreadAnswersContext = createContext<Context | undefined>(
  undefined,
);

/** The server writes the line: "Claude has a question on APP-12". Until 26 December 2026 it was "needs you on". */
const asks = / (has a question|needs you) on /;

/** Below that line: what the agent asked, and who answered. Else nothing. */
export function QuestionInThread({ message }: { message: Message }) {
  const context = useContext(ThreadAnswersContext);
  const question = context?.runs.find((run) => isAbout(message, run))?.question;
  if (!message.notice || !question || !asks.test(message.text)) return null;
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

/** In the actions of a reply. */
export function UseAsAnswer(props: { message: Message; onOpen: () => void }) {
  if (!useWaitingRun(props.message)) return null;
  return (
    <button type="button" onClick={props.onOpen}>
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
  const has = run?.messages?.some((one) => one.messageId === message.id);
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

/** Shows exactly what the agent would get, before the person sends it. */
export function SendQuestion(props: { message: Message; onClose: () => void }) {
  const { message, onClose } = props;
  const found = useOpenRun(message);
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
      title={
        changed ? "This message has just changed" : `Send this to ${name}?`
      }
      text={
        changed
          ? "Read it again before you send it."
          : `${when} It's only text, and doesn't permit any command.`
      }
      detail={
        !changed && (
          <Card soft>
            <p className="run-question-text">
              {showHidden(toBox(saw, message.mentions).text)}
            </p>
            <p className="run-question-hint">By {message.author.name}</p>
          </Card>
        )
      }
      keep={changed ? "Close" : "Don't send it"}
      onKeep={onClose}
    >
      {!changed && (
        <SendButton
          kind="main"
          send={() => api.sendToAgent(run.id, message.id, saw)}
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

/** Asks before a reply goes to the agent, because then it goes on and costs money. */
export function UseQuestion(props: { message: Message; onClose: () => void }) {
  const { message, onClose } = props;
  const found = useWaitingRun(message);
  const [saw] = useState(message.text); // the server refuses it if it's another text by then
  if (!found) return null;
  const { run, api, onChange } = found;
  const { name } = run.agent;
  const changed = saw !== message.text;
  return (
    <Question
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
      keep={changed ? "Close" : "Don't use it"}
      onKeep={onClose}
    >
      {!changed && (
        <SendButton
          kind="main"
          send={() =>
            api.answer(run.id, {
              question: run.question?.number ?? 0,
              text: saw,
              messageId: message.id,
            })
          }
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
