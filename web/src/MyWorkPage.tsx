import { type Ref, useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Link, useLocation, useSearchParams } from "react-router";
import { putTicket } from "./board";
import type { Channel } from "./channels";
import {
  Blocked,
  Card,
  ChoiceField,
  EmptyState,
  FindRows,
  holdsWords,
  Label,
  ListRow,
  Priority,
  RunState,
  rowsToSearch,
  Scene,
} from "./design";
import { focusOn } from "./focus";
import type { Live } from "./live";
import type { Members } from "./members";
import { CantShow, Loading } from "./NotLoaded";
import { OnlyOwners } from "./OnlyOwners";
import type { ChannelPeopleApi } from "./people";
import type { Project, ProjectList } from "./projects";
import { RowLink } from "./RowLink";
import { RunFacts } from "./RunFacts";
import { type Owner, remembered } from "./remembered";
import { runAnchor } from "./runWords";
import { showHidden } from "./showHidden";
import { useAssignees } from "./TicketMore";
import { addressOf, isProblem, nameOf, StatusLabel } from "./TicketPages";
import { TicketRowEditor } from "./TicketRowEditor";
import { readFilter } from "./ticketFilter";
import type {
  MyRun,
  MyRunList,
  Status,
  Ticket,
  TicketList,
  Tickets,
} from "./tickets";
import { priorityWords, statusWords, titleOf } from "./ticketWords";
import { useAnswer } from "./useAnswer";
import { useLocalDay } from "./useCalendar";
import { useLeftOpen } from "./useLeftOpen";
import { useReturnToRow, useSavedList } from "./useListPlace";
import { useRowFocus } from "./useRowFocus";
import { WorkspaceTitle } from "./WorkspaceTitle";
import type { Workspace } from "./workspaces";
import "./projects.css";
import "./tickets.css";

type Props = {
  base: string; // the workspace's address, such as "/w/123"
  projects: ProjectList | undefined; // nothing until the first answer
  api: Tickets;
  live: Live;
};

/** Such as "Claude failed". The heading says what that means. */
const endedWords = (ended: NonNullable<MyRun["ended"]>, agent = "The agent") =>
  `${agent} ${ended === "failed" ? "failed" : `was ${ended}`}.`;

const noRuns = (answer: MyRunList) => !answer.ok;

/** The server sorts the tickets in this order too, and by priority within each group. */
const groups: { name: string; statuses: Status[] }[] = [
  { name: "Working on now", statuses: ["in_progress", "in_review"] },
  { name: "Todo", statuses: ["todo"] },
  { name: "Backlog", statuses: ["backlog"] },
];

type Editing = {
  members: Members;
  inside: ChannelPeopleApi["list"];
  channels: Channel[];
};
export function MyWorkRoute(
  props: Props & Owner & Editing & { workspace: Workspace },
) {
  const [address, setAddress] = useSearchParams();
  const { key, state } = useLocation();
  // Keep typing responsive while the router replaces the address.
  const [typed, setTyped] = useState<{
    key: string;
    params: URLSearchParams;
  }>();
  function change(params: URLSearchParams) {
    setTyped({ key, params });
    // The browser keeps addresses in its history, where the next person could read what was typed.
    const next = new URLSearchParams(params);
    next.delete("q");
    const find = remembered.savePage(props, params.get("q") ?? "", state?.find);
    setAddress(next, { replace: true, state: { ...state, find } });
  }
  const [place, keep] = useSavedList(props);
  const words = state?.find ? remembered.page(props, state.find) : place?.find;
  const params = new URLSearchParams(address);
  params.delete("q");
  if (typeof words === "string" && words) params.set("q", words);
  const left = params.get("left");
  if (left && props.workspace.role !== "owner")
    return (
      <div className="stack">
        <LeftTitle />
        <OnlyOwners {...props} can="see the open tickets of people who left" />
      </div>
    );
  if (left)
    return (
      <LeftOpen key={left} {...props} person={left} place={place} keep={keep} />
    );
  return (
    <MyWorkPage
      {...props}
      place={place}
      controls={{
        ...props,
        params: typed?.key === key ? typed.params : params,
        change,
        keep,
      }}
    />
  );
}

/** The agents' runs that wait for this person, and the open tickets that are assigned to them, in every project. */
export function MyWorkPage({
  base,
  projects,
  api,
  live,
  controls,
  place,
}: Props & {
  controls?: Editing &
    Owner & {
      params: URLSearchParams;
      change: (params: URLSearchParams) => void;
      keep: ReturnType<typeof useSavedList>[1];
    };
  place?: ReturnType<typeof useSavedList>[0];
}) {
  useLocalDay();
  const [result, setResult, reload] = useAnswer<TicketList>(
    api.mine,
    isProblem,
  );
  const [waiting, , reloadWaiting] = useAnswer<MyRunList>(api.myRuns, noRuns);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (
          [
            "tickets",
            "projects",
            "channels",
            "agents",
            "computers",
            "members",
            "reload",
          ].includes(news.kind)
        ) {
          reload();
          reloadWaiting();
        }
      }),
    [live, reload, reloadWaiting],
  );
  useReturnToRow(place ?? null, !!result && !!waiting && !!projects);
  const all = result?.ok ? result.tickets : [];
  const waitingRuns = waiting?.ok ? waiting.runs : [];
  const byProject = new Map(
    projects?.ok ? projects.projects.map((one) => [one.id, one]) : [],
  );
  const counts = new Map<string, number>();
  for (const { projectId } of [...all, ...waitingRuns.map((run) => run.ticket)])
    counts.set(projectId, (counts.get(projectId) ?? 0) + 1);
  const filters = all.length + waitingRuns.length >= rowsToSearch;
  const params = filters && controls ? controls.params : new URLSearchParams();
  const q = params.get("q") ?? "";
  const project = params.get("project") ?? "";
  const { priority } = readFilter(params);
  const list = useRef<HTMLDivElement>(null);
  function matches(ticket: Ticket) {
    const owner = byProject.get(ticket.projectId);
    return (
      (!project || project === ticket.projectId) &&
      (!priority || priority === ticket.priority) &&
      holdsWords(
        `${owner ? nameOf(owner, ticket) : ticket.number} ${ticket.title}`,
        q,
      )
    );
  }
  const tickets = all.filter(matches);
  const runs = waitingRuns.filter((run) => matches(run.ticket));
  const count = tickets.length + runs.length;
  const filtered = !!(q || project || priority);
  function change(text: string, id: string, level: string) {
    setOpen(undefined);
    setNotice(null);
    const next = new URLSearchParams(params);
    for (const [key, value] of Object.entries({
      q: text,
      project: id,
      priority: level,
    })) {
      if (value) next.set(key, value);
      else next.delete(key);
    }
    controls?.change(next);
  }
  const currentWaits = [
    {
      name: "Waiting for your answer",
      runs: runs.filter((run) => run.question !== undefined),
      words: "Asked by",
    },
    {
      name: "Ended without a result",
      runs: runs.filter((run) => run.ended !== undefined),
      words: "",
    },
    {
      name: "Waiting to start",
      runs: runs.filter((run) => run.waiting),
      words: "Queued for",
    },
    {
      name: "Waiting for your decision",
      runs: runs.filter((run) => !run.question && !run.ended && !run.waiting),
      words: "Finished by",
    },
  ];
  const currentSections = groups.map(({ name, statuses }) => ({
    name,
    own: tickets.filter((one) => statuses.includes(one.status)),
  }));

  // Freeze the order, but keep the values in the fields live.
  const [open, setOpen] = useState<{
    ticket: Ticket;
    sections: typeof currentSections;
    waits: typeof currentWaits;
    filters: boolean;
  }>();
  const [notice, setNotice] = useState<React.ReactNode>(null);
  const latest = new Map(all.map((one) => [one.id, one]));
  // A reassignment or a closing removes the ticket from mine. Ask for its
  // new fields while the editor is still open, unless access was lost.
  const missingId =
    open && !latest.has(open.ticket.id) ? open.ticket.id : undefined;
  useEffect(() => {
    if (!missingId) return;
    let left = false;
    api.get(missingId).then((reply) => {
      if (left) return;
      if (reply.ok)
        setOpen((old) =>
          old?.ticket.id === missingId &&
          old.ticket.version < reply.ticket.version
            ? { ...old, ticket: reply.ticket }
            : old,
        );
      else if (reply.missing) setOpen(undefined);
    });
    return () => {
      left = true;
    };
  }, [missingId, api]);
  const sections = open?.sections ?? currentSections;
  const waits = open?.waits ?? currentWaits;
  const order = sections.flatMap((section) => section.own);
  const ordered = currentSections.flatMap((section) => section.own);
  const visible = new Map(ordered.map((one) => [one.id, one]));
  function show(ticket: Ticket) {
    setResult((old) =>
      old?.ok
        ? {
            ...old,
            tickets: putTicket(old.tickets, ticket).filter(
              (one) =>
                one.id !== ticket.id ||
                (one.status !== "done" &&
                  one.status !== "cancelled" &&
                  one.assignee?.id === controls?.accountId),
            ),
          }
        : old,
    );
    setOpen((old) =>
      old?.ticket.id === ticket.id && old.ticket.version < ticket.version
        ? { ...old, ticket }
        : old,
    );
    reload();
  }
  function toggle(ticket: Ticket) {
    const closing = open?.ticket.id === ticket.id;
    const previous = open?.sections
      .flatMap((group) => group.own)
      .find((one) => one.id === open.ticket.id);
    let news: React.ReactNode = null;
    if (previous) {
      const now = latest.get(previous.id);
      const owner = byProject.get(previous.projectId);
      const name = owner ? nameOf(owner, previous) : String(previous.number);
      if (!now)
        news = (
          <>
            <Link to={addressOf(base, previous)}>{name}</Link> is no longer in
            My work.
          </>
        );
      else if (!matches(now)) news = `${name} no longer fits the filters.`;
      else if (previous.status !== now.status)
        news = `${name} is ${statusWords[now.status].toLowerCase()} now.`;
    }
    const target = visible.get(ticket.id);
    const index = order.findIndex((one) => one.id === ticket.id);
    const neighbor =
      order.slice(index + 1).find((one) => visible.has(one.id)) ??
      ordered.at(-1);
    const editing = !closing && target;
    flushSync(() => {
      setNotice(news);
      setOpen(
        editing
          ? {
              ticket: editing,
              sections: currentSections,
              waits: currentWaits,
              filters,
            }
          : undefined,
      );
    });
    const row = list.current?.querySelector<HTMLElement>(
      `[data-list-row="${CSS.escape((target ?? neighbor)?.id ?? "")}"]`,
    );
    const focus =
      row?.querySelector<HTMLElement>(editing ? "select" : "button") ??
      list.current?.querySelector<HTMLElement>("[data-list-row] a");
    if (focus) focus.focus();
    else focusOn(heading.current);
  }
  const { heading, rowRef } = useRowFocus(
    [
      ...waits.flatMap(({ runs }) =>
        runs.map(({ ticket }) => `run-${ticket.id}`),
      ),
      ...sections.flatMap(({ own }) => own.map((ticket) => ticket.id)),
    ],
    (row) => row.querySelector("a")?.focus(),
  );
  return (
    <div
      className="projects my-work"
      ref={list}
      onClickCapture={controls?.keep({ work: order, find: q })}
    >
      <WorkspaceTitle>My work</WorkspaceTitle>
      <h1 ref={heading}>My work</h1>
      {(open?.filters ?? filters) && (
        <FindRows
          label="Find a ticket"
          value={q}
          onType={(text) => change(text, project, priority)}
          count={count}
          all={all.length + waitingRuns.length}
          words={["ticket", "tickets"]}
          onClear={filtered ? () => change("", "", "") : undefined}
        >
          <ChoiceField
            label="Project"
            value={project}
            onChange={(event) => change(q, event.target.value, priority)}
          >
            <option value="">All projects</option>
            {project && !byProject.has(project) && (
              <option value={project}>Unavailable project</option>
            )}
            {[...byProject.values()]
              .filter((one) => counts.has(one.id) || one.id === project)
              .map((one) => (
                <option key={one.id} value={one.id}>
                  {one.name} ({counts.get(one.id) ?? 0})
                </option>
              ))}
          </ChoiceField>
          <ChoiceField
            label="Priority"
            value={priority}
            onChange={(event) => change(q, project, event.target.value)}
          >
            <option value="">All priorities</option>
            {Object.entries(priorityWords).map(([id, name]) => (
              <option key={id} value={id}>
                {name}
              </option>
            ))}
          </ChoiceField>
        </FindRows>
      )}
      <div className="work-notice" role="status">
        {notice}
      </div>
      {(!result || !waiting) && <Loading />}
      {result && !result.ok && (
        <CantShow
          title={
            waiting?.ok === false
              ? "Your tickets and waiting runs can't be shown"
              : "Your tickets can't be shown"
          }
          message={result.message}
        />
      )}
      {result?.ok !== false && waiting && !waiting.ok && (
        <CantShow
          title="The runs that wait for you can't be shown"
          message={waiting.message}
        />
      )}
      {result?.ok && waiting?.ok && !count && !open && !filtered && (
        <EmptyState
          align="left"
          level={2}
          title="Nothing is assigned to you"
          picture={<Scene name="clear-desk" size="small" />}
          action={
            <Link className="w-button" to={`${base}/projects`}>
              See all projects
            </Link>
          }
        >
          Open tickets that are assigned to you appear here, from every project.
          So do questions of agents, results that wait for your decision, and
          work that an agent couldn't finish for you.
        </EmptyState>
      )}
      {waits.map(
        ({ name, runs, words }) =>
          runs.length > 0 && (
            <section key={name}>
              <h2>{name}</h2>
              <Card>
                <ul>
                  {runs.map((run) => {
                    const { ticket, command, ended } = run;
                    return (
                      <li
                        key={ticket.id}
                        data-list-row={`run-${ticket.id}`}
                        ref={rowRef(`run-${ticket.id}`)}
                      >
                        <TicketRow
                          base={base}
                          ticket={ticket}
                          projects={projects}
                          waits={{
                            run,
                            words: command
                              ? `${ticket.assignee?.name} needs your yes for this.`
                              : ended
                                ? endedWords(ended, ticket.assignee?.name)
                                : `${words} ${ticket.assignee?.name}.`,
                          }}
                        />
                      </li>
                    );
                  })}
                </ul>
              </Card>
            </section>
          ),
      )}
      {sections.map(({ name, own }) => {
        return (
          own.length > 0 && (
            <section key={name}>
              <h2>
                {name} ({own.length})
              </h2>
              <Card>
                <ul>
                  {own.map((original) => {
                    const ticket =
                      latest.get(original.id) ??
                      (original.id === open?.ticket.id
                        ? open.ticket
                        : original);
                    const project = byProject.get(ticket.projectId);
                    return (
                      <li
                        key={ticket.id}
                        data-list-row={ticket.id}
                        ref={rowRef(ticket.id)}
                      >
                        {project && controls ? (
                          <WorkTicket
                            {...{
                              base,
                              ticket,
                              projects,
                              project,
                              api,
                              live,
                              show,
                              reload,
                              controls,
                            }}
                            open={open?.ticket.id === ticket.id}
                            toggle={() => toggle(ticket)}
                          />
                        ) : (
                          <TicketRow
                            base={base}
                            ticket={ticket}
                            projects={projects}
                          />
                        )}
                      </li>
                    );
                  })}
                </ul>
              </Card>
            </section>
          )
        );
      })}
    </div>
  );
}

const LeftTitle = (props: { heading?: Ref<HTMLHeadingElement> }) => (
  <>
    <WorkspaceTitle>Tickets to reassign</WorkspaceTitle>
    <h1 ref={props.heading}>Tickets to reassign</h1>
  </>
);

function LeftOpen({
  base,
  api,
  live,
  projects,
  person,
  place,
  keep,
}: Props & {
  person: string;
  place: ReturnType<typeof useSavedList>[0];
  keep: ReturnType<typeof useSavedList>[1];
}) {
  const result = useLeftOpen(api, live, person);
  useReturnToRow(place, result?.ok === true);
  const { heading, rowRef } = useRowFocus(
    result?.ok ? result.tickets.map((one) => one.id) : [],
    (row) => row.querySelector("a")?.focus(),
  );
  return (
    <div className="projects my-work" onClickCapture={keep({ reassign: true })}>
      <LeftTitle heading={heading} />
      {!result ? (
        <Loading />
      ) : !result.ok ? (
        <CantShow title="Tickets can't be shown" message={result.message} />
      ) : result.tickets.length === 0 ? (
        <p>No tickets need somebody else.</p>
      ) : (
        <Card>
          <ul>
            {result.tickets.map((ticket) => (
              <li
                key={ticket.id}
                data-list-row={ticket.id}
                ref={rowRef(ticket.id)}
              >
                <TicketRow base={base} ticket={ticket} projects={projects} />
              </li>
            ))}
          </ul>
        </Card>
      )}
    </div>
  );
}

type RowProps = Pick<Props, "base" | "projects"> & {
  ticket: Ticket;
  /** An agent's run that waits for the person. Its heading then says more than the status. */
  waits?: { run: MyRun; words: string };
};

function TicketRow({ base, ticket, projects, waits }: RowProps) {
  const [wasBlocked, setWasBlocked] = useState(!!ticket.blocked);
  useEffect(() => {
    if (ticket.blocked) setWasBlocked(true);
  }, [ticket.blocked]);
  const project =
    projects?.ok &&
    projects.projects.find((one) => one.id === ticket.projectId);
  return (
    <ListRow
      // On a phone, the run is far below the top of its ticket.
      href={`${addressOf(base, ticket)}${waits ? `#${runAnchor(waits.run.number)}` : ""}`}
      link={RowLink}
      end={
        <>
          <span aria-live="polite">
            {ticket.blocked ? (
              <Blocked />
            ) : (
              wasBlocked && <Label>Unblocked</Label>
            )}
          </span>
          {ticket.priority !== "none" && <Priority level={ticket.priority} />}
          {waits?.run.question && <RunState state="needs-you" />}
          {!waits && <StatusLabel status={ticket.status} />}
        </>
      }
    >
      <span>
        {project && (
          <span className="ticket-number">{nameOf(project, ticket)}</span>
        )}{" "}
        <bdi>{titleOf(ticket)}</bdi>
        {waits?.run.question && (
          <span className="ticket-asks">{showHidden(waits.run.question)}</span>
        )}
        {waits && (
          <span className="ticket-by">
            {waits.words}
            <RunFacts run={waits.run} />
          </span>
        )}
      </span>
    </ListRow>
  );
}

function WorkTicket({
  base,
  ticket,
  projects,
  project,
  api,
  live,
  show,
  reload,
  controls,
  open,
  toggle,
}: Props & {
  ticket: Ticket;
  project: Project;
  show: (ticket: Ticket) => void;
  reload: () => void;
  controls: Editing;
  open: boolean;
  toggle: () => void;
}) {
  const home = controls.channels.find(
    (one) => one.id === project.homeChannelId,
  );
  const assignees = useAssignees(
    controls.members,
    controls.inside,
    project.homeChannelId,
    home?.private,
  );
  const name = nameOf(project, ticket);
  return (
    <TicketRowEditor
      myWork
      {...{ ticket, name, api, live, show, reload, assignees, open, toggle }}
      agentLink={
        <Link to={addressOf(base, ticket)}>
          Open {name} to change the status or assignee
        </Link>
      }
    >
      <TicketRow base={base} ticket={ticket} projects={projects} />
    </TicketRowEditor>
  );
}
