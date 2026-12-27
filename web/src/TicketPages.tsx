import {
  type FormEvent,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { flushSync } from "react-dom";
import { Link, useLocation, useNavigate, useParams } from "react-router";
import { TicketRunContext } from "./AgentText";
import { type Agents, defaultFirst, usableAgents } from "./agents";
import { putTicket } from "./board";
import { CannotReply } from "./CannotReply";
import { TicketCopy } from "./CopyLink";
import type { Channel, ChannelResult, Channels } from "./channels";
import type { Computers } from "./computers";
import { departedOwner } from "./confirmationWords";
import {
  AgentSign,
  AgentWord,
  Blocked,
  Button,
  Buttons,
  Card,
  EmptyState,
  Fact,
  Field,
  type IconName,
  Label,
  type LabelKind,
  ListRow,
  LongField,
  Note,
  nameInList,
  PersonSign,
  Priority,
  type RowLinkProps,
  RunState,
  Scene,
  SendButton,
} from "./design";
import { focusOn } from "./focus";
import { LinkSection } from "./LinkSection";
import type { TicketLabel } from "./labels";
import { messagePath, ticketAddress } from "./links";
import type { Live } from "./live";
import { localFormat } from "./localTime";
import type { Members } from "./members";
import type { Messages } from "./messages";
import { CantShow, Loading, loadProblem } from "./NotLoaded";
import { hasChoices, type NewTickets } from "./newTickets";
import { offlineTicket } from "./offlineAgent";
import type { Outbox } from "./outbox";
import { PerhapsPrivate } from "./PerhapsPrivate";
import type { ChannelPeopleApi } from "./people";
import type { Project, ProjectList } from "./projects";
import { type Owner, remembered } from "./remembered";
import { placeOfRun } from "./runWords";
import { TicketQuestion, useTicketQuestion } from "./StartQuestion";
import { hint } from "./shortcuts";
import { ThreadMessages } from "./Thread";
import { ThreadAnswersContext } from "./ThreadAnswers";
import {
  TicketChoices,
  TicketFacts,
  TicketHistorySection,
  TicketTexts,
} from "./TicketFields";
import { TicketFilters, ticketsAtOnce, useFilter } from "./TicketFilters";
import { TicketHandoff } from "./TicketHandoff";
import { LabelTags, TicketLabels, useLabels } from "./TicketLabels";
import { useAssignees } from "./TicketMore";
import { TicketRuns, useAgentList, useComputerList } from "./TicketRuns";
import { TicketSuggestions } from "./TicketSuggestions";
import type { TicketEdits } from "./ticketEdits";
import { isFiltered, listRows, matches } from "./ticketFilter";
import type { TicketLinks } from "./ticketLinks";
import { step, type TicketOrder } from "./ticketOrder";
import {
  type MyRunList,
  newer,
  type Run,
  type Status,
  sameText,
  type Ticket,
  type TicketChanges,
  type TicketList,
  type TicketResult,
  type Tickets,
} from "./tickets";
import {
  addressOf,
  assigneeWords,
  lacksWorker,
  statusWords,
  ticketNumber,
  ticketPath,
  titleOf,
  whoReads,
} from "./ticketWords";
import type { Unread } from "./unread";
import { useAlone } from "./useAlone";
import { useAnswer } from "./useAnswer";
import { useKept } from "./useKept";
import { useReturnToRow, useSavedList } from "./useListPlace";
import { useWorkspaceIds } from "./useMemberIds";
import { useNarrow } from "./useNarrow";
import { useRowFocus } from "./useRowFocus";
import { WorkspaceTitle } from "./WorkspaceTitle";
import { WriteBox } from "./WriteBox";
import "./projects.css";
import { More } from "./TicketMore";
import { TicketRowEditor } from "./TicketRowEditor";
import "./tickets.css";

export type InProject = Owner & {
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

export { addressOf };
export const nameOf = (project: Project, ticket: Ticket) =>
  ticketNumber(project.prefix, ticket.number);
const noRuns = (result: MyRunList) => !result.ok;

/** Keep the recent tickets in place while asking for the rest. */
export function useProjectTickets(
  api: Tickets,
  project: Project,
  live: Live,
  older = false,
) {
  const [attempt, setAttempt] = useState(older ? 1 : 0);
  const ask = useCallback(
    () => api.list(project.id, attempt > 0),
    [api, project.id, attempt],
  );
  const needs = useCallback(
    (list: TicketList) =>
      list.ok
        ? [
            project.id,
            project.homeChannelId,
            ...new Set(list.tickets.map((one) => one.channelId)),
          ]
        : undefined,
    [project.id, project.homeChannelId],
  );
  const [result, setResult, reload, failed] = useAnswer<TicketList>(
    ask,
    isProblem,
    undefined,
    undefined,
    useKept(`tickets/${project.id}`, needs),
  );
  useTicketNews(live, project.homeChannelId, reload);
  // The ticket has no question text. Use the same personal list as My work.
  const [mine, , refresh] = useAnswer<MyRunList>(api.myRuns, noRuns);
  useTicketNews(live, project.homeChannelId, refresh);
  const questions = new Set(
    mine?.ok
      ? mine.runs
          .filter((run) => run.question !== undefined)
          .map((run) => run.ticket.id)
      : [],
  );
  function runMark(ticket: Ticket) {
    if (ticket.needsAttention) return needsAttention;
    if (ticket.awaitingDecision)
      return (
        <Label kind="needs-you" icon="needs-you">
          Waits for a decision
        </Label>
      );
    if (ticket.status === "in_progress" && questions.has(ticket.id))
      return <RunState state="needs-you" />;
    return null;
  }
  const moreTickets = {
    older: attempt > 0,
    loading: attempt > 0 && !failed,
    problem: attempt > 0 && failed && !failed.ok ? failed.message : undefined,
    show: () => setAttempt((n) => n + 1),
  };
  return {
    result,
    setResult,
    reload,
    moreTickets,
    runMark,
    runProblem: loadProblem("The runs that wait for you", mine, refresh),
  };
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

function ProjectTicketLink({ href, ...rest }: RowLinkProps) {
  return <Link to={href} data-list-row={href.split("/").at(-1)} {...rest} />;
}

/** The tickets of a project, kept up to date. Without "create", nobody can add one. */
export function ProjectTickets(props: InProject & { create?: Creation }) {
  const { base, project, api, live, create } = props;
  const { id } = project;
  const narrow = useNarrow();
  const [place, keep] = useSavedList(props);
  const { result, setResult, reload, moreTickets, runMark, runProblem } =
    useProjectTickets(api, project, live, place?.older);
  const { labels, labelProblem } = useLabels(api, live, id);
  const [filter, setFilter] = useFilter(labels);
  const location = useLocation();
  const navigate = useNavigate();
  // Back restores the expanded list. Changing filters starts a fresh list.
  const depth: number =
    location.state?.ticketLimit ?? place?.limit ?? ticketsAtOnce;
  const tickets = result?.ok ? result.tickets : [];
  const [open, setOpen] = useState<{ id: string; index: number }>();
  const [notice, setNotice] = useState("");
  const {
    rows: shown,
    ordered,
    pinned,
  } = listRows(tickets, filter, create && open);
  useEffect(() => {
    if (open && !pinned) setOpen(undefined);
  }, [open, pinned]);
  // Next can reach beyond the last batch that was drawn.
  const position = place
    ? Math.max(
        place.index ?? 0,
        shown.findIndex(({ id }) => id === place.row),
      )
    : -1;
  const limit = Math.max(
    depth,
    Math.ceil((position + 1) / ticketsAtOnce) * ticketsAtOnce,
  );
  function leftList(id: string) {
    const ticket = tickets.find((one) => one.id === id);
    if (ticket && !matches(ticket, { ...filter, status: "" }))
      return setNotice(`Your filters hide ${nameOf(project, ticket)}.`);
    setNotice(
      ticket
        ? `${nameOf(project, ticket)} is in ${statusWords[ticket.status]} and no longer appears in this list.`
        : "The ticket is no longer in this list.",
    );
  }
  useReturnToRow(place, !!result, leftList);
  const { heading, rowRef } = useRowFocus(
    shown.slice(0, limit).map((ticket) => ticket.id),
    (row) => row.querySelector("a")?.focus(),
    leftList,
  );
  const list = useRef<HTMLUListElement>(null);
  const focusNext = useRef<number>(undefined);
  useEffect(() => {
    const index = focusNext.current;
    if (index === undefined || index >= limit) return;
    focusNext.current = undefined;
    list.current?.children[index]?.querySelector("a")?.focus();
  }, [limit]);

  function toggle(ticket: Ticket, index: number) {
    const closing = ticket.id === open?.id;
    let target = index;
    let news = "";
    if (pinned && pinned.position !== pinned.index) {
      const name = nameOf(project, pinned.ticket);
      news =
        pinned.position < 0
          ? `${name} no longer fits the filters.`
          : `${name} moved in the list.`;
      if (closing) target += index + 1 < Math.min(shown.length, limit) ? 1 : -1;
    }
    // The same row can have another index once the fields close.
    const row = list.current?.children[target];
    flushSync(() => {
      setNotice(news);
      setOpen(
        closing
          ? undefined
          : {
              id: ticket.id,
              index: Math.min(ordered.indexOf(ticket), limit - 1),
            },
      );
    });
    const focus = row?.querySelector(closing ? "button" : "select");
    if (focus?.isConnected) focus.focus();
    else focusOn(heading.current);
  }

  const show = (ticket: Ticket) =>
    setResult((old) =>
      old?.ok ? { ...old, tickets: putTicket(old.tickets, ticket) } : old,
    );
  const older: Partial<Record<Status, number>> =
    (result?.ok && result.older) || {};
  const anyOlder = !!(older.done || older.cancelled);
  const more = filter.status ? older[filter.status] : anyOlder;
  return (
    <section>
      <h2 ref={heading} className="w-hidden-text">
        Tickets
      </h2>
      {runProblem}
      {labelProblem}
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
        {(tickets.length > 0 || (anyOlder && isFiltered(filter))) && (
          <TicketFilters
            filter={filter}
            onChange={(next) => {
              setOpen(undefined);
              setFilter(next);
            }}
            tickets={tickets}
            shown={shown.length}
            labels={labels}
            withStatus
          />
        )}
      </div>
      <span className="w-hidden-text" role="status">
        {notice}
      </span>
      {!result && <Loading />}
      {result && !result.ok && (
        <CantShow title="The tickets can't be shown" message={result.message} />
      )}
      {result?.ok && tickets.length === 0 && !anyOlder && (
        <EmptyState
          align="left"
          title="No tickets yet"
          picture={<Scene name="empty-tray" size="small" />}
        >
          A ticket is one piece of work, with a thread to talk about it.
        </EmptyState>
      )}
      {shown.length > 0 && (
        <Card>
          <ul
            ref={list}
            onClickCapture={keep({
              rows: shown,
              older: moreTickets.older,
              limit,
            })}
          >
            {shown.slice(0, limit).map((ticket, index) => (
              <li key={ticket.id} ref={rowRef(ticket.id)}>
                <TicketRowEditor
                  ticket={ticket}
                  name={nameOf(project, ticket)}
                  api={api}
                  live={live}
                  show={show}
                  reload={reload}
                  assignees={create?.assignees}
                  open={ticket.id === open?.id}
                  toggle={() => toggle(ticket, index)}
                  agentLink={
                    <ProjectTicketLink
                      className=""
                      href={addressOf(base, ticket)}
                    >
                      Open {nameOf(project, ticket)} to change the status or
                      assignee
                    </ProjectTicketLink>
                  }
                >
                  <ListRow
                    href={addressOf(base, ticket)}
                    link={ProjectTicketLink}
                    end={
                      <>
                        {!ticket.assignee && (
                          <span className="ticket-nobody">Nobody</span>
                        )}
                        {ticket.assignee && (
                          <span className="ticket-assignee">
                            {ticket.assignee.kind === "agent" ? (
                              <AgentSign
                                name={ticket.assignee.name}
                                small
                                hiddenWord
                              />
                            ) : (
                              <PersonSign name={ticket.assignee.name} small />
                            )}
                            <span
                              className={
                                narrow && !lacksWorker(ticket)
                                  ? "w-hidden-text"
                                  : undefined
                              }
                            >
                              {assigneeWords(ticket)}
                            </span>
                          </span>
                        )}
                        {ticket.blocked && <Blocked />}
                        {runMark(ticket)}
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
                      <bdi>{titleOf(ticket)}</bdi>{" "}
                      <LabelTags
                        ticket={ticket}
                        labels={labels}
                        short={runMark(ticket) ? "marked" : true}
                      />
                    </span>
                  </ListRow>
                </TicketRowEditor>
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
 * which tickets this person can see, and the members and agents whether an assignee is still there.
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
        if (
          ["tickets", "channels", "members", "agents", "reload"].includes(
            news.kind,
          )
        )
          reload();
      }),
    [live, home, reload],
  );
}

type Creation = { forms: NewTickets; assignees: Members["list"] };
type CreateProps = Omit<InProject, "api" | keyof Owner> &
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
        <Button
          kind="main"
          {...hint("create")}
          aria-expanded={false}
          onClick={() => show(true)}
        >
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
        data-shortcut="create" // the button is gone while this is open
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
      <More
        {...props}
        draft={draft}
        choose={(part) => forms.choose(id, part)}
      />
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

export type TicketPageProps = {
  workspaceId: string;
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
  inside: ChannelPeopleApi["list"];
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

function orderAddress(
  next: TicketOrder,
  base: string,
  path: string,
  suffix: string,
) {
  const projectId = next.projects?.[next.row];
  return projectId
    ? `${base}/${ticketPath(projectId, next.row)}`
    : path + next.row + suffix;
}

/** Both history entries point at the same place. Only the ticket entry changes as we go. */
function useTicketOrder(props: OpenProps, result: TicketResult | undefined) {
  const { accountId, workspaceId, id, project, base } = props;
  const { state, search } = useLocation();
  const key = state?.ticketList;
  const navigate = useNavigate();
  const order = useMemo(() => {
    if (!key) return;
    const saved = remembered.page(
      { accountId, workspaceId },
      key,
    ) as TicketOrder | null;
    if (!Array.isArray(saved?.ids)) return;
    const visible = new Set(props.projects.map((one) => one.id));
    const ids = saved.projects
      ? saved.ids.filter(
          (row) => row === id || visible.has(saved.projects?.[row] ?? ""),
        )
      : saved.ids;
    const index = ids.indexOf(id);
    if (index >= 0) return { ...saved, ids, index, row: id };
  }, [accountId, workspaceId, key, id, props.projects]);
  const outside =
    order?.projects &&
    order.read !== id &&
    result?.ok &&
    (result.ticket.status === "done" ||
      result.ticket.status === "cancelled" ||
      result.ticket.assignee?.id !== accountId);
  const loaded = result?.ok && !outside;
  const missing = result && !result.ok && result.missing;
  // A ticket that goes away while somebody reads or writes in it stays put. Otherwise their next words would land in another one.
  const [seen, setSeen] = useState(false);
  if (loaded && !seen) setSeen(true);
  const path = `${base}/p/${project.id}`;
  const ticketPath = props.inPanel ? `${path}/board/t/` : `${path}/t/`;
  const suffix = props.inPanel ? search : "";
  const fromBoard = state?.fromBoard;
  const direction = state?.direction === -1 ? -1 : 1;
  const skip = order && (missing || outside) && !seen && order.ids.length > 1;
  useEffect(() => {
    if (!order) return;
    if (skip) {
      const next = step(order, direction, true);
      if (!next) return;
      remembered.savePage({ accountId, workspaceId }, next, key);
      navigate(orderAddress(next, base, ticketPath, suffix), {
        replace: true,
        state: { ticketList: key, direction, fromBoard },
      });
    } else if (loaded) {
      const now = order.projects ? { ...order, read: id } : order;
      remembered.savePage({ accountId, workspaceId }, now, key);
    }
  }, [
    id,
    order,
    loaded,
    skip,
    accountId,
    workspaceId,
    key,
    direction,
    navigate,
    ticketPath,
    base,
    suffix,
    fromBoard,
  ]);
  function link(direction: 1 | -1) {
    const next = order && step(order, direction);
    return (
      next && (
        <Link
          replace
          to={orderAddress(next, base, ticketPath, suffix)}
          state={{ ticketList: key, direction, fromBoard }}
        >
          {direction === 1 ? "Next ticket" : "Previous ticket"}
        </Link>
      )
    );
  }
  return {
    skip,
    projectLink: order?.projects ? (
      <>
        <Link
          className="work-return"
          to={`${base}/my-work${order.search ?? ""}`}
          state={{ listPlace: key }}
        >
          My work
        </Link>
        <span aria-hidden="true"> / </span>
        <Link to={path}>{project.name}</Link>
      </>
    ) : (
      <Link
        to={path + (order?.search ?? "")}
        state={order ? { listPlace: key } : undefined}
      >
        {project.name}
      </Link>
    ),
    navigation: order && (
      <nav className="ticket-order" aria-label="Tickets">
        {link(-1)}
        <span id="ticket-position">
          {order.column && `${statusWords[order.column]}, `}
          {order.index + 1} of {order.ids.length}
        </span>
        {link(1)}
      </nav>
    ),
  };
}

const none: Run[] = [];

export function OpenTicket(props: OpenProps) {
  const { id, project, projects, api, linksApi, live, inPanel, ...rest } =
    props;
  const ask = useCallback(() => api.get(id), [api, id]);
  const needs = useCallback(
    (one: TicketResult) =>
      one.ok
        ? [project.id, project.homeChannelId, one.ticket.channelId]
        : undefined,
    [project.id, project.homeChannelId],
  );
  const [result, setResult, reload] = useAnswer<TicketResult>(
    ask,
    isLoadProblem,
    newer,
    undefined,
    useKept(`ticket/${id}`, needs),
  );
  useTicketNews(live, project.homeChannelId, reload);
  const { base, channels, edits, members, agentApi, computerApi } = rest;
  const assignees = useAssignees(
    members,
    rest.inside,
    project.homeChannelId,
    channels.find((one) => one.id === project.homeChannelId)?.private,
  );
  const { agents, defaultId, agentProblem } = useAgentList(agentApi, live);
  const { computers, computerProblem } = useComputerList(computerApi, live);
  const [work, setWork] = useState({ runs: none, reload: () => {} });
  const onRuns = useCallback(
    (runs: Run[] | undefined, again: () => void) =>
      setWork({ runs: runs ?? none, reload: again }),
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
  const { skip, projectLink, navigation } = useTicketOrder(props, result);
  const usable = defaultFirst(usableAgents(agents, rest.accountId), defaultId);
  const assigned = result?.ok ? result.ticket.assignee : undefined;
  const archived =
    assigned?.kind === "agent" &&
    agents.find((one) => one.id === assigned.id && one.archived);
  const present = useWorkspaceIds(members, live, !!archived);
  const departure =
    archived && departedOwner("ticket", archived.ownerId, present);
  if (!result || skip) return <Loading />;
  if (!result.ok && !result.missing)
    return <LoadProblem message={result.message} />;
  if (!result.ok || result.ticket.projectId !== project.id)
    return <TicketNotFound base={base} />;
  const { ticket } = result;
  const away = offlineTicket(ticket, agents);
  const runs = work.runs === none ? undefined : work.runs;
  async function send(changes: TicketChanges) {
    const saved = await change(ticket, changes, runs);
    if (saved.ok) show(saved.ticket);
    else {
      reload(); // the ticket may be gone, or not what the page shows
      if (saved.decision) work.reload();
    }
    return saved;
  }
  const name = nameOf(project, ticket);
  const channel = channels.find((one) => one.id === ticket.channelId);
  const home = channels.find((one) => one.id === project.homeChannelId);
  const readOnly = home?.archived === true;
  return (
    <div className="ticket">
      <WorkspaceTitle>{`${name} ${nameInList(titleOf(ticket))}`}</WorkspaceTitle>
      <div className="projects">
        <TicketTexts
          navigation={navigation}
          ticket={ticket}
          edits={edits}
          readOnly={readOnly}
          onSaved={show}
          onRefused={reload}
          middle={
            <>
              {agentProblem}
              {computerProblem}
              {away && <p>{away}</p>}
              {departure && <p>{departure}</p>}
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
                    accountId={rest.accountId}
                    question={
                      asked && (
                        <TicketQuestion
                          asked={asked}
                          name={name}
                          agents={usable}
                          computers={computers}
                        />
                      )
                    }
                    ticket={ticket}
                    send={send}
                    latest={{ get: ask, show }}
                    agents={usable}
                    defaultId={defaultId}
                    hasOtherAgents={
                      usable.length <
                      agents.filter((one) => !one.archived).length
                    }
                    assignees={assignees}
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
                  {localFormat("date").format(new Date(ticket.createdAt))} by{" "}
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
            <div className="ticket-top">
              <p>
                {projectLink} <span className="ticket-number">{name}</span>
              </p>
              <TicketCopy
                number={name}
                title={ticket.title}
                link={ticketAddress(base, project.id, id)}
              />
            </div>
          )}
        </TicketTexts>
        <TicketHandoff
          key={ticket.id}
          number={name}
          title={ticket.title}
          description={ticket.description}
        />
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
        <TicketRunContext value={work.runs}>
          <TicketRuns
            readOnly={readOnly}
            ticketId={id}
            projectId={project.id}
            channelId={ticket.channelId}
            address={addressOf(base, ticket)}
            status={ticket.status}
            assignee={ticket.assignee?.id}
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
        </TicketRunContext>
        <LinkSection
          base={base}
          ticket={ticket}
          projects={projects}
          api={linksApi}
          waitingRuns={api.runs}
          name={name}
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
            agents: readOnly ? [] : agents,
            accountId: rest.accountId,
            api,
            address: addressOf(base, ticket),
            status: ticket.status,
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
  | "channels"
  | "inPanel"
> & { ticket: Ticket; channel: Channel; name: string };

/**
 * The thread has its own height and scrolls by itself, so that it can start at the newest reply.
 * The frame has the classes of SidePanel. That part always has a button to close it, which makes
 * no sense here, and it doesn't say which part scrolls.
 */
export function TicketThread(props: ThreadProps) {
  const alone = useAlone();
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
        <h2 className="w-panel-title">
          <Link
            to={`${props.base}/${messagePath(channel.id, { id: threadId })}`}
          >
            Thread in #{channel.name}
          </Link>
        </h2>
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
            empty={channel.archived ? undefined : whoReads(channel, alone)}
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
      <WorkspaceTitle>Ticket not found</WorkspaceTitle>
      <h1>This ticket doesn't exist</h1>
      <PerhapsPrivate what="a ticket" />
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
