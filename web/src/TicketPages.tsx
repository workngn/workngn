import {
  type FormEvent,
  useCallback,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { flushSync } from "react-dom";
import { Link, useLocation, useNavigate, useParams } from "react-router";
import { type Agents, usableAgents } from "./agents";
import { CannotReply } from "./CannotReply";
import type { Channel, ChannelResult, Channels } from "./channels";
import type { Computers } from "./computers";
import {
  AgentSign,
  AgentWord,
  Blocked,
  Button,
  Buttons,
  Card,
  ChoiceField,
  Disclosure,
  EmptyState,
  Fact,
  Field,
  type IconName,
  Label,
  type LabelKind,
  ListRow,
  LongField,
  Note,
  PersonSign,
  Priority,
  Scene,
  SendButton,
  TagChoice,
} from "./design";
import { focusOn } from "./focus";
import { LinkSection } from "./LinkSection";
import type { TicketLabel } from "./labels";
import type { Live } from "./live";
import type { MemberList, Members } from "./members";
import type { Messages } from "./messages";
import { CantShow, Loading } from "./NotLoaded";
import { hasChoices, type NewTickets } from "./newTickets";
import type { Outbox } from "./outbox";
import type { Project, ProjectList } from "./projects";
import { RowLink } from "./RowLink";
import { placeOfRun } from "./runWords";
import { TicketQuestion, useTicketQuestion } from "./StartQuestion";
import { ThreadMessages } from "./Thread";
import { ThreadAnswersContext } from "./ThreadAnswers";
import {
  TicketChoices,
  TicketFacts,
  TicketHistorySection,
  TicketTexts,
} from "./TicketFields";
import { TicketFilters, ticketsAtOnce, useFilter } from "./TicketFilters";
import { LabelTags, TicketLabels, useLabels } from "./TicketLabels";
import { TicketRuns, useAgents, useComputers } from "./TicketRuns";
import { TicketSuggestions } from "./TicketSuggestions";
import type { TicketEdits } from "./ticketEdits";
import { matches, sorted } from "./ticketFilter";
import type { TicketLinks } from "./ticketLinks";
import {
  newer,
  type Run,
  type Status,
  sameText,
  type Ticket,
  type TicketChanges,
  type TicketList,
  type Priority as TicketPriority,
  type TicketResult,
  type Tickets,
} from "./tickets";
import {
  priorityWords,
  statusWords,
  ticketNumber,
  ticketPath,
  titleOf,
  whoReads,
} from "./ticketWords";
import type { Unread } from "./unread";
import { useAnswer } from "./useAnswer";
import { useNarrow } from "./useNarrow";
import { WriteBox } from "./WriteBox";
import { personNotes } from "./whoToName";
import "./projects.css";
import "./tickets.css";

export type InProject = {
  base: string; // the workspace's address, such as "/w/123"
  project: Project;
  api: Tickets;
  live: Live;
};

const statusLooks: Record<Status, { icon: IconName; kind: LabelKind }> = {
  backlog: { icon: "more", kind: "plain" },
  todo: { icon: "waiting", kind: "plain" },
  in_progress: { icon: "working", kind: "active" },
  in_review: { icon: "search", kind: "active" },
  done: { icon: "finished", kind: "good" },
  cancelled: { icon: "close", kind: "plain" },
};

export function StatusLabel({ status }: { status: Status }) {
  return <Label {...statusLooks[status]}>{statusWords[status]}</Label>;
}

/** For a ticket whose agent has ended without finishing. */
export const needsAttention = (
  <Label kind="problem" icon="about">
    Needs attention
  </Label>
);

export const nameOf = (project: Project, ticket: Ticket) =>
  ticketNumber(project.prefix, ticket.number);
export const addressOf = (base: string, ticket: Ticket) =>
  `${base}/${ticketPath(ticket.projectId, ticket.id)}`;

/** Keep the recent tickets in place while asking for the rest. */
export function useProjectTickets(api: Tickets, project: Project, live: Live) {
  const [attempt, setAttempt] = useState(0);
  const ask = useCallback(
    () => api.list(project.id, attempt > 0),
    [api, project.id, attempt],
  );
  const [result, setResult, reload, failed] = useAnswer<TicketList>(
    ask,
    isProblem,
  );
  useTicketNews(live, project.homeChannelId, reload);
  const moreTickets = {
    loading: attempt > 0 && !failed,
    problem: attempt > 0 && failed && !failed.ok ? failed.message : undefined,
    show: () => setAttempt((n) => n + 1),
  };
  return { result, setResult, reload, moreTickets };
}

export function OlderTickets({
  more,
  onShow,
  column,
}: {
  more: ReturnType<typeof useProjectTickets>["moreTickets"];
  onShow: () => void;
  column?: string;
}) {
  return (
    <>
      {more.problem && <Note kind="problem">{more.problem}</Note>}
      <Button
        aria-disabled={more.loading}
        onClick={() => {
          if (more.loading) return;
          onShow();
          more.show();
        }}
      >
        {more.loading
          ? "Loading older tickets…"
          : more.problem
            ? "Try again"
            : "Show older tickets"}
        {column && <span className="w-hidden-text"> in {column}</span>}
      </Button>
    </>
  );
}

/** The tickets of a project, kept up to date. Without "create", nobody can add one. */
export function ProjectTickets(props: InProject & { create?: Creation }) {
  const { base, project, api, live, create } = props;
  const { id } = project;
  const narrow = useNarrow();
  const { result, moreTickets } = useProjectTickets(api, project, live);
  const { labels } = useLabels(api, live, id);
  const [filter, setFilter] = useFilter(labels);
  const heading = useRef<HTMLHeadingElement>(null);
  const location = useLocation();
  const navigate = useNavigate();
  // Back restores the expanded list. Changing filters starts a fresh list.
  const limit: number = location.state?.ticketLimit ?? ticketsAtOnce;
  const list = useRef<HTMLUListElement>(null);
  const focusNext = useRef<number>(undefined);
  useEffect(() => {
    const index = focusNext.current;
    if (index === undefined || index >= limit) return;
    focusNext.current = undefined;
    list.current?.children[index]?.querySelector("a")?.focus();
  }, [limit]);
  const tickets = result?.ok ? result.tickets : [];
  const shown = sorted(
    tickets.filter((one) => matches(one, filter)),
    filter,
  );
  const older: Partial<Record<Status, number>> =
    (result?.ok && result.older) || {};
  const more = filter.status
    ? older[filter.status]
    : older.done || older.cancelled;
  return (
    <section>
      <h2 ref={heading} className="w-hidden-text">
        Tickets
      </h2>
      <div className="ticket-tools">
        {create && (
          <NewTicket
            base={base}
            project={project}
            live={live}
            labels={labels}
            {...create}
          />
        )}
        {tickets.length > 0 && (
          <TicketFilters
            filter={filter}
            onChange={setFilter}
            tickets={tickets}
            shown={shown.length}
            labels={labels}
            withStatus
          />
        )}
      </div>
      {!result && <Loading />}
      {result && !result.ok && (
        <CantShow title="The tickets can't be shown" message={result.message} />
      )}
      {result?.ok && tickets.length === 0 && !more && (
        <EmptyState
          align="left"
          title="No tickets yet"
          picture={<Scene name="empty-tray" size="small" />}
        >
          A ticket is one piece of work, with a thread to talk about it.
        </EmptyState>
      )}
      {tickets.length > 0 && shown.length === 0 && (
        <p className="ticket-number">No ticket fits these filters.</p>
      )}
      {shown.length > 0 && (
        <Card>
          <ul ref={list}>
            {shown.slice(0, limit).map((ticket) => (
              <li key={ticket.id}>
                <ListRow
                  href={addressOf(base, ticket)}
                  link={RowLink}
                  end={
                    <>
                      {ticket.assignee && (
                        <span className="ticket-assignee">
                          {ticket.assignee.kind === "agent" ? (
                            <AgentSign name={ticket.assignee.name} small />
                          ) : (
                            <PersonSign name={ticket.assignee.name} small />
                          )}
                          <span
                            className={narrow ? "w-hidden-text" : undefined}
                          >
                            {ticket.assignee.name}
                          </span>
                        </span>
                      )}
                      {ticket.blocked && <Blocked />}
                      {ticket.needsAttention && needsAttention}
                      {ticket.priority !== "none" && (
                        <Priority level={ticket.priority} />
                      )}
                      <StatusLabel status={ticket.status} />
                    </>
                  }
                >
                  <span>
                    <span className="ticket-number">
                      {nameOf(project, ticket)}
                    </span>{" "}
                    {titleOf(ticket)}{" "}
                    <LabelTags ticket={ticket} labels={labels} short />
                  </span>
                </ListRow>
              </li>
            ))}
          </ul>
        </Card>
      )}
      {shown.length > limit ? (
        <Button
          onClick={() => {
            focusNext.current = limit;
            navigate(location, {
              replace: true,
              state: { ...location.state, ticketLimit: limit + ticketsAtOnce },
            });
          }}
        >
          Show more
        </Button>
      ) : (
        !!more && (
          <OlderTickets
            more={moreTickets}
            onShow={() => focusOn(heading.current)}
          />
        )
      )}
    </section>
  );
}

export const isProblem = (result: TicketList) => !result.ok;
/** A ticket that isn't there is an answer too. So one that the person may not see any more goes away. */
export const isLoadProblem = (result: TicketResult) =>
  !result.ok && !result.missing;

/**
 * Loads again after a change, in one project or, without a home channel, in any. The channels decide
 * which tickets this person can see.
 */
export function useTicketNews(
  live: Live,
  home: string | undefined,
  reload: () => void,
) {
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "tickets" && home && news.home !== home) return;
        if (["tickets", "channels", "reload"].includes(news.kind)) reload();
      }),
    [live, home, reload],
  );
}

type Creation = { forms: NewTickets; assignees: Members["list"] };
type CreateProps = Omit<InProject, "api"> &
  Creation & { labels: TicketLabel[] | undefined };

/** What is typed and how a save ended is kept in "forms", so it's still there after a look at another page. */
function NewTicket(props: CreateProps) {
  const { forms, project } = props;
  const [open, setOpen] = useState(() => {
    // Open from the start if there is something in it that the person must still find.
    const { draft, busy, created } = forms.read(project.id);
    return (
      busy ||
      !!created ||
      draft.title !== "" ||
      draft.description !== "" ||
      hasChoices(draft)
    );
  });
  const place = useRef<HTMLDivElement>(null);
  /** The button and the form take each other's place, so the keyboard needs a new one. */
  function show(next: boolean) {
    flushSync(() => setOpen(next));
    place.current
      ?.querySelector<HTMLElement>(next ? "input" : "button")
      ?.focus();
  }
  return (
    <div ref={place}>
      {open ? (
        <CreateTicket {...props} onClose={() => show(false)} />
      ) : (
        <Button kind="main" aria-expanded={false} onClick={() => show(true)}>
          Create ticket
        </Button>
      )}
    </div>
  );
}

function CreateTicket(props: CreateProps & { onClose: () => void }) {
  const { base, project, forms, onClose } = props;
  const navigate = useNavigate();
  const { id } = project;
  const form = useSyncExternalStore(forms.subscribe, () => forms.read(id));
  const { draft, busy, problems, created } = form;
  const open = useRef(false);
  useEffect(() => {
    open.current = true;
    return () => {
      open.current = false;
    };
  }, []);
  async function submit(event: FormEvent) {
    event.preventDefault();
    const ticket = await forms.send(id);
    // Someone who left during a slow save stays where they are now.
    if (!ticket || !open.current) return;
    forms.seen(id);
    navigate(addressOf(base, ticket));
  }
  const link = created && (
    <Link to={addressOf(base, created.ticket)}>
      {nameOf(project, created.ticket)}
    </Link>
  );
  return (
    <form onSubmit={submit}>
      <h3>Create a ticket</h3>
      <Field
        label="Title"
        value={draft.title}
        onChange={(event) => forms.edit(id, "title", event.target.value)}
        problem={problems.title}
        autoComplete="off"
        required
      />
      <LongField
        label="Description"
        hint="You can leave this empty. The same formatting works as in messages."
        value={draft.description}
        onChange={(event) => forms.edit(id, "description", event.target.value)}
        problem={problems.description}
      />
      <More {...props} />
      {problems.other && <Note kind="problem">{problems.other}</Note>}
      {created?.older && (
        <Note kind="problem">
          {link} was created with{" "}
          {sameText(created.ticket.title, draft.title) &&
          sameText(created.ticket.description ?? "", draft.description)
            ? "different choices"
            : "an earlier version of this text"}
          . What you see here isn't saved. Creating it makes another ticket.
        </Note>
      )}
      <Buttons>
        <Button type="submit" kind="main" aria-disabled={busy}>
          {busy ? "Creating…" : "Create ticket"}
        </Button>
        {/* What was typed stays, and is there again when the form opens. */}
        <Button onClick={onClose}>Close</Button>
      </Buttons>
      <div aria-live="polite">
        {created && !created.older && (
          <Note kind="good">{link} was created.</Note>
        )}
      </div>
    </form>
  );
}

const memberProblem = (answer: MemberList) => !answer.ok;

function More({ forms, project, labels, live, assignees }: CreateProps) {
  const { id } = project;
  const { draft } = forms.read(id);
  const { assigneeId, priority = "none", labelIds = [] } = draft;
  const [expanded, setExpanded] = useState(false);
  const [answer, , reload] = useAnswer(assignees, memberProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["members", "channels", "reload"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  const people = answer?.ok ? answer.members : [];
  const note = personNotes(people);
  const person = people.find((one) => one.id === assigneeId);
  const missing = assigneeId && !person;
  const chosen = labels?.filter((one) => labelIds.includes(one.id));
  const gone = chosen && chosen.length < labelIds.length;
  const summary = [
    person?.name ?? (assigneeId && "Assignee"),
    priority !== "none" && priorityWords[priority],
    labelIds.length === 1
      ? (chosen?.[0]?.name ?? "1 label")
      : labelIds.length > 1 && `${labelIds.length} labels`,
  ]
    .filter(Boolean)
    .join(", ");
  return (
    <div className="ticket-more">
      <Disclosure
        name={summary ? `More · ${summary}` : "More"}
        onToggle={(event) => setExpanded(event.currentTarget.open)}
      >
        {expanded && (
          <>
            <div className="ticket-choices">
              <ChoiceField
                label="Assignee"
                value={assigneeId ?? ""}
                onChange={(event) =>
                  forms.choose(id, { assigneeId: event.target.value })
                }
              >
                <option value="">Nobody</option>
                {missing && (
                  <option disabled value={assigneeId}>
                    Unavailable
                  </option>
                )}
                {people.map((one) => (
                  <option key={one.id} value={one.id}>
                    {[one.name, note(one)].filter(Boolean).join(", ")}
                  </option>
                ))}
              </ChoiceField>
              <ChoiceField
                label="Priority"
                value={priority}
                onChange={(event) =>
                  forms.choose(id, {
                    priority: event.target.value as TicketPriority,
                  })
                }
              >
                {Object.entries(priorityWords).map(([value, word]) => (
                  <option key={value} value={value}>
                    {word}
                  </option>
                ))}
              </ChoiceField>
            </div>
            {answer && !answer.ok && (
              <Note kind="problem">{answer.message}</Note>
            )}
            {labels ? (
              <TagChoice
                name="Labels"
                all={labels}
                chosen={labelIds}
                onChange={(labelIds) => forms.choose(id, { labelIds })}
                empty="This project has no labels yet."
              />
            ) : (
              <Loading />
            )}
            {gone && (
              <Button
                onClick={() =>
                  forms.choose(id, { labelIds: chosen.map((one) => one.id) })
                }
              >
                Remove deleted labels
              </Button>
            )}
          </>
        )}
      </Disclosure>
      {missing && answer?.ok && (
        <Note kind="problem">
          This person can no longer see the ticket. Choose again under More.
        </Note>
      )}
      {gone && (
        <Note kind="problem">A label was deleted. Remove it under More.</Note>
      )}
    </div>
  );
}

export type TicketPageProps = {
  base: string;
  projects: ProjectList | undefined; // nothing until the first answer
  channels: Channel[];
  channelApi: Channels;
  onChannelSaved: (channel: Channel) => void;
  api: Tickets;
  linksApi: TicketLinks;
  edits: TicketEdits;
  agentApi: Agents;
  computerApi: Computers;
  members: Members;
  accountId: string;
  accountName: string;
  owner: boolean;
  messages: Messages;
  outbox: Outbox;
  live: Live;
  unread: Unread;
};

/** One ticket, with the thread where people talk about it. */
export function TicketPage({ projects, ...rest }: TicketPageProps) {
  const { projectId, ticketId } = useParams();
  if (!projects) return <Loading />;
  if (!projects.ok) return <LoadProblem message={projects.message} />;
  const project = projects.projects.find((one) => one.id === projectId);
  if (!project || !ticketId) return <TicketNotFound base={rest.base} />;
  // The key starts every ticket afresh, without the thread of the last one.
  return (
    <OpenTicket
      key={ticketId}
      id={ticketId}
      project={project}
      projects={projects.projects}
      {...rest}
    />
  );
}

type OpenProps = Omit<TicketPageProps, "projects"> & {
  id: string;
  project: Project;
  projects: Project[]; // all of them, because a linked ticket can be in any
  /** In the panel beside the board, which has the ticket's number as its title. */
  inPanel?: boolean;
};

const none: Run[] = [];

export function OpenTicket(props: OpenProps) {
  const { id, project, projects, api, linksApi, live, inPanel, ...rest } =
    props;
  const ask = useCallback(() => api.get(id), [api, id]);
  const [result, setResult, reload] = useAnswer<TicketResult>(
    ask,
    isLoadProblem,
    newer,
  );
  useTicketNews(live, project.homeChannelId, reload);
  const { base, channels, edits, members, agentApi, computerApi } = rest;
  const agents = useAgents(agentApi, live);
  const computers = useComputers(computerApi, live);
  const [work, setWork] = useState({ runs: none, reload: () => {} });
  const onRuns = useCallback(
    (runs: Run[], again: () => void) => setWork({ runs, reload: again }),
    [],
  );
  const show = (ticket: Ticket) =>
    setResult((old) => {
      const saved = { ok: true, ticket } as const;
      return old ? newer(old, saved) : saved;
    });
  const [change, asked] = useTicketQuestion(
    api,
    () => (result?.ok ? result.ticket : undefined),
    show,
  );
  if (!result) return <Loading />;
  if (!result.ok && !result.missing)
    return <LoadProblem message={result.message} />;
  if (!result.ok || result.ticket.projectId !== project.id)
    return <TicketNotFound base={base} />;
  const { ticket } = result;
  const runs = work.runs === none ? undefined : work.runs;
  async function send(changes: TicketChanges) {
    const saved = await change(ticket, changes, runs);
    if (saved.ok) show(saved.ticket);
    else reload(); // the ticket may be gone, or not what the page shows
    return saved;
  }
  const name = nameOf(project, ticket);
  const channel = channels.find((one) => one.id === ticket.channelId);
  const home = channels.find((one) => one.id === project.homeChannelId);
  const readOnly = home?.archived === true;
  return (
    <div className="ticket">
      <title>{`${name} ${titleOf(ticket)} – Workngn`}</title>
      <div className="projects">
        <TicketTexts
          ticket={ticket}
          edits={edits}
          readOnly={readOnly}
          onSaved={show}
          onRefused={reload}
          middle={
            <>
              {ticket.blocked && (
                <p>
                  <Blocked />
                </p>
              )}
              <Card>
                {readOnly ? (
                  <>
                    <Fact name="Status">
                      <StatusLabel status={ticket.status} />
                    </Fact>
                    <TicketFacts ticket={ticket} />
                  </>
                ) : (
                  <TicketChoices
                    question={
                      asked && <TicketQuestion asked={asked} name={name} />
                    }
                    ticket={ticket}
                    send={send}
                    agents={usableAgents(agents, rest.accountId)}
                    hasOtherAgents={
                      usableAgents(agents, rest.accountId).length <
                      agents.filter((one) => !one.archived).length
                    }
                    members={members}
                    live={live}
                  />
                )}
                <TicketLabels
                  ticket={ticket}
                  send={send}
                  api={api}
                  live={live}
                  readOnly={readOnly}
                />
                <Fact name="Created">
                  {dateFormat.format(new Date(ticket.createdAt))} by{" "}
                  {ticket.madeBy ? (
                    <Maker ticket={ticket} base={base} />
                  ) : (
                    ticket.creator.name
                  )}
                </Fact>
              </Card>
            </>
          }
        >
          {!inPanel && (
            <p>
              <Link to={`${base}/p/${project.id}`}>{project.name}</Link>{" "}
              <span className="ticket-number">{name}</span>
            </p>
          )}
        </TicketTexts>
        {!readOnly && (
          <TicketSuggestions
            acceptMove={(status, accept) =>
              change(ticket, { status }, runs, accept)
            }
            ticketId={id}
            status={ticket.status}
            runs={work.runs}
            base={base}
            home={project.homeChannelId}
            api={api}
            live={live}
            onTicket={show}
            onRefused={reload}
          />
        )}
        <TicketRuns
          ticketId={id}
          address={addressOf(base, ticket)}
          status={ticket.status}
          retry={
            ticket.needsAttention && !readOnly
              ? () => send({ status: "todo" })
              : undefined
          }
          name={name}
          base={base}
          home={project.homeChannelId}
          agents={agents}
          computers={computers}
          accountId={rest.accountId}
          api={api}
          live={live}
          onRuns={onRuns}
        />
        <LinkSection
          base={base}
          ticket={ticket}
          projects={projects}
          api={linksApi}
          create={api.create}
          live={live}
          readOnly={readOnly}
        />
        <TicketHistorySection ticket={ticket} api={api} />
      </div>
      {channel && (
        <ThreadAnswersContext
          value={{
            ...work,
            onChange: work.reload,
            agents,
            accountId: rest.accountId,
            api,
          }}
        >
          <TicketThread
            ticket={ticket}
            channel={channel}
            live={live}
            name={name}
            {...rest}
          />
        </ThreadAnswersContext>
      )}
    </div>
  );
}

const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: "medium" });

type ThreadProps = Omit<
  OpenProps,
  | "id"
  | "project"
  | "projects"
  | "api"
  | "linksApi"
  | "edits"
  | "members"
  | "agentApi"
  | "computerApi"
  | "base"
  | "channels"
  | "inPanel"
> & { ticket: Ticket; channel: Channel; name: string };

/**
 * The thread has its own height and scrolls by itself, so that it can start at the newest reply.
 * The frame has the classes of SidePanel. That part always has a button to close it, which makes
 * no sense here, and it doesn't say which part scrolls.
 */
function TicketThread(props: ThreadProps) {
  const { ticket, channel, channelApi, onChannelSaved, outbox } = props;
  const [box, setBox] = useState<HTMLElement | null>(null);
  const [followPlace, setFollowPlace] = useState<HTMLElement | null>(null);
  const { threadId } = ticket;
  const place = { channelId: channel.id, threadId };
  const save = (result: Extract<ChannelResult, { ok: true }>) =>
    onChannelSaved(result.channel);
  return (
    <section
      className="ticket-thread w-panel"
      aria-label={`Thread of ${props.name}`}
    >
      <header className="w-panel-head">
        <h2 className="w-panel-title">Thread in #{channel.name}</h2>
        <div className="w-panel-actions">
          <div className="follow-place" ref={setFollowPlace} />
        </div>
      </header>
      <div className="w-panel-body" ref={setBox}>
        {box && (
          <ThreadMessages
            channelId={channel.id}
            threadId={threadId}
            accountId={props.accountId}
            accountName={props.accountName}
            owner={props.owner}
            readOnly={channel.archived}
            canWrite={channel.joined && !channel.archived}
            api={props.messages}
            outbox={outbox}
            live={props.live}
            unread={props.unread}
            box={box}
            followPlace={followPlace}
            empty={channel.archived ? undefined : whoReads(channel)}
          >
            {channel.archived ? (
              <CannotReply place={place} outbox={outbox}>
                <p>This channel is archived, so nobody can reply.</p>
              </CannotReply>
            ) : channel.joined ? (
              <WriteBox place={place} label="Reply" outbox={outbox} />
            ) : (
              <CannotReply place={place} outbox={outbox}>
                <p>Join #{channel.name} to reply.</p>
                <SendButton
                  kind="main"
                  send={() => channelApi.join(channel.id)}
                  onDone={save}
                >
                  Join channel
                </SendButton>
              </CannotReply>
            )}
          </ThreadMessages>
        )}
      </div>
    </section>
  );
}

export function TicketNotFound({ base }: { base: string }) {
  return (
    <div className="projects">
      <title>Ticket not found – Workngn</title>
      <h1>This ticket doesn't exist</h1>
      <p>
        <Link to={`${base}/projects`}>See all projects</Link>
      </p>
    </div>
  );
}

export function LoadProblem({ message }: { message: string }) {
  return (
    <div className="projects">
      <CantShow title="The ticket can't be shown" message={message} />
    </div>
  );
}

/** Such as "Claude, in run 2 of APP-12, started by Ana", for a ticket that an agent made. */
export function Maker({ ticket, base }: { ticket: Ticket; base: string }) {
  const { madeBy, creator, projectId } = ticket;
  if (!madeBy) return null;
  const { agent, run } = madeBy;
  return (
    <>
      {agent.name} <AgentWord />
      {run && (
        <>
          , in{" "}
          <Link to={`${base}/${placeOfRun({ ...run, projectId })}`}>
            run {run.number} of {run.ticketName}
          </Link>
        </>
      )}
      , started by {creator.name}
    </>
  );
}
