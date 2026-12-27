import { useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";
import {
  canTalk,
  mayAccept,
  mayContinue,
  mergeWords,
  moved,
  movedWords,
  reviewWords,
  waitsForDecision,
  whereWords,
} from "./accept";
import type { Agent } from "./agents";
import type { RunComment } from "./comments";
import type { Computer } from "./computers";
import { Button, Card, CopyButton, Note, Question, SendButton } from "./design";
import type { Live } from "./live";
import { RunTalk, useTalk } from "./RunTalk";
import { runAnchor } from "./runWords";
import { NothingToSend, SendBack } from "./SendBack";
import { sentWhen } from "./sentWhen";
import type { Run, Ticket, Tickets } from "./tickets";
import { useLocalDay } from "./useCalendar";
import "./changes.css";

type Props = {
  run: Run;
  readOnly?: boolean;
  newest: boolean; // of its ticket
  latest: boolean; // the last result of its ticket, see resultOf
  status: Ticket["status"];
  /** The ID of the person or the agent that has the ticket now. */
  assignee: string | undefined;
  ticketId: string;
  address: string; // of the ticket's page
  /** The run that went on from this one. */
  next: Run | undefined;
  /** Whether there are comments that no agent got yet. */
  hasComments: boolean;
  name: string; // of the ticket, such as APP-12
  agents: Agent[];
  computers: Computer[];
  accountId: string;
  api: Tickets;
  /** What the person should know before saying yes. */
  know: string[];
  /** Whether the person could read the changed lines here. */
  readable?: boolean;
  unread?: number;
  /** Loads the run and its ticket again. */
  onChange: () => void;
};

/** Accepts the result of a run or sends it back, and says afterwards what came of it. */
export function RunDecision(props: Props) {
  useLocalDay();
  const { run, status, agents, accountId, newest, latest, onChange } = props;
  // It stays, although the button goes away when the page learns what someone else did.
  const [refused, setRefused] = useState("");
  const [sendingBack, setSendingBack] = useState(false); // its question is open
  const asked = useRef(false); // this person accepted it here
  const done = useRef<HTMLHeadingElement>(null);
  const sent = useRef<HTMLDivElement>(null);
  const { next } = props;
  const wentOn = next !== undefined;
  useEffect(() => {
    if (wentOn && asked.current) sent.current?.focus();
  }, [wentOn]);
  const accepted = run.accepted !== undefined;
  useEffect(() => {
    if (accepted && asked.current) done.current?.focus(); // the button is gone
  }, [accepted]);
  if (run.accepted)
    return (
      <Card>
        <div className="changes-accepted">
          <h2 ref={done} tabIndex={-1}>
            Accepted by {run.accepted.person.name}
          </h2>
          <p className="changes-hint">
            <time dateTime={run.accepted.acceptedAt}>
              {sentWhen(new Date(run.accepted.acceptedAt))}
            </time>
          </p>
          <Merging
            run={run}
            accountId={accountId}
            wentOn={next !== undefined}
          />
        </div>
      </Card>
    );
  const earlier = latest && !newest; // the runs after it ended without a result
  if (next && !earlier)
    return (
      <div ref={sent} tabIndex={-1} className="changes-went-on">
        <Note>
          {next.starter.name}{" "}
          {run.state === "finished"
            ? `sent this back to ${run.agent.name}.`
            : `let ${run.agent.name} go on.`}{" "}
          <Link to={`${props.address}#${runAnchor(next.number)}`}>
            See run {next.number}
          </Link>
        </Note>
      </div>
    );
  if (props.readOnly) return null;
  const agent = agents.find((one) => one.id === run.agent.id);
  function check() {
    // On the changes page the outcome takes focus. The ticket has its own live status.
    asked.current = props.readable !== undefined;
    onChange();
  }
  // The server lets only the agent that has the ticket go on.
  const has = props.assignee === run.agent.id;
  const back = !has ? (
    <p className="changes-hint">
      To let {run.agent.name} go on with this work, make {run.agent.name} the
      assignee first.
    </p>
  ) : (
    <SendBack
      agent={agent}
      computers={props.computers}
      run={run}
      ticketId={props.ticketId}
      name={props.name}
      api={props.api}
      onOpen={setSendingBack}
      onCheck={check}
      onDone={() => {
        asked.current = true;
        onChange();
      }}
    />
  );
  const hint = props.unread !== undefined && (
    <p className="changes-hint">
      {props.unread === 0
        ? "All files are marked as read."
        : props.unread === 1
          ? "1 file isn't marked as read."
          : `${props.unread} files aren't marked as read.`}
    </p>
  );
  if (mayContinue(run, newest, status, agents, accountId))
    return (
      <div className="changes-decide" id="decide">
        {hint}
        {back}
        {has && (
          <p className="changes-hint">
            It goes on with its earlier work and remembers it. Retry starts from
            the beginning.
          </p>
        )}
      </div>
    );
  const problem = refused && <Note kind="problem">{refused}</Note>;
  if (!waitsForDecision(run, status))
    return (
      problem ||
      (earlier &&
        !["done", "cancelled"].includes(status) &&
        waitsForDecision(run, "in_review") && (
          <p className="changes-hint">
            The runs after this one ended without a result. To accept this one,
            first move {props.name} to In review.
          </p>
        )) ||
      null
    );
  if (!latest)
    return (
      <>
        {problem}
        <p className="changes-hint">
          Only the newest result of a ticket can be accepted.
        </p>
      </>
    );
  if (!mayAccept(run, latest, status, agents, accountId))
    return <p className="changes-hint">{reviewWords(run, agent, earlier)}</p>;
  return (
    <div className="changes-decide" id="decide">
      {hint}
      {problem}
      {/* Two main buttons that do the opposite are easy to mix up. */}
      {!sendingBack && (
        <Accept
          {...props}
          onChange={check}
          onAccept={() => {
            asked.current = true;
            setRefused("");
            onChange();
          }}
          onRefuse={(message) => {
            setRefused(message);
            onChange();
          }}
        />
      )}
      {earlier ? (
        <p className="changes-hint">
          The runs after this one ended without a result, so you can still
          accept this one.
        </p>
      ) : moved(run, agent) ? (
        <p className="changes-hint">
          {movedWords(run)} To start again, move {props.name} to Todo.
        </p>
      ) : props.hasComments || !has ? (
        back
      ) : (
        <NothingToSend agent={run.agent.name} />
      )}
    </div>
  );
}

/**
 * On the ticket. With changes to read, people comment and decide below them, on their own page. Only
 * going on after a run that didn't finish is always here, beside Retry.
 */
export function DecisionOnTicket(
  props: Omit<Props, "hasComments"> & {
    live: Live;
    home: string;
    old: boolean; // from memory, so nobody can decide on it
  },
) {
  const { accepted, work, state } = props.run;
  if (props.old && !accepted) return null;
  if (work?.saved && work.files === 0 && !props.old)
    return <TalkOnTicket {...props} />;
  if (state === "finished" && !accepted)
    return !props.readOnly &&
      props.latest &&
      !props.newest &&
      !["done", "cancelled"].includes(props.status) ? (
      <p className="changes-hint">
        This result can still be accepted, below its changes.
      </p>
    ) : null;
  return <RunDecision {...props} hasComments={false} />;
}

function TalkOnTicket(
  props: Omit<Props, "hasComments"> & { live: Live; home: string },
) {
  const { run, newest, api } = props;
  const talk = useTalk({
    runId: run.id,
    api: api.comments,
    live: props.live,
    home: props.home,
    accountId: props.accountId,
    readOnly: props.readOnly,
    open: !props.readOnly && canTalk(run, newest),
  });
  return (
    <>
      <RunTalk talk={talk} agent={run.agent.name} />
      <RunDecision {...props} hasComments={hasUnsent(talk.comments)} />
    </>
  );
}

export { canTalk } from "./accept";
export const hasUnsent = (comments: RunComment[]) =>
  comments.some((one) => one.sentWith === undefined);

type AcceptProps = Props & {
  onAccept: () => void;
  onRefuse: (message: string) => void;
};

function Accept(props: AcceptProps) {
  const { run, name, api, know, readable = true, onAccept, onRefuse } = props;
  const [asking, setAsking] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  if (!asking)
    return (
      <Button ref={opener} kind="main" onClick={() => setAsking(true)}>
        Accept result
      </Button>
    );
  function close() {
    flushSync(() => setAsking(false));
    opener.current?.focus();
  }
  return (
    <Question
      title={`Accept the result of ${run.agent.name}?`}
      text={`It means that you have ${readable ? "read it" : "looked at the work on the branch"}, and that it's good. ${name} moves to Done. Nothing is merged.`}
      detail={
        know.length > 0 && (
          <ul className="changes-know">
            {know.map((one) => (
              <li key={one}>{one}</li>
            ))}
          </ul>
        )
      }
      keep="Don't accept yet"
      onKeep={close}
    >
      <SendButton
        kind="main"
        send={async () => {
          const result = await api.accept(run.id, run.work?.commit ?? "");
          if (!result.ok && result.unreachable) props.onChange();
          else if (!result.ok) {
            close();
            onRefuse(result.message);
          }
          return result;
        }}
        onDone={onAccept}
      >
        Accept result
      </SendButton>
    </Question>
  );
}

/** The last step is a person's, on the computer that has the branch. */
function Merging(props: { run: Run; accountId: string; wentOn: boolean }) {
  const { run, accountId, wentOn } = props;
  const { work } = run;
  if (!work || work.files === 0)
    return <p>It changed no files, so there is nothing to merge.</p>;
  const commands = mergeWords(run, wentOn);
  if (!commands)
    return (
      <p>
        Accepting merged nothing. The full commit ID is missing or invalid.
        Check the accepted changes in the project before merging or pushing.
      </p>
    );
  const { merge, push } = commands;
  return (
    <>
      <p>Accepting merged nothing. {whereWords(run, accountId)}</p>
      <ol>
        <li>
          Check your branch and changes with <code>git status</code>. Commit any
          changes first, then open the branch that should get the work.
        </li>
        <li>
          <code>{merge}</code> <CopyButton button name="command" text={merge} />
        </li>
      </ol>
      <p>
        If Git reports a conflict, use{" "}
        <code className="changes-command">git merge --abort</code> to go back.
        The accepted work stays on its branch.
      </p>
      <p>
        Or for a pull request: <code>{push}</code>{" "}
        <CopyButton button name="command for a pull request" text={push} />
      </p>
    </>
  );
}
