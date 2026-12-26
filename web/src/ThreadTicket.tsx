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
import {
  Button,
  Buttons,
  ChoiceField,
  Field,
  LongField,
  Note,
  Question,
  TagChoice,
} from "./design";
import type { Live } from "./live";
import { newId, type Thread } from "./messages";
import { tooLong } from "./newTickets";
import type { Project, ProjectList } from "./projects";
import { countOf, messagesWord } from "./summaries";
import { EscapeStaysHere } from "./ThreadSummary";
import { useLabels } from "./TicketLabels";
import { nameOf, type ThreadDrafts, type Unfinished } from "./threadDrafts";
import {
  fittingProjects,
  likelyProject,
  takesTickets,
  titleFrom,
} from "./threadTickets";
import type {
  Priority,
  ThreadPlace,
  ThreadTicketResult,
  Tickets,
} from "./tickets";
import {
  priorityWords,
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
  "projects" | "channels" | "api" | "drafts" | "service" | "onStale"
>;

const isProblem = (result: ThreadTicketResult) => !result.ok;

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
} {
  const { base, loaded, api, live, drafts, service, onStale } = props;
  const first = loaded?.first;
  const projects = props.projects?.ok ? props.projects.projects : undefined;
  const { channelId, messageId } = props.thread;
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
        if (["tickets", "channels", "reload"].includes(news.kind)) reload();
      }),
    [live, reload],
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

  // Without an answer there's nothing to offer. The thread itself says if the server is away.
  if (!result?.ok) return {};
  if (result.ticket) {
    const { ticket } = result;
    const project = projects?.find((one) => one.id === ticket.projectId);
    const line = (
      <p className="thread-ticket">
        Ticket:{" "}
        <Link
          ref={link}
          to={`${base}/${ticketPath(ticket.projectId, ticket.id)}`}
        >
          {project && `${ticketNumber(project.prefix, ticket.number)} `}
          {titleOf(ticket)}
        </Link>
      </p>
    );
    return { ticket: line };
  }
  if (result.taken)
    return {
      ticket: (
        <p className="thread-ticket">This thread already has a ticket.</p>
      ),
    };

  if (!first || first.deleted || !projects) return {};
  const fitting = fittingProjects(projects, props.channels, channelId);
  const from = props.channels.find((channel) => channel.id === channelId);
  if (!from || !takesTickets(props.channels, channelId)) return {};
  const kept = drafts.ticket(messageId);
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
        drafts.ask(props.thread, { ...typed, projectId }, to, countOf(loaded), [
          first,
          ...loaded.messages,
        ]);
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
        onSave={async ({ id, title, projectId, drafted }) => {
          const saved = await api.createFromThread(
            projectId,
            {
              id,
              title,
              ...(drafted && {
                description: drafted.description,
                priority: drafted.priority,
                labelIds: drafted.labelIds,
              }),
            },
            props.thread,
          );
          if (saved.ok) {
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

function TicketForm(props: FormProps) {
  const { projects, onType, onCancel, onSave } = props;
  // The ID stays the same from the first moment, also if nobody types anything.
  const [typed, setTyped] = useState(props.typed);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string>();
  const [long, setLong] = useState<ReturnType<typeof tooLong>>();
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
    setLong(undefined);
  }
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    const tooMuch = tooLong(typed.title, typed.drafted?.description ?? "");
    setLong(tooMuch);
    if (tooMuch) return;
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
    event.preventDefault(); // so that it doesn't close the thread too
    onCancel();
  }
  const { drafted } = typed;
  // A project may stop fitting while the form is open.
  const chosen = projects.some((one) => one.id === typed.projectId)
    ? typed.projectId
    : "";
  return (
    <form
      className={drafted ? "thread-ticket thread-drafted" : "thread-ticket"}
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
        onChange={(projectId) =>
          change({
            projectId,
            // Every project has labels of its own.
            ...(drafted && { drafted: { ...drafted, labelIds: [] } }),
          })
        }
        disabled={busy}
      />
      {drafted && (
        <DraftedFields
          key={chosen}
          drafted={drafted}
          projectId={chosen}
          api={props.api}
          live={props.live}
          busy={busy}
          problem={long?.description}
          onChange={(part) => change({ drafted: { ...drafted, ...part } })}
        />
      )}
      {problem && <Note kind="problem">{problem}</Note>}
      <Buttons>
        <Button type="submit" kind="main" aria-disabled={busy}>
          {busy ? "Creating…" : "Create ticket"}
        </Button>
        <Button onClick={onCancel}>{drafted ? "Close draft" : "Cancel"}</Button>
        {drafted && (
          <Button
            kind="quiet"
            aria-disabled={busy}
            onClick={() => !busy && props.onDiscard()}
          >
            Discard draft
          </Button>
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

/** What only a draft fills in. Without one, people add it on the ticket's page. */
function DraftedFields(props: {
  drafted: Drafted;
  projectId: string;
  api: Tickets;
  live: Live;
  busy: boolean;
  problem: string | undefined;
  onChange: (part: Partial<Drafted>) => void;
}) {
  const { drafted, projectId, onChange } = props;
  return (
    <>
      <LongField
        label="Description"
        hint="The same formatting works as in messages."
        rows={8}
        value={drafted.description}
        onChange={(event) => onChange({ description: event.target.value })}
        problem={props.problem}
        readOnly={props.busy}
      />
      <ChoiceField
        label="Priority"
        value={drafted.priority}
        onChange={(event) =>
          onChange({ priority: event.target.value as Priority })
        }
        disabled={props.busy}
      >
        {Object.entries(priorityWords).map(([value, word]) => (
          <option key={value} value={value}>
            {word}
          </option>
        ))}
      </ChoiceField>
      {projectId && <LabelChoice {...props} />}
    </>
  );
}

function LabelChoice(props: {
  drafted: Drafted;
  projectId: string;
  api: Tickets;
  live: Live;
  onChange: (part: Partial<Drafted>) => void;
}) {
  const { labelIds } = props.drafted;
  const { labels } = useLabels(props.api, props.live, props.projectId);
  const { onChange } = props;
  // Somebody may delete a label while the form is open. The server would refuse it.
  const gone = labels && labelIds.some((id) => !holds(labels, id));
  useEffect(() => {
    if (gone)
      onChange({ labelIds: labelIds.filter((id) => holds(labels, id)) });
  });
  if (!labels) return null;
  return (
    <TagChoice
      name="Labels"
      all={labels}
      chosen={labelIds}
      onChange={(chosen) => onChange({ labelIds: chosen })}
      empty="This project has no labels yet."
    />
  );
}

const holds = (labels: { id: string }[], id: string) =>
  labels.some((one) => one.id === id);
