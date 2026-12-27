import {
  type FormEvent,
  type KeyboardEvent,
  type ReactNode,
  type Ref,
  useCallback,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";
import type { ChosenService } from "./ai";
import type { Channel } from "./channels";
import { Discard } from "./Discard";
import {
  Button,
  Buttons,
  ChoiceField,
  Field,
  LongField,
  Note,
  Question,
} from "./design";
import type { Live } from "./live";
import type { Members } from "./members";
import { newId, type Thread } from "./messages";
import { tooLong } from "./newTickets";
import type { ChannelPeopleApi } from "./people";
import type { Project, ProjectList } from "./projects";
import { countOf, messagesWord } from "./summaries";
import { EscapeStaysHere } from "./ThreadSummary";
import { useLabels } from "./TicketLabels";
import { More, useAssignees } from "./TicketMore";
import {
  inProject,
  nameOf,
  type ThreadDrafts,
  type Unfinished,
} from "./threadDrafts";
import {
  fittingProjects,
  likelyProject,
  takesTickets,
  titleFrom,
} from "./threadTickets";
import {
  type Choices,
  sameText,
  type ThreadPlace,
  type ThreadTicketResult,
  type Ticket,
  type Tickets,
} from "./tickets";
import {
  assigneeWords,
  statusWords,
  ticketNumber,
  ticketPath,
  titleOf,
} from "./ticketWords";
import { useAnswer } from "./useAnswer";
import "./threadTicket.css";

type Props = {
  base: string; // the workspace's address, such as "/w/123"
  thread: ThreadPlace;
  loaded: Thread | undefined; // nothing until the thread is loaded
  projects: ProjectList | undefined; // the same
  channels: Channel[];
  members: Members;
  inside: ChannelPeopleApi["list"];
  api: Tickets;
  live: Live;
  /** What was started for each thread, also while another page is open. */
  drafts: ThreadDrafts;
  /** The AI service that can write a draft. Missing if drafts are off. */
  service: ChosenService | undefined;
  /** Asks again which service it is. */
  onStale: () => void;
};
/** What a page needs to offer tickets for its threads. */
export type TicketHelp = Pick<
  Props,
  | "projects"
  | "channels"
  | "members"
  | "inside"
  | "api"
  | "drafts"
  | "service"
  | "onStale"
>;

const isProblem = (result: ThreadTicketResult) => !result.ok;

function savedText(ticket: Ticket | undefined, draft: Unfinished) {
  return (
    ticket?.id === draft.id &&
    sameText(ticket.title, draft.title) &&
    sameText(ticket.description ?? "", draft.drafted?.description ?? "")
  );
}

/**
 * The ticket of a thread, or a way to create one, for the top of its panel. What there is
 * nothing to show for is missing, so that the panel leaves out the place for it.
 */
export function useThreadTicket(props: Props): {
  /** For the row with the title. */
  button?: ReactNode;
  /** What stands under it: the ticket, the form to create one, or the way to a draft. */
  ticket?: ReactNode;
  /** Opens the form, if there is no ticket yet. */
  start?: () => void;
  /** The ticket's ID, if this person can see it. */
  ticketId?: string;
} {
  const { base, loaded, api, live, drafts, service, onStale } = props;
  const first = loaded?.first;
  const projects = props.projects?.ok ? props.projects.projects : undefined;
  const { channelId, messageId } = props.thread;
  const from = props.channels.find((channel) => channel.id === channelId);
  // fittingProjects allows only two public channels or the very same private one.
  const assignees = useAssignees(
    props.members,
    props.inside,
    channelId,
    from?.private,
  );
  const ask = useCallback(
    () => api.ofThread({ channelId, messageId }),
    [api, channelId, messageId],
  );
  const [result, setResult, reload] = useAnswer<ThreadTicketResult>(
    ask,
    isProblem,
  );
  useEffect(
    () =>
      live.subscribe((news) => {
        if (
          ["tickets", "channels", "members", "back", "reload"].includes(
            news.kind,
          )
        )
          reload();
      }),
    [live, reload],
  );
  const kept = useSyncExternalStore(drafts.subscribe, () =>
    drafts.ticket(messageId),
  );
  const view = useSyncExternalStore(drafts.subscribe, () =>
    drafts.of(messageId),
  );
  const warning = useSyncExternalStore(drafts.subscribe, () =>
    drafts.warning(messageId),
  );
  const [open, setOpen] = useState(false);
  const [wanted, setWanted] = useState<ChosenService>(); // the question about it is open
  const draftButton = useRef<HTMLButtonElement>(null);
  // A draft opens by itself, also if it came while another page was open.
  useEffect(() => {
    if (!view.arrived) return;
    setOpen(true);
    drafts.seen(messageId);
  }, [view.arrived, drafts, messageId]);
  // The company may have changed, and this page not have heard of it.
  useEffect(() => {
    if (view.problem) onStale();
  }, [view.problem, onStale]);
  const button = useRef<HTMLButtonElement>(null);
  const link = useRef<HTMLAnchorElement>(null);
  const returning = useRef(false);
  // Whoever used the form with the keyboard goes on from what takes its place.
  useEffect(() => {
    if (open) link.current?.focus(); // only there if no project fits
    if (open || !returning.current) return;
    returning.current = false;
    (link.current ?? button.current)?.focus();
  }, [open]);
  const close = () => {
    returning.current = true;
    setOpen(false);
  };

  /** What somebody wrote or paid for, once it can't become a ticket any more. */
  const onlyToCopy = (kept: Unfinished, why: string) => (
    <div className="thread-ticket">
      <Note kind="problem">{why}</Note>
      <Field label="Title" readOnly value={kept.title} />
      {kept.drafted && (
        <LongField
          label="Description"
          readOnly
          rows={8}
          value={kept.drafted.description}
        />
      )}
      <Discard
        label="Discard draft"
        question="Discard your ticket draft?"
        keep="Keep draft"
        onDiscard={() => drafts.forget(messageId)}
      />
    </div>
  );

  // Without an answer there's nothing to offer. The thread itself says if the server is away.
  if (!result?.ok) return {};
  if (result.taken) {
    const { ticket } = result;
    const project = projects?.find((one) => one.id === ticket?.projectId);
    const line = ticket ? (
      <p className="thread-ticket">
        Ticket:{" "}
        <Link
          ref={link}
          to={`${base}/${ticketPath(ticket.projectId, ticket.id)}`}
        >
          {project && `${ticketNumber(project.prefix, ticket.number)} `}
          <bdi>{titleOf(ticket)}</bdi>
        </Link>
        {`, ${statusWords[ticket.status]}`}
        {ticket.assignee && (
          <>
            , <bdi>{assigneeWords(ticket)}</bdi>
          </>
        )}
      </p>
    ) : (
      <p className="thread-ticket">This thread already has a ticket.</p>
    );
    const known = ticket && { ticketId: ticket.id };
    if (!kept || savedText(ticket, kept)) return { ticket: line, ...known };
    return {
      ...known,
      ticket: (
        <>
          {line}
          {onlyToCopy(
            kept,
            "This thread can only have one ticket. Copy any text you still need from your draft.",
          )}
        </>
      ),
    };
  }

  if (first?.deleted && (kept?.drafted || kept?.ownTitle))
    return {
      ticket: onlyToCopy(
        kept,
        `${view.problem ? `${view.problem} ` : ""}The first message is gone, so this thread can't become a ticket. Copy any text you still need from your draft.`,
      ),
    };
  if (first?.deleted && view.problem)
    return {
      ticket: (
        <div className="thread-ticket">
          <Note kind="problem">{view.problem}</Note>
          <Button onClick={() => drafts.forget(messageId)}>Hide problem</Button>
        </div>
      ),
    };
  if (!first || first.deleted || !projects) return {};
  const fitting = fittingProjects(projects, props.channels, channelId);
  if (!from || !takesTickets(props.channels, channelId)) return {};
  const typed = kept ?? {
    id: newId(),
    title: titleFrom(first),
    projectId: likelyProject(fitting, channelId),
  };
  // The question belongs to one service. A click must never count as a yes to another one, whose
  // name appeared at the last moment. So the question closes then.
  const asking =
    wanted && service && nameOf(wanted) === nameOf(service)
      ? wanted
      : undefined;
  if (wanted && !asking) setWanted(undefined);
  if (!open) {
    const known = fitting.some((one) => one.id === typed.projectId);
    const send = (projectId: string, to: ChosenService) => {
      flushSync(() => {
        setWanted(undefined);
        drafts.ask(
          props.thread,
          inProject(typed, projectId),
          to,
          countOf(loaded),
          [first, ...loaded.messages],
        );
      });
      draftButton.current?.focus();
    };
    const draft = () => {
      if (!service || view.waiting || asking) return;
      if (fitting.length === 0) setOpen(true);
      else if (known && drafts.mayAsk(service)) send(typed.projectId, service);
      else setWanted(service);
    };
    const openForm = () => {
      setWanted(undefined);
      if (view.problem) drafts.seen(messageId);
      setOpen(true);
    };
    // What the AI wrote is paid, so it's opened again and not written again.
    const offered = service && !kept?.drafted;
    return {
      ...(!view.waiting && {
        start: openForm,
        button: (
          <Button ref={button} onClick={openForm}>
            {kept?.drafted ? "Open ticket draft" : "Create ticket"}
          </Button>
        ),
      }),
      ...((offered || view.waiting || view.problem) && {
        ticket: (
          <>
            {(offered || view.waiting) && (
              <Button
                ref={draftButton}
                aria-disabled={
                  view.waiting !== undefined || asking !== undefined
                }
                onClick={draft}
              >
                {view.waiting ? "Drafting…" : "Draft with AI"}
              </Button>
            )}
            <p
              role="status"
              className={view.waiting ? "thread-draft" : "for-readers"}
            >
              {view.waiting &&
                `${view.waiting.service} is reading ${view.waiting.messages}. This can take up to 2 minutes.`}
            </p>
            {view.problem && (
              <div className="thread-draft">
                <Note kind="problem">{view.problem}</Note>
              </div>
            )}
            {asking && (
              <div className="thread-draft">
                <DraftQuestion
                  service={asking.service}
                  messages={countOf(loaded)}
                  projects={fitting}
                  projectId={known ? typed.projectId : ""}
                  onSend={(projectId) => send(projectId, asking)}
                  onCancel={() => {
                    flushSync(() => setWanted(undefined));
                    draftButton.current?.focus();
                  }}
                />
              </div>
            )}
          </>
        ),
      }),
    };
  }
  if (fitting.length === 0)
    return {
      ticket: (
        <div className="thread-ticket">
          <Note>
            {from.private
              ? "No project uses this private channel as its home. Create a project and choose this channel as its home channel."
              : "This thread needs a project with a public home channel, and there is none yet."}{" "}
            <Link ref={link} to={`${base}/projects`}>
              Create a project
            </Link>
          </Note>
          <Button onClick={close}>Cancel</Button>
        </div>
      ),
    };
  return {
    ticket: (
      <TicketForm
        key={String(from.private)}
        assignees={assignees}
        projects={fitting}
        typed={typed}
        warning={warning}
        onType={(now) => drafts.keep(messageId, now)}
        api={api}
        live={live}
        onDiscard={() => {
          drafts.forget(messageId);
          close();
        }}
        onCancel={close}
        onSave={async ({
          id,
          title,
          projectId,
          drafted,
          assigneeId,
          priority,
          labelIds,
        }) => {
          const saved = await api.createFromThread(
            projectId,
            {
              id,
              title,
              assigneeId: assigneeId || undefined,
              priority: drafted?.priority ?? priority,
              labelIds: drafted?.labelIds ?? labelIds,
              description: drafted?.description,
            },
            props.thread,
          );
          if (saved.ok) {
            const latest = drafts.ticket(messageId);
            if (latest && savedText(saved.ticket, latest))
              drafts.forget(messageId);
            setResult(() => ({ ok: true, taken: true, ticket: saved.ticket }));
            close();
            return undefined;
          }
          reload(); // someone may have been faster, or only the answer got lost
          return saved.message;
        }}
      />
    ),
  };
}

/** Says what is sent and to whom. It also asks for the project, because its labels go along. */
function DraftQuestion(props: {
  service: string;
  messages: string;
  projects: Project[];
  projectId: string;
  onSend: (projectId: string) => void;
  onCancel: () => void;
}) {
  const { service, projects, onSend } = props;
  const [projectId, setProjectId] = useState(props.projectId);
  const [missing, setMissing] = useState(false);
  const menu = useRef<HTMLSelectElement>(null);
  return (
    <EscapeStaysHere>
      <Question
        text={`Send this thread to ${service}? It gets the text of ${props.messages}, the names of their writers and of attached files, and the names of the project's labels. It only suggests a ticket: you change it and create it. Your yes also counts for drafts from other threads in this workspace, until you reload the page.`}
        afterDetail={
          projects.length > 1 && (
            <ProjectChoice
              ref={menu}
              projects={projects}
              value={projectId}
              problem={missing ? "Choose a project first." : undefined}
              onChange={(chosen) => {
                setProjectId(chosen);
                setMissing(false);
              }}
            />
          )
        }
        keep="Cancel"
        onKeep={props.onCancel}
      >
        <Button
          onClick={() => {
            if (projectId) return onSend(projectId);
            setMissing(true);
            menu.current?.focus();
          }}
        >
          Send thread
        </Button>
      </Question>
    </EscapeStaysHere>
  );
}

function ProjectChoice(props: {
  projects: Project[];
  value: string;
  problem?: string;
  disabled?: boolean;
  onChange: (projectId: string) => void;
  ref?: Ref<HTMLSelectElement>;
}) {
  return (
    <ChoiceField
      ref={props.ref}
      label="Project"
      value={props.value}
      onChange={(event) => props.onChange(event.target.value)}
      problem={props.problem}
      disabled={props.disabled}
      required
    >
      <option value="" disabled>
        Choose a project
      </option>
      {props.projects.map((project) => (
        <option key={project.id} value={project.id}>
          {project.name} ({project.prefix})
        </option>
      ))}
    </ChoiceField>
  );
}

type FormProps = {
  assignees: Members["list"];
  projects: Project[];
  typed: Unfinished;
  /** Why the person should look at the thread again. */
  warning: string | undefined;
  onType: (typed: Unfinished) => void;
  api: Tickets;
  live: Live;
  onCancel: () => void;
  onDiscard: () => void;
  /** Returns what went wrong, or nothing. */
  onSave: (typed: Unfinished) => Promise<string | undefined>;
};

export function TicketForm(props: FormProps) {
  const { projects, onType, onCancel, onSave } = props;
  // The ID stays the same from the first moment, also if nobody types anything.
  const [typed, setTyped] = useState(props.typed);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string>();
  const [removed, setRemoved] = useState(false);
  const long = tooLong(typed.title, typed.drafted?.description ?? "");
  const form = useRef<HTMLFormElement>(null);
  useEffect(() => {
    // A draft can arrive while the person writes a reply.
    if (document.activeElement !== document.body) return;
    form.current?.querySelector("input")?.select();
  }, []);

  function change(part: Partial<Unfinished>) {
    const next = { ...typed, ...part };
    setTyped(next);
    onType(next);
  }
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy || long) return;
    onType(typed);
    setBusy(true);
    setProblem(undefined);
    const failed = await onSave(typed);
    setBusy(false);
    setProblem(failed);
  }
  function onKeyDown(event: KeyboardEvent) {
    // Escape while picking a Japanese word belongs to the word.
    if (event.key !== "Escape" || event.nativeEvent.isComposing) return;
    if (event.defaultPrevented) return; // it answered a question in the form
    event.preventDefault(); // so that it doesn't close the thread too
    onCancel();
  }
  const { drafted, assigneeId } = typed;
  const { priority, labelIds } = drafted ?? typed;
  function choose(part: Choices) {
    if (busy) return;
    if (part.labelIds) setRemoved(false);
    if (!drafted || part.assigneeId !== undefined) return change(part);
    change({ drafted: { ...drafted, ...part } });
  }
  const more = {
    draft: { assigneeId, priority, labelIds },
    choose,
    assignees: props.assignees,
    live: props.live,
  };
  // A project may stop fitting while the form is open.
  const chosen = projects.some((one) => one.id === typed.projectId)
    ? typed.projectId
    : "";
  return (
    <form
      className="thread-ticket"
      aria-label="Create a ticket"
      ref={form}
      onSubmit={submit}
      onKeyDown={onKeyDown}
    >
      {drafted && props.warning && <Note>{props.warning}</Note>}
      {drafted && <WhoWrote from={drafted.from} />}
      <Field
        label="Title"
        value={typed.title}
        onChange={(event) =>
          change({ title: event.target.value, ownTitle: true })
        }
        problem={long?.title}
        readOnly={busy}
        autoComplete="off"
        required
      />
      <ProjectChoice
        projects={projects}
        value={chosen}
        onChange={(projectId) => {
          setRemoved(!!labelIds?.length);
          change(inProject(typed, projectId));
        }}
        disabled={busy}
      />
      {removed && <Note>Labels from the previous project were removed.</Note>}
      {drafted && (
        <LongField
          label="Description"
          hint="The same formatting works as in messages."
          rows={8}
          value={drafted.description}
          onChange={(event) =>
            change({ drafted: { ...drafted, description: event.target.value } })
          }
          problem={long?.description}
          readOnly={busy}
        />
      )}
      {chosen ? (
        <ProjectMore
          key={chosen}
          {...more}
          suggested={drafted !== undefined}
          projectId={chosen}
          api={props.api}
        />
      ) : (
        <More {...more} labels={null} />
      )}
      {problem && <Note kind="problem">{problem}</Note>}
      <Buttons>
        <Button type="submit" kind="main" aria-disabled={busy}>
          {busy ? "Creating…" : "Create ticket"}
        </Button>
        <Button onClick={onCancel}>{drafted ? "Close draft" : "Cancel"}</Button>
        {drafted && !busy && (
          <Discard
            label="Discard draft"
            question="Discard this draft, with all your changes to it? A new one is another request to the AI service."
            keep="Keep draft"
            onDiscard={props.onDiscard}
          />
        )}
      </Buttons>
    </form>
  );
}

type Drafted = NonNullable<Unfinished["drafted"]>;

function WhoWrote({ from }: { from: Drafted["from"] }) {
  const { service, model, messages, sentMessages } = from;
  const sent = `${messagesWord(sentMessages)} ${sentMessages === 1 ? "was" : "were"} sent to ${service}`;
  return (
    <p className="w-quiet w-small">
      Drafted by AI ({service}, {model}). It can be wrong, so check it first.{" "}
      {sentMessages < messages
        ? `The thread is very long, so only ${sent}: the first and the newest.`
        : `${sent}.`}
    </p>
  );
}

function ProjectMore(props: {
  suggested: boolean;
  draft: Choices;
  choose: (part: Choices) => void;
  assignees: Members["list"];
  projectId: string;
  api: Tickets;
  live: Live;
}) {
  const { labels, labelProblem } = useLabels(
    props.api,
    props.live,
    props.projectId,
  );
  // A label may have been deleted while the draft was being written.
  const {
    suggested,
    choose,
    draft: { labelIds },
  } = props;
  useEffect(() => {
    if (!suggested || !labels || !labelIds?.length) return;
    const kept = labelIds.filter((id) => labels.some((one) => one.id === id));
    if (kept.length !== labelIds.length) choose({ labelIds: kept });
  }, [suggested, labels, labelIds, choose]);
  return (
    <>
      {labelProblem}
      <More {...props} labels={labels} />
    </>
  );
}
