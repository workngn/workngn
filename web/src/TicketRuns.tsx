import {
  type ReactNode,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import { Link, useLocation } from "react-router";
import { AgentTextView } from "./AgentText";
import { mayDoWords, newestOf, nextOf, resultOf, turnWords } from "./accept";
import {
  type Agent,
  type AgentList,
  type Agents,
  usableAgents,
} from "./agents";
import { checkAfter } from "./asking";
import { CopyDetails } from "./CopyDetails";
import type { Computer, ComputerList, Computers } from "./computers";
import { costWords, totalWords } from "./costWords";
import {
  Card,
  Disclosure,
  nameInList,
  type RunFact,
  RunFold,
  RunHead,
  RunResult,
  type RunStateName,
  RunSummary,
  runStates,
  SendButton,
} from "./design";
import type { Live } from "./live";
import { runModelWords } from "./models";
import { CantShow, Loading, loadProblem } from "./NotLoaded";
import { answeredWords, lookOf } from "./questions";
import { ReadChanges } from "./ReadChanges";
import { RunCalls } from "./RunCalls";
import { canTalk, DecisionOnTicket } from "./RunDecision";
import { RunLogView } from "./RunLogView";
import { RunQuestion } from "./RunQuestion";
import { RunRequests } from "./RunRequests";
import { runnerName } from "./runnerName";
import {
  canWake,
  leftBehind,
  missingTool,
  oldRunWords,
  placeOfComments,
  placeOfWork,
  runAnchor,
  runWords,
  sentWords,
  stateWords,
  waitsBecause,
} from "./runWords";
import { sentWhen } from "./sentWhen";
import { saidBy, seenWords } from "./summaryWords";
import type {
  Run,
  RunList,
  SentResult,
  Ticket,
  TicketResult,
  Tickets,
  Work,
} from "./tickets";
import { useAnswer } from "./useAnswer";
import { useLocalDay } from "./useCalendar";
import { useKept } from "./useKept";
import { useRunConnection } from "./useRunConnection";
import { workWords } from "./workWords";

const computerProblems = new Set([
  "no-folder",
  "no-copy",
  "no-skills",
  "no-secrets",
  "no-key",
  "copy-changed",
  "not-saved",
  "signed-out",
  "no-start",
]);

const isProblem = (result: { ok: boolean }) => !result.ok;

/** The agents of the workspace, kept up to date. Their state says why a run waits. */
export const useAgents = (api: Agents, live: Live): Agent[] =>
  useAgentList(api, live).agents;

/** The same, with the agent that this person wants suggested first. */
export function useAgentList(api: Agents, live: Live) {
  const [result, , reload] = useAnswer<AgentList>(api.list, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (
          ["agents", "computers", "members", "reload", "back"].includes(
            news.kind,
          )
        )
          reload();
      }),
    [live, reload],
  );
  return {
    agents: result?.ok ? result.agents : [],
    defaultId: result?.ok ? result.defaultId : undefined,
    agentProblem: loadProblem("The agents", result, reload),
  };
}

/** The computers of the workspace, kept up to date. They say whether agents can work there yet. */
export function useComputers(api: Pick<Computers, "list">, live: Live) {
  return useComputerList(api, live).computers;
}

export function useComputerList(api: Pick<Computers, "list">, live: Live) {
  const [result, , reload] = useAnswer<ComputerList>(api.list, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["computers", "reload", "back"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  return {
    computers: result?.ok ? result.computers : [],
    computerProblem: loadProblem("The computers", result, reload),
  };
}

type Props = {
  ticketId: string;
  projectId: string;
  channelId: string; // the ticket's. Together with "home" and the project, it decides who sees the runs
  address: string; // of the ticket's page
  status: Ticket["status"];
  assignee: string | undefined; // the ID of the person or the agent that has it
  readOnly?: boolean;
  name: string; // such as APP-12
  base: string; // the workspace's address, such as "/w/123"
  home: string; // the project's home channel, which the news about its runs belong to
  agents: Agent[];
  computers: Computer[];
  accountId: string;
  api: Tickets;
  live: Live;
  /** Gets the runs whenever they change, and a way to load them again. Never those from memory. */
  onRuns?: (runs: Run[] | undefined, reload: () => void) => void;
  /** Moves the ticket back to Todo, which asks before the agent starts. Only if the newest run needs it. */
  retry?: () => Promise<TicketResult>;
};

/** What agents did for a ticket, the newest run first. Without any run, nothing is shown. */
export function TicketRuns(props: Props) {
  useLocalDay();
  const { ticketId, name, base, home, agents, accountId, api, live } = props;
  const { retry, computers, readOnly } = props;
  const ask = useCallback(() => api.runs(ticketId), [api, ticketId]);
  const { projectId, channelId } = props;
  const needs = useCallback(
    (list: RunList) => (list.ok ? [projectId, home, channelId] : undefined),
    [projectId, home, channelId],
  );
  const [result, , reload, , since] = useAnswer<RunList>(
    ask,
    isProblem,
    undefined,
    undefined,
    useKept(`ticket/${ticketId}#runs`, needs),
  );
  const old = since !== undefined;
  // Only a copy from an earlier visit hides the forms.
  const lost = useRunConnection(
    !old && result?.ok && result.runs.some(isActive) ? result.runs : undefined,
    reload,
  );
  const lastContact = since ?? lost;
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "tickets" && news.home !== home) return;
        if (
          news.kind === "changed" &&
          result?.ok &&
          result.runs.some((run) =>
            run.messages?.some((one) => one.messageId === news.message.id),
          )
        )
          reload();
        if (["tickets", "channels", "computers", "reload"].includes(news.kind))
          reload();
      }),
    [live, home, reload, result],
  );
  const { onRuns } = props;
  useEffect(() => {
    if (result?.ok) onRuns?.(old ? undefined : result.runs, reload);
  }, [result, old, reload, onRuns]);
  const { hash, key: visit } = useLocation();
  const linked = useRef<HTMLLIElement>(null); // the run that a link leads to, such as #run-2
  const loaded = result !== undefined;
  // biome-ignore lint/correctness/useExhaustiveDependencies: a second click on the same link leads there again
  useEffect(() => {
    if (!loaded) return;
    linked.current?.focus({ preventScroll: true });
    // Firefox doesn't scroll by itself if a little of the run is in view already.
    linked.current?.scrollIntoView({ block: "nearest" });
  }, [loaded, visit]);
  const list = useRef<HTMLOListElement>(null);
  const news = useStateNews(
    result?.ok
      ? stateNews(
          result.runs[0],
          lastContact !== undefined,
          agents,
          accountId,
          readOnly,
        )
      : undefined,
    result?.ok && lastContact === undefined
      ? waitReason(result.runs[0], agents, computers)
      : undefined,
    result?.ok && lastContact === undefined
      ? decisionNews(result.runs[0])
      : undefined,
  );
  const works =
    lastContact === undefined &&
    result?.ok &&
    result.runs.some((run) => run.state === "working");
  const now = useNow(works === true);
  // It must be there before the first run starts. Otherwise a screen reader doesn't say it.
  const spoken = (
    <p className="w-hidden-text" role="status">
      {news}
    </p>
  );
  if (!result?.ok)
    return (
      <>
        {spoken}
        {result ? (
          <CantShow title="Runs can't be shown" message={result.message} />
        ) : (
          <Loading />
        )}
      </>
    );
  if (result.runs.length === 0) return spoken;
  const total = totalWords(result.runs);
  return (
    <section aria-labelledby="ticket-runs">
      {spoken}
      <h2 id="ticket-runs">Work by agents</h2>
      {lastContact !== undefined && (
        <p className="w-run-more">
          {`As it was at the last contact, ${sentWhen(new Date(lastContact))}. There may be newer runs.`}
        </p>
      )}
      {(total || result.runs.some((run) => run.cost)) && (
        <p className="w-run-more">
          {total && `${total}. `}These costs are estimates. The bill can be
          different.
        </p>
      )}
      <Card>
        <ol className="ticket-runs" ref={list}>
          {result.runs.map((run, index) => {
            const agent = agents.find((one) => one.id === run.agent.id);
            const allowed = mayUse(run, agents, accountId);
            // Also in an archived project, because its runs still cost money.
            const canStop = isActive(run) && !run.stopping;
            const restart =
              run.state === "waiting" &&
              (run.computerChanged || run.textChanged || run.commentsGone);
            const wake = !readOnly && canWake(run, agent, accountId, computers);
            const install =
              !readOnly &&
              agent?.ownerId === accountId &&
              missingTool(run, agent, computers);
            const look = ticketLook(
              run,
              lastContact !== undefined,
              agents,
              accountId,
              readOnly,
            );
            const isLinked =
              hash === `#${runAnchor(run.number)}` ||
              (hash === "#current-run" && index === 0);
            return (
              <li
                key={run.id}
                ref={isLinked ? linked : undefined}
                tabIndex={-1}
              >
                <OneRun
                  run={run}
                  look={look}
                  now={now}
                  open={
                    index === 0 ||
                    isActive(run) ||
                    isLinked ||
                    // People can still accept it, so they must see it.
                    (run === resultOf(result.runs) && !run.accepted)
                  }
                  reason={
                    look === "unknown" ? (
                      oldRunWords(run)
                    ) : (
                      <>
                        {runWords(
                          run,
                          agent,
                          name,
                          accountId,
                          computers,
                          allowed,
                        )}
                        {canStop &&
                          !allowed &&
                          !restart &&
                          ` ${mayDoWords(agent, "stop this run")}`}
                        {!readOnly &&
                          index === 0 &&
                          leftBehind(
                            run,
                            agent,
                            props.status,
                            accountId,
                            props.assignee,
                          )}
                        {!old &&
                          !readOnly &&
                          index === 0 &&
                          turnWords(run, props.status, agents, accountId)}
                        {!readOnly &&
                          index === 0 &&
                          placeOfWork(
                            run,
                            props.assignee,
                            accountId,
                            computers,
                          )}
                        {wake && (
                          <>
                            {" "}
                            <code>{`${runnerName(computers.find((one) => one.id === agent?.computerId))} run`}</code>
                          </>
                        )}
                        {(wake || install) && (
                          <>
                            {" "}
                            <Link to={`${base}/computers`}>See Computers</Link>
                          </>
                        )}
                      </>
                    )
                  }
                  action={
                    old || !allowed ? undefined : canStop ? (
                      <SendButton
                        key="stop"
                        send={() => checkAfter(api.stop(run.id), reload)}
                        onDone={() => {
                          // The button goes away now, and the keyboard would have to start again at the top.
                          const row = list.current?.children[index];
                          if (
                            row instanceof HTMLElement &&
                            row.contains(document.activeElement)
                          )
                            row.focus();
                          reload();
                        }}
                      >
                        Stop
                        <span className="w-hidden-text"> {run.agent.name}</span>
                      </SendButton>
                    ) : (
                      retry &&
                      index === 0 &&
                      !isActive(run) && (
                        <SendButton send={retry} onDone={reload}>
                          Retry
                          <span className="w-hidden-text">
                            {" "}
                            with {run.agent.name}
                          </span>
                        </SendButton>
                      )
                    )
                  }
                >
                  {run.computerOwner?.id !== accountId &&
                    computerProblems.has(run.reason) && (
                      <CopyDetails message="The run failed on its computer." />
                    )}
                  {run.computerOwner?.id !== accountId &&
                    run.work?.onlyInFolder &&
                    !run.work.saved && (
                      <CopyDetails message="Its work is only in the folder on that computer, and won't be on a branch." />
                    )}
                  <RunQuestion
                    {...props}
                    old={old}
                    run={run}
                    onChange={reload}
                  />
                  {run.messages && (
                    <Messages
                      run={run}
                      sent={run.messages}
                      api={api}
                      address={props.address}
                      open={
                        !old &&
                        !readOnly &&
                        canTalk(run, run === newestOf(result.runs))
                      }
                    />
                  )}
                  <ReadChanges run={run} address={props.address} />
                  {/* Before an answer, its words belong to the question. After it, they are old. */}
                  {run.summary && !goesOnAfterAnswer(run) && (
                    <Summary run={run} summary={run.summary} />
                  )}
                  {run.work && <Result work={run.work} on={run.computerName} />}
                  <DecisionOnTicket
                    readOnly={readOnly}
                    run={run}
                    old={old}
                    newest={run === newestOf(result.runs)}
                    latest={run === resultOf(result.runs)}
                    status={props.status}
                    assignee={props.assignee}
                    name={name}
                    agents={agents}
                    accountId={accountId}
                    api={api}
                    live={live}
                    home={home}
                    ticketId={ticketId}
                    address={props.address}
                    next={nextOf(run, result.runs)}
                    computers={computers}
                    know={[]}
                    onChange={reload}
                  />
                  {run.takenAt && (
                    <>
                      {!old && run.workspace && (
                        <RunRequests run={run} api={api} base={base} />
                      )}
                      {!old && run.connectedTools && (
                        <RunCalls run={run} api={api} />
                      )}
                      <Log run={run} api={api} old={old} />
                      <Sent run={run} api={api} live={live} home={home} />
                    </>
                  )}
                </OneRun>
              </li>
            );
          })}
        </ol>
      </Card>
    </section>
  );
}

/** What a screen reader says when the newest run changes. It says nothing about how it was at the start. */
function useStateNews(
  state: string | undefined,
  reason?: string,
  decision?: string,
): string {
  const known = useRef<StateSaid>(undefined);
  const [news, setNews] = useState("");
  useEffect(() => {
    if (state === undefined) return;
    const next = nextNews(known.current, state, reason, decision);
    known.current = next.known;
    if (next.say !== undefined) setNews(next.say);
  }, [state, reason, decision]);
  return news;
}

type StateSaid =
  { state: string; reason?: string; decision?: string } | undefined;

/** What to say after a change, and what is known then. What only got loaded isn't news. */
export function nextNews(
  known: StateSaid,
  state: string,
  reason: string | undefined,
  decision?: string,
): { say?: string; known: StateSaid } {
  const same = known?.state === state;
  const next = {
    state,
    reason: reason ?? (same ? known.reason : undefined),
    decision: decision ?? known?.decision,
  };
  const decided =
    known?.decision !== undefined && next.decision !== known.decision
      ? next.decision
      : "";
  const isNews =
    known &&
    (!same || decided || (known.reason && next.reason !== known.reason));
  const now = `${state}${reason ? ` ${reason}` : ""}`;
  return {
    say: isNews ? (decided ? `${now}. ${decided}` : now) : undefined,
    known: next,
  };
}

function waitReason(
  run: Run | undefined,
  agents: Agent[],
  computers: Computer[],
) {
  if (run?.state !== "waiting") return undefined;
  const agent = agents.find((one) => one.id === run.agent.id);
  return waitsBecause(run, agent, computers);
}

function ticketLook(
  run: Run,
  stale: boolean,
  agents: Agent[],
  accountId: string,
  readOnly = false,
): RunStateName {
  if (stale && isActive(run)) return "unknown";
  if (readOnly && run.state === "paused") return "waiting";
  return lookOf(run, agents, accountId);
}

export function stateNews(
  run: Run | undefined,
  stale: boolean,
  agents: Agent[],
  accountId: string,
  readOnly = false,
) {
  if (!run) return "";
  const look = ticketLook(run, stale, agents, accountId, readOnly);
  const words =
    look === "unknown" || run.state === "paused"
      ? runStates[look].word
      : stateWords[run.state];
  return `Run ${run.number} by ${nameInList(run.agent.name)}: ${words}`;
}

/** A decision can arrive without changing the state of the run. */
export function decisionNews(run: Run | undefined): string {
  if (!run) return "";
  if (run.accepted) return `Accepted by ${run.accepted.person.name}.`;
  if (run.stopping) return "It was asked to stop.";
  if (!isActive(run)) return "";
  const message = run.messages?.at(-1);
  if (
    run.question?.answer &&
    (!message ||
      Date.parse(run.question.answer.answeredAt) >= Date.parse(message.sentAt))
  )
    return answeredWords(run.question);
  return message ? sentWords(message, run.agent.name) : "";
}

/** What people sent to the agent while it worked, and whether it has it. */
function Messages(props: {
  run: Run;
  sent: NonNullable<Run["messages"]>;
  api: Tickets;
  address: string; // of the ticket's page
  open: boolean; // whether people can still comment on the result
}) {
  const { run, sent, open } = props;
  return (
    <ul
      className="w-run-more run-messages"
      aria-label={`Sent to ${run.agent.name}`}
    >
      {sent.map((one) => (
        <li key={one.number}>
          {sentWords(one, run.agent.name)}
          {open && one.state === "late" && !one.gone && (
            <LateMessage {...props} message={one} />
          )}
        </li>
      ))}
    </ul>
  );
}

/** The agent had ended before it got this. As a comment, it goes along when someone sends the result back. */
function LateMessage(props: {
  run: Run;
  message: NonNullable<Run["messages"]>[number];
  api: Tickets;
  address: string;
}) {
  const { run, message, api, address } = props;
  const [added, setAdded] = useState(false);
  const place = useRef<HTMLDivElement>(null);
  const hasPage = run.work?.saved === true && run.work.files > 0;
  return (
    <div ref={place} tabIndex={-1}>
      {added ? (
        <>
          It's a comment on the result now.{" "}
          {hasPage && (
            <Link to={placeOfComments(address, run.number)}>
              See the comments
            </Link>
          )}
        </>
      ) : (
        <SendButton
          // The message's own ID, so the same message never becomes two comments.
          send={() =>
            api.comments.add(
              run.id,
              message.messageId,
              `${message.author} wrote: ${message.text}`,
            )
          }
          onDone={() => {
            flushSync(() => setAdded(true));
            place.current?.focus(); // the button is gone
          }}
        >
          Add as a comment
        </SendButton>
      )}
    </div>
  );
}

const isActive = (run: Run) =>
  ["waiting", "working", "paused"].includes(run.state);

const goesOnAfterAnswer = (run: Run) =>
  isActive(run) && run.question?.answer !== undefined;

/** The time, again every half a minute while something works, so "for 4 min" stays true. */
function useNow(works: boolean): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    if (!works) return;
    setNow(new Date());
    const timer = setInterval(() => setNow(new Date()), 30_000);
    return () => clearInterval(timer);
  }, [works]);
  return now;
}

type OneRunProps = {
  run: Run;
  look: RunStateName;
  now: Date;
  open: boolean; // the newest one, and each that still waits or works
  reason: ReactNode;
  action: ReactNode;
  children: ReactNode;
};

/** A run, whole or closed to one line. The result names the computer too, so it's named only once. */
function OneRun(props: OneRunProps) {
  const { run, look, now, open, reason, action, children } = props;
  const took = look === "unknown" ? undefined : costWords(run, now);
  const head = {
    agent: run.agent.name,
    number: run.number,
    state: look,
  };
  const model = runModelWords(run);
  const started = `Started by ${nameInList(run.starter.name)}${run.computerName && !run.work ? ` on ${nameInList(run.computerName)}` : ""}${run.continues ? `. It goes on from run ${run.continues}` : ""}${model && `. ${model}`}`;
  if (open)
    return (
      <>
        <RunHead {...head} detail={took} reason={reason} actions={action}>
          {started}
        </RunHead>
        {children}
      </>
    );
  const at = run.endedAt ?? run.createdAt;
  return (
    <RunFold
      {...head}
      detail={<time dateTime={at}>{sentWhen(new Date(at))}</time>}
      reason={reason}
      more={took ? `${started}. It ended ${took}.` : started}
    >
      {children}
    </RunFold>
  );
}

function Summary(props: { run: Run; summary: NonNullable<Run["summary"]> }) {
  const { run, summary } = props;
  return (
    <RunSummary
      name={saidBy(run.agent.name, run.state)}
      said={summary.said}
      more={summary.cut && "This message was longer. The log has more of it."}
      seen={seenWords(run.agent.name, summary)}
      commands={summary.commands}
    />
  );
}

function Result({ work, on }: { work: Work; on: string | undefined }) {
  const { line, careful, notes } = workWords(work);
  const facts: RunFact[] = [];
  if (work.saved && work.files > 0)
    facts.push({ name: "Branch", value: work.branch, copy: true });
  if (work.folder) facts.push({ name: "Folder", value: work.folder });
  if (on) facts.push({ name: "Computer", value: on });
  return (
    <RunResult facts={facts} note={notes.join(" ")} warning={careful.join(" ")}>
      {line}
    </RunResult>
  );
}

/**
 * The log is open while the agent works, because that's when people want to follow it. Afterwards the
 * result counts, so it closes, unless the keyboard is inside or the person chose otherwise.
 */
function Log(props: { run: Run; api: Tickets; old: boolean }) {
  const { run, api, old } = props;
  const [chosen, setChosen] = useState<boolean>();
  const works = !old && (run.state === "working" || run.state === "paused"); // a question doesn't end it
  const [inside, setInside] = useState(false);
  const open = chosen ?? (works || inside);
  return (
    <Disclosure
      name="Log"
      onFocus={(event) => setInside(event.currentTarget.open)}
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget))
          setInside(false);
      }}
      open={open}
      onToggle={(event) => {
        // The browser also reports what the page itself did.
        const now = event.currentTarget.open;
        if (now !== open) setChosen(now);
      }}
    >
      {open && <RunLogView run={run} api={api} />}
    </Disclosure>
  );
}

type SentProps = Pick<Props, "api" | "live" | "home"> & { run: Run };

/** What the agent got to read. It's asked for each time someone opens it, because texts can go away. */
function Sent(props: SentProps) {
  const [open, setOpen] = useState(false);
  return (
    <Disclosure
      name={`What ${props.run.agent.name} received`}
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      {open && <SentText {...props} />}
    </Disclosure>
  );
}

function SentText({ run, api, live, home }: SentProps) {
  const ask = useCallback(() => api.sent(run.id), [api, run.id]);
  const [result, , reload] = useAnswer<SentResult>(ask, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "tickets" && news.home !== home) return;
        if (
          [
            "sent",
            "changed",
            "deleted",
            "tickets",
            "channels",
            "agents", // its owner can take the instructions out
            "reload",
          ].includes(news.kind)
        )
          reload();
      }),
    [live, home, reload],
  );
  if (!result) return null;
  return result.ok ? (
    <AgentTextView text={result.text} tool={run.tool} />
  ) : (
    <p role="alert">
      {result.message}
      <CopyDetails message={result.message} />
    </p>
  );
}

/** The server checks it too. */
const mayUse = (run: Run, agents: Agent[], accountId: string) =>
  usableAgents(agents, accountId).some((one) => one.id === run.agent.id);
