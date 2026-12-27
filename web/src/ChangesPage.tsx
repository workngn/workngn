import { type ReactNode, useCallback } from "react";
import { Link, useLocation, useParams } from "react-router";
import { mayAccept, newestOf, nextOf, resultOf } from "./accept";
import type { Agent, Agents } from "./agents";
import { ChangesView } from "./ChangesView";
import type { Channel } from "./channels";
import type { Computer, Computers } from "./computers";
import { ErrorState, Note, RunState } from "./design";
import { focusOn } from "./focus";
import type { Live } from "./live";
import { Loading } from "./NotLoaded";
import type { Project, ProjectList } from "./projects";
import { lookOf } from "./questions";
import { canTalk, hasUnsent, RunDecision } from "./RunDecision";
import { RunTalk, SentBack, useTalk } from "./RunTalk";
import { runnerName } from "./runnerName";
import { runAnchor } from "./runWords";
import {
  addressOf,
  isLoadProblem,
  LoadProblem,
  nameOf,
  TicketNotFound,
  useTicketNews,
} from "./TicketPages";
import { useAgents, useComputers } from "./TicketRuns";
import type { Run, RunList, Ticket, TicketResult, Tickets } from "./tickets";
import { newer } from "./tickets";
import { titleOf } from "./ticketWords";
import { useAnswer } from "./useAnswer";
import { WorkspaceTitle } from "./WorkspaceTitle";
import { notOnBranch, workWords } from "./workWords";
import "./changes.css";

type Props = {
  workspaceId: string;
  channels: Channel[];
  base: string;
  projects: ProjectList | undefined; // nothing until the first answer
  api: Tickets;
  live: Live;
  agentApi: Agents;
  computerApi: Computers;
  accountId: string;
};

/** What an agent changed in one run of a ticket, for everyone who can see the ticket. */
export function ChangesPage({ projects, ...rest }: Props) {
  const { projectId, ticketId, number } = useParams();
  if (!projects) return <Loading />;
  if (!projects.ok) return <LoadProblem message={projects.message} />;
  const project = projects.projects.find((one) => one.id === projectId);
  if (!project || !ticketId) return <TicketNotFound base={rest.base} />;
  return (
    <ChangesOfRun
      key={`${ticketId} ${number}`}
      project={project}
      ticketId={ticketId}
      number={Number(number)}
      {...rest}
    />
  );
}

const isProblem = (result: RunList) => !result.ok;

type RunProps = Omit<Props, "projects"> & {
  project: Project;
  ticketId: string;
  number: number;
};

function ChangesOfRun(props: RunProps) {
  const { base, project, ticketId, number, api, live } = props;
  const { state } = useLocation();
  const [ticketResult, , reloadTicket] = useAnswer<TicketResult>(
    useCallback(() => api.get(ticketId), [api, ticketId]),
    isLoadProblem,
    newer,
  );
  const [runs, , reloadRuns] = useAnswer<RunList>(
    useCallback(() => api.runs(ticketId), [api, ticketId]),
    isProblem,
  );
  const reload = useCallback(() => {
    reloadTicket();
    reloadRuns();
  }, [reloadTicket, reloadRuns]);
  useTicketNews(live, project.homeChannelId, reload);
  const agents = useAgents(props.agentApi, live);
  const computers = useComputers(props.computerApi, live);
  if (!ticketResult) return <Loading />;
  if (!ticketResult.ok && !ticketResult.missing)
    return <LoadProblem message={ticketResult.message} />;
  if (!ticketResult.ok || ticketResult.ticket.projectId !== project.id)
    return <TicketNotFound base={base} />;
  if (!runs) return <Loading />;
  if (!runs.ok) return <LoadProblem message={runs.message} />;
  const { ticket } = ticketResult;
  const name = nameOf(project, ticket);
  const run = runs.runs.find((one) => one.number === number);
  const back = (
    <Link
      to={`${addressOf(base, ticket)}${run ? `#${runAnchor(run.number)}` : ""}`}
      // On the way through the inbox, both pages belong to the same item.
      replace={!!state?.inboxOrder}
      state={state?.inboxOrder && { inboxOrder: state.inboxOrder }}
    >
      {name} {titleOf(ticket)}
    </Link>
  );
  if (!run)
    return (
      <div className="changes-page">
        <WorkspaceTitle>Run not found</WorkspaceTitle>
        <p>{back}</p>
        <ErrorState align="left" title="This run doesn't exist" level={2}>
          {name} has no run with this number.
        </ErrorState>
      </div>
    );
  return (
    <ReadRun
      {...props}
      key={run.id}
      run={run}
      runs={runs.runs}
      ticket={ticket}
      name={name}
      back={back}
      agents={agents}
      computers={computers}
      onChange={reload}
    />
  );
}

function ReadRun(
  props: Omit<RunProps, "ticketId" | "number" | "agentApi" | "computerApi"> & {
    run: Run;
    runs: Run[]; // of the ticket, the newest first
    ticket: Ticket;
    name: string;
    back: ReactNode;
    agents: Agent[];
    computers: Computer[];
    onChange: () => void;
  },
) {
  const { run, runs, ticket, name, agents, api, live, accountId } = props;
  const { state } = useLocation();
  const newest = run === newestOf(runs);
  const result = resultOf(runs);
  const latest = run === result;
  const address = addressOf(props.base, ticket);
  const readOnly = props.channels.some(
    (one) => one.id === props.project.homeChannelId && one.archived,
  );
  const decide =
    !readOnly && mayAccept(run, latest, ticket.status, agents, accountId);
  const talk = useTalk({
    runId: run.id,
    api: api.comments,
    live,
    home: props.project.homeChannelId,
    accountId,
    readOnly,
    open: !readOnly && canTalk(run, newest),
  });
  const { work } = run;
  const careful = work ? workWords(work).careful : [];
  const first = firstOf(run, runs);
  const from = runs.find((one) => one.number === run.continues);
  return (
    <div className="changes-page">
      <WorkspaceTitle>{`Changes in ${name}`}</WorkspaceTitle>
      <div className="changes-top">
        <p>{props.back}</p>
        <h1>What {run.agent.name} changed</h1>
        <p className="changes-run">
          <span>
            Run {run.number}
            {run.computerName && ` on ${run.computerName}`}
          </span>
          <RunState state={lookOf(run, agents, accountId)} />
        </p>
        {first !== run.number && (
          <p>
            These are all changes since run {first}, not only the newest ones.
          </p>
        )}
        {decide && (
          <p>
            Read the changes, then{" "}
            {state?.inboxOrder ? (
              <Link
                to="#decide"
                replace
                state={state}
                onClick={() => {
                  const decision = document.getElementById("decide");
                  decision?.scrollIntoView();
                  focusOn(decision);
                }}
              >
                decide at the end
              </Link>
            ) : (
              <a href="#decide">decide at the end</a>
            )}
            .
          </p>
        )}
      </div>
      {careful.length > 0 && <Note>{careful.join(" ")}</Note>}
      <ChangesView
        newer={
          result &&
          result.number > run.number && (
            <Link
              state={state}
              to={
                result.work?.saved && result.work.files
                  ? `${address}/changes/${result.number}`
                  : `${address}#${runAnchor(result.number)}`
              }
            >
              New result in run {result.number}
            </Link>
          )
        }
        before={
          from && (
            <SentBack
              from={from}
              run={run}
              api={api.comments}
              live={live}
              home={props.project.homeChannelId}
            />
          )
        }
        owner={{ accountId, workspaceId: props.workspaceId }}
        runId={run.id}
        api={api.changes}
        live={live}
        agent={run.agent.name}
        computer={run.computerName ?? "its computer"}
        branch={work?.saved ? work.branch : ""}
        leftOut={work ? notOnBranch(work) : []}
        talk={talk}
        // Only its owner reads the command. A run knows the computer by its name.
        runner={runnerName(
          props.computers.find(
            (one) =>
              one.name === run.computerName &&
              one.ownerId === accountId &&
              one.status !== "disconnected",
          ),
        )}
        ownersPrefix={
          run.computerOwner?.id === accountId ? props.project.prefix : undefined
        }
        foot={(know, readable, unread) => (
          <>
            <RunTalk talk={talk} agent={run.agent.name} />
            <RunDecision
              readOnly={readOnly}
              run={run}
              newest={newest}
              latest={latest}
              next={nextOf(run, runs)}
              hasComments={hasUnsent(talk.comments)}
              status={ticket.status}
              assignee={ticket.assignee?.id}
              ticketId={ticket.id}
              address={address}
              name={name}
              agents={agents}
              computers={props.computers}
              accountId={accountId}
              api={api}
              know={[...careful, ...know]}
              readable={readable}
              unread={unread}
              onChange={props.onChange}
            />
          </>
        )}
      />
    </div>
  );
}

/** The number of the run where this work began, before anybody sent it back. */
function firstOf(run: Run, runs: Run[]): number {
  let first = run;
  for (const one of runs) if (one.number === first.continues) first = one; // the newest first
  return first.number;
}
