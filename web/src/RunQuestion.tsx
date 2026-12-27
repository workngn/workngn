import {
  type FormEvent,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";
import { type Agent, usableAgents } from "./agents";
import {
  type Decision,
  needsYes,
  type RunQuestion as Question,
} from "./asking";
import { withMarks } from "./changes";
import {
  Button,
  Card,
  CopyButton,
  Fact,
  LongField,
  NeedsYouCard,
  Note,
  OneOf,
} from "./design";
import { excess } from "./excess";
import { focusOn, onFocusLost } from "./focus";
import { choiceOf, RunTextsContext } from "./keptRunTexts";
import {
  answerFrom,
  decidedWords,
  fieldsOf,
  isTooLate,
  openQuestion,
  timeLeft,
  timeOf,
  whoDecides,
} from "./questions";
import { serverNow } from "./runTime";
import { showHidden, unusualSigns } from "./showHidden";
import type { Run, Tickets } from "./tickets";
import { useAlone } from "./useAlone";
import { useOpen } from "./useOpen";
import "./questions.css";

type Props = {
  run: Run;
  agents: Agent[];
  accountId: string;
  api: Tickets;
  address: string; // of the ticket's page
  readOnly?: boolean;
  old?: boolean; // from memory, so nobody can answer it here
  /** Loads the runs again. */
  onChange: () => void;
};

/** What an agent asks before it goes on, on the ticket. Nothing for a run that asks nothing. */
export function RunQuestion(props: Props) {
  const { run, agents, accountId, onChange } = props;
  const question = openQuestion(run);
  const textsFor = useContext(RunTextsContext);
  const [answers] = useState(() => textsFor(run.id, "answers"));
  const [typed, setTyped] = useState<Record<string, string>>(() =>
    Object.fromEntries(answers.all()),
  );
  const [refused, setRefused] = useState({ for: 0, why: "", lost: false });
  const [mine, setMine] = useState(0); // the question that this person just decided
  // React detaches the old ref before removing its controls, while focus is still there.
  const inside = useRef(false);
  const controls = useCallback((element: HTMLElement | null) => {
    if (!element) return;
    return () => {
      inside.current = element.contains(document.activeElement);
    };
  }, []);
  const outcome = useCallback(
    (line: HTMLParagraphElement | null) => {
      if (!line) return;
      if (inside.current && document.activeElement === document.body)
        focusOn(line);
      inside.current = false;
      // The server's decision can replace the local timeout message.
      const leave = controls(line);
      // It goes away when the agent has finished or asks again. The row of the run stays.
      const row = line.closest("li");
      const lose = onFocusLost(line, () => focusOn(row));
      return () => {
        leave?.();
        lose?.();
      };
    },
    [controls],
  );
  const latest = run.question;
  const goesOn = ["paused", "working"].includes(run.state);
  // The answer to a kept text can get lost in a reload. Then the run already has what the person wrote.
  const number = latest?.number ?? 0;
  const choice = latest?.choices[Number(typed[choiceOf(number)] || NaN)] ?? "";
  const mineToo = answerFrom(choice, typed[number] ?? "");
  const used = mineToo !== "" && latest?.answer?.text === mineToo;
  const unused = !used && !!typed[number]?.trim();
  const decided =
    latest && (goesOn || unused) && decidedWords(latest, mine === number);
  // biome-ignore lint/correctness/useExhaustiveDependencies: only once, when the run has it
  useEffect(() => {
    if (used) forget();
  }, [used]);
  function forget() {
    write(number, "");
    write(choiceOf(number), "");
  }
  if (!latest) return null;
  const agent = agents.find((one) => one.id === run.agent.id);
  const unanswered = run.state !== "paused" && !latest.answer;
  function write(name: number | string, text: string) {
    if (text) answers.set(`${name}`, text);
    else answers.delete(`${name}`);
    setTyped((previous) => ({ ...previous, [name]: text }));
  }
  // A lost answer can have arrived. Then the run says so, and the problem is over.
  const why =
    refused.for === latest.number && !(refused.lost && !question)
      ? refused.why
      : "";
  // The card for a command is tall, so what got lost shows where the person pressed.
  const underButtons =
    refused.lost &&
    question &&
    needsYes(question) &&
    !props.old &&
    !props.readOnly;
  function done() {
    forget();
    setRefused({ for: 0, why: "", lost: false });
    setMine(latest?.number ?? 0);
    onChange();
  }
  function refuse(message: string, lost = false) {
    setRefused({ for: latest?.number ?? 0, why: message, lost });
    onChange();
  }
  const mayAnswer = usableAgents(agents, accountId).some(
    (one) => one.id === run.agent.id,
  );
  const shared = {
    ...props,
    question: latest,
    controls,
    outcome,
    onDone: done,
    onRefuse: refuse,
  };
  return (
    <div className="run-question">
      {why && !underButtons && <Note kind="problem">{why}</Note>}
      {unanswered && !needsYes(latest) && (
        <Card>
          <h3 className="run-question-title">{run.agent.name} asked</h3>
          <QuestionText question={latest} />
          <p className="run-question-hint" ref={outcome}>
            This run is over, so nobody can answer it any more.
          </p>
        </Card>
      )}
      {decided && (
        <p className="run-question-decided" ref={outcome}>
          {decided.who}:{" "}
          {needsYes(latest) ? (
            <Exact text={decided.what} />
          ) : (
            <span className="run-question-answer">
              {showHidden(decided.what)}
            </span>
          )}
        </p>
      )}
      {Object.entries(typed).map(([number, text]) =>
        /^\d+$/.test(number) &&
        Number(number) !== question?.number &&
        !(used && Number(number) === latest.number) &&
        text.trim() ? (
          <Note key={number}>
            {Number(number) === latest.number
              ? "Your text wasn't used"
              : `Your text for question ${number}`}
            : “{text}” <CopyButton name="text" text={text} />{" "}
            <Button onClick={() => write(Number(number), "")}>
              Discard my text
            </Button>
          </Note>
        ) : null,
      )}
      {!question ? null : props.old || props.readOnly ? (
        <Card>
          <h3 className="run-question-title">{titleOf(run, question)}</h3>
          {needsYes(question) ? (
            <Asked {...shared} />
          ) : (
            <QuestionText question={question} />
          )}
          <p className="run-question-hint">
            {props.readOnly
              ? "Nobody can answer while the project's channel is archived."
              : "Nobody can answer it here while the server can't be reached."}
          </p>
        </Card>
      ) : needsYes(question) ? (
        <Approval
          {...shared}
          mine={run.computerOwner?.id === accountId}
          lost={underButtons ? why : ""}
        />
      ) : mayAnswer ? (
        <AnswerForm
          {...shared}
          key={question.number}
          text={typed[question.number] ?? ""}
          onType={(next) => write(question.number, next)}
          chosen={typed[choiceOf(question.number)] ?? ""}
          onChoose={(next) => write(choiceOf(question.number), next)}
        />
      ) : (
        <Card>
          <h3 className="run-question-title">{run.agent.name} asks</h3>
          <QuestionText question={question} />
          <p className="run-question-hint">
            {whoDecides(run, agent)} They can also use a reply from the thread.
          </p>
        </Card>
      )}
    </div>
  );
}

const titleOf = ({ agent, computerName }: Run, question: Question) =>
  !needsYes(question)
    ? `${agent.name} asks`
    : question.call
      ? `${agent.name} wants to use ${question.call.tool}`
      : `${agent.name} wants to run a command${computerName ? ` on ${computerName}` : ""}`;

/** Always plain text, because an agent wrote it. Nothing in it is a link or a mention. */
export function QuestionText({ question }: { question: Question }) {
  return (
    <>
      <p className="run-question-text">{showHidden(question.text)}</p>
      {question.choices.length > 0 && (
        <ul className="run-question-choices">
          {question.choices.map((one) => (
            <li key={one}>{showHidden(one)}</li>
          ))}
        </ul>
      )}
    </>
  );
}

type Shared = Props & {
  question: Question;
  controls: React.RefCallback<HTMLElement>;
  outcome: React.RefCallback<HTMLParagraphElement>;
  onDone: () => void;
  onRefuse: (message: string, lost?: boolean) => void;
};

const another = "another";

function AnswerForm(
  props: Shared & {
    text: string;
    onType: (text: string) => void;
    chosen: string; // the place of a choice, or "another"
    onChoose: (chosen: string) => void;
  },
) {
  const { run, question, api, text, onType, onDone, onRefuse } = props;
  const alone = useAlone();
  const { chosen, onChoose } = props;
  const send = useRef<HTMLButtonElement>(null);
  const { choices } = question;
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  const open = useOpen();
  const choice = choices[Number(chosen || Number.NaN)] ?? "";
  // Before a choice, a field would look like another question.
  const writes = choices.length === 0 || chosen !== "" || text !== "";
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    const answer = answerFrom(choice, text);
    if (!answer) {
      setProblem(
        choices.length > 0
          ? "Choose an answer. With “Another answer” you can write your own."
          : "Write an answer.",
      );
      return;
    }
    const tooLong = excess(answer, "An answer", 10_000);
    if (tooLong) {
      setProblem(tooLong);
      return;
    }
    setProblem("");
    setBusy(true);
    const result = await api.answer(run.id, {
      question: question.number,
      text: answer,
    });
    if (result.ok) onDone();
    else if (result.unreachable)
      onRefuse(
        `${result.message} It's kept here, and you can send it again.`,
        true,
      );
    else onRefuse(result.message);
    if (open.current) setBusy(false);
  }
  return (
    <form ref={props.controls} onSubmit={submit}>
      <NeedsYouCard
        saidAbove
        title={`${run.agent.name} asks`}
        actions={
          <Button ref={send} type="submit" kind="main" aria-disabled={busy}>
            {busy ? "Sending…" : `Answer ${run.agent.name}`}
          </Button>
        }
      >
        <p className="run-question-text">{showHidden(question.text)}</p>
        {choices.length > 0 && (
          <OneOf
            name={showHidden(question.text)}
            problem={writes ? undefined : problem}
            value={chosen}
            onChange={(next) => {
              if (busy) return;
              // Let the field open before checking where the button is.
              flushSync(() => {
                onChoose(next);
                setProblem("");
              });
              send.current?.scrollIntoView({ block: "nearest" });
            }}
            options={[
              ...choices.map((one, at) => ({
                value: `${at}`,
                words: showHidden(one),
              })),
              { value: another, words: "Another answer" },
            ]}
          />
        )}
        {writes && (
          <div className={choice ? "run-question-short" : undefined}>
            <LongField
              label={choice ? "Add something, if you like" : "Your answer"}
              hint={`${alone ? "Don't" : "Everyone who sees this ticket can read it, so don't"} write passwords. An answer doesn't permit any command.`}
              value={text}
              readOnly={busy}
              onChange={(event) => onType(event.target.value)}
              problem={problem}
            />
          </div>
        )}
      </NeedsYouCard>
    </form>
  );
}

/** The command, and what it can touch. */
function CommandFacts({ run, question, address }: Shared) {
  const { reason, filesChanged = 0 } = question;
  return (
    <>
      <Fact name="Command">
        <Exact text={question.text} />
        <Unusual what="command" text={question.text} />
      </Fact>
      {reason && (
        <Fact name={`Why, says ${run.agent.name}`}>{showHidden(reason)}</Fact>
      )}
      <Fact name="What we know">
        It runs with the files as they are at that moment.
        {filesChanged > 0 && (
          <>
            {" "}
            {run.agent.name} has changed{" "}
            {filesChanged === 1 ? "1 file" : `${filesChanged} files`} in this
            run, and the command may start what is in{" "}
            {filesChanged === 1 ? "it" : "them"}.
            {run.work?.saved && (
              <>
                {" "}
                <Link to={`${address}/changes/${run.number}`}>
                  See the changes
                </Link>
              </>
            )}
          </>
        )}
      </Fact>
    </>
  );
}

/** The stored call. People see every field, because exactly this is sent. */
function ActionFacts({ run, question }: Shared) {
  const { call, reason } = question;
  if (!call) return null;
  const fields = fieldsOf(call.fields);
  return (
    <>
      <Fact name="Tool and action">
        <Exact text={`${call.tool}: ${call.action}`} />
      </Fact>
      {fields.map(({ name, value }) => (
        <Fact key={name} name={<Exact text={name} />}>
          {value ? <Exact text={value} /> : "Nothing is in it."}
        </Fact>
      ))}
      {fields.length === 0 && (
        <Fact name="What it sends">
          <Exact text={call.fields} />
        </Fact>
      )}
      <Unusual what="call" text={`${call.action} ${call.fields}`} />
      {reason && (
        <Fact name={`Why, says ${run.agent.name}`}>{showHidden(reason)}</Fact>
      )}
      <Fact name="What we know">
        {call.program
          ? `After a yes, the program ${call.tool} on ${run.computerName || "the computer"} gets exactly this, once. It works there with all rights of the computer's owner.`
          : `After a yes, exactly this goes to ${call.tool}, once, with the full rights of the key that is stored for it.`}
      </Fact>
    </>
  );
}

const Asked = (props: Shared) =>
  props.question.call ? (
    <ActionFacts {...props} />
  ) : (
    <CommandFacts {...props} />
  );

/** What needs a yes from the owner of the computer. */
function Approval(props: Shared & { mine: boolean; lost: string }) {
  const { run, question, agents, api, mine, onDone, onRefuse } = props;
  const { until, call } = question;
  const [busy, setBusy] = useState(false);
  useClock();
  const now = serverNow(run);
  const over = isTooLate(run);
  const title = titleOf(run, question);
  const facts = <Asked {...props} />;
  if (over)
    return (
      <Card>
        <h3 className="run-question-title">{title}</h3>
        {facts}
        <p ref={props.outcome} className="run-question-hint">
          Nobody decided in time, so {call ? "this" : "the command"} is refused.{" "}
          {run.agent.name} goes on without it.
        </p>
      </Card>
    );
  if (!mine)
    return (
      <Card>
        <h3 className="run-question-title">{title}</h3>
        {facts}
        <p className="run-question-hint">
          {whoDecides(
            run,
            agents.find((one) => one.id === run.agent.id),
          )}
        </p>
      </Card>
    );
  async function decide(decision: Decision) {
    if (busy) return;
    setBusy(true);
    const result = await api.decide(run.id, question.number, decision);
    setBusy(false);
    if (result.ok) onDone();
    else onRefuse(result.message, result.unreachable);
  }
  const button = (decision: Decision, words: ReactNode, kind?: "main") => (
    <Button kind={kind} aria-disabled={busy} onClick={() => decide(decision)}>
      {words}
    </Button>
  );
  return (
    <div ref={props.controls}>
      <NeedsYouCard
        saidAbove
        title={title}
        actions={
          <>
            {button("once", "Allow once", "main")}
            {question.forRunAllowed && button("run", "Allow for this run")}
            {button("refuse", "Refuse")}
            {busy && <span role="status">Sending decision…</span>}
          </>
        }
      >
        {facts}
        {question.forRunAllowed && (
          <Fact name="If you allow it for this run">
            Until the run ends, {run.agent.name} can change the scripts that it
            starts, and run it again.
          </Fact>
        )}
        {/* The server says its time in whole seconds, so it can be up to one behind. */}
        {until && (
          <Fact name="Time to decide">
            {now === undefined
              ? `Until ${timeOf(until)}`
              : timeLeft(until, now + 1000)}
            . Without an answer, it's refused.
          </Fact>
        )}
      </NeedsYouCard>
      {props.lost && <Note kind="problem">{props.lost}</Note>}
    </div>
  );
}

/** What would run, sign by sign. One that nobody sees shows as a mark. */
export function Exact({ text }: { text: string }) {
  return (
    <code className="run-question-command">
      {withMarks(text).map((part, at) =>
        part.mark ? (
          // biome-ignore lint/suspicious/noArrayIndexKey: the pieces of a text never move
          <mark key={at}>{part.text}</mark>
        ) : (
          part.text
        ),
      )}
    </code>
  );
}

/** Says which letters can fool the eye, such as a Cyrillic one in an English name. */
function Unusual({ text, what }: { text: string; what: string }) {
  const signs = unusualSigns(text);
  if (signs.length === 0) return null;
  const more = signs.length - 5;
  return (
    <p className="run-question-hint">
      This {what} has unusual letters. They can look like others, or change the
      order:{" "}
      {signs.slice(0, 5).map(({ sign, number }, at) => (
        <span key={number}>
          {at > 0 && ", "}
          <bdi>{sign}</bdi> ({number})
        </span>
      ))}
      {more > 0 && ` and ${more} more`}.
    </p>
  );
}

/** Shows the time that is left again, a few times a minute. */
function useClock() {
  const [, tick] = useState(0);
  useEffect(() => {
    const timer = setInterval(() => tick((n) => n + 1), 10_000);
    return () => clearInterval(timer);
  }, []);
}
