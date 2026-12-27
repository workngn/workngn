import {
  type FormEvent,
  type ReactNode,
  useCallback,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import type { Agent } from "./agents";
import { Discard } from "./Discard";
import {
  Button,
  Buttons,
  Card,
  ChoiceField,
  Disclosure,
  Fact,
  Field,
  LongField,
  Note,
  nameInList,
  SendButton,
  Waiting,
} from "./design";
import { FormattedText } from "./FormattedText";
import { onFocusLost } from "./focus";
import type { Live } from "./live";
import { localFormat } from "./localTime";
import { Meanwhile } from "./Meanwhile";
import type { MemberList, Members } from "./members";
import { keepsTrying } from "./NotLoaded";
import { useSaveFeedback } from "./SaveFeedback";
import { hint } from "./shortcuts";
import { showHidden } from "./showHidden";
import { canStart } from "./starts";
import {
  hasOtherTitle,
  inConflict,
  isTyped,
  type TicketEdits,
} from "./ticketEdits";
import { historyEntries, joinHistory, loadThrough } from "./ticketHistory";
import type {
  Priority,
  Status,
  Ticket,
  TicketChanges,
  TicketHistory,
  TicketResult,
  Tickets,
} from "./tickets";
import {
  lacksWorker,
  nameWithLeft,
  priorityWords,
  statusWords,
  titleOf,
} from "./ticketWords";
import { useAnswer } from "./useAnswer";
import { useOpen } from "./useOpen";
import { useTicketPlace } from "./useTicketPlace";
import { agentNotes, personNotes } from "./whoToName";

type Send = (changes: TicketChanges) => Promise<TicketResult>;
/** Gets the ticket as it is now, and shows it. */
type Latest = {
  retryRefused?: boolean;
  get: () => Promise<TicketResult>;
  show: (ticket: Ticket) => void;
};

/**
 * A short field that is saved as soon as something is chosen. Whoever chooses again during a
 * save gets the last choice, because the next save waits for the one before.
 */
function Choice(props: {
  label: string;
  shortcut: "assignee" | "status" | "priority";
  self?: { value: string; word: string };
  hint?: string;
  inList?: boolean;
  value: string;
  /** What a person reads for this value. */
  word: string;
  save: (value: string) => Promise<TicketResult>;
  /** Whether the page asks something before it saves, such as whether to start an agent. */
  asking?: boolean;
  /** The field's value in a ticket. */
  read: (ticket: Ticket) => string;
  latest: Latest;
  /** A choice that one click makes, beside the list. word is what a person reads for its value. */
  suggested?: { value: string; word: string; words: string };
  children: ReactNode;
}) {
  type Picked = { value: string; word: string; again?: true };
  const feedback = useSaveFeedback(props.asking);
  const next = useRef<Picked>(undefined);
  const field = useRef<HTMLSelectElement>(null);
  const mine = useRef(false); // from the choice of this person until the ticket has it
  const busy = useRef(false);
  const [chosen, setChosen] = useState<string>();
  const [problem, setProblem] = useState("");
  const [retry, setRetry] = useState<Picked>();
  const [news, setNews] = useState("");

  // The field changes without a sound when someone else, or an agent, changes the ticket.
  const { label, value, word } = props;
  const known = useRef(value);
  useEffect(() => {
    if (known.current === value) return;
    known.current = value;
    setRetry(undefined);
    setProblem("");
    if (!mine.current) setNews(`${label} is now ${word}`);
  }, [label, value, word]);
  useEffect(() => {
    if (chosen === undefined) mine.current = false; // the ticket was drawn before or with this
  }, [chosen]);

  async function choose(pick: Picked) {
    next.current = pick;
    setRetry(undefined);
    mine.current = true;
    setNews("");
    setChosen(pick.value);
    setProblem("");
    if (busy.current) return;
    busy.current = true;
    feedback.begin();
    let saved = false;
    while (next.current !== undefined) {
      const wanted: Picked = next.current;
      const before = known.current;
      next.current = undefined;
      let result: TicketResult | undefined;
      if (wanted.again) {
        // The connection may just be back, and the page not know yet what others chose, or that the
        // lost answer was a yes. Then that stays.
        result = await props.latest.get();
        if (next.current) continue;
        if (result.ok && props.read(result.ticket) !== before) {
          mine.current = false;
          props.latest.show(result.ticket);
          continue;
        }
      }
      if (!result || result.ok) result = await props.save(wanted.value);
      saved = result.ok;
      if (!result.ok && !result.unreachable && next.current)
        feedback.refused(result.message);
      if (!result.ok && !next.current && known.current === before) {
        if (result.unreachable) {
          setRetry(wanted);
          if (result.decision) setProblem(result.message);
        } else {
          if (props.latest.retryRefused) setRetry(wanted);
          setProblem(
            props.inList
              ? `${wanted.word} wasn't saved. ${result.message}`
              : result.message,
          );
        }
      }
    }
    feedback.finish(saved);
    busy.current = false;
    setChosen(undefined);
  }

  async function takeSuggested(pick: Picked) {
    if (busy.current) return;
    await choose(pick);
    // Once it's chosen, the button is gone. After a no, the question gives it the focus back.
    if (document.activeElement === document.body) field.current?.focus();
  }

  // The button goes once the ticket has this person.
  const toField = useCallback(
    (button: HTMLButtonElement | null) =>
      onFocusLost(button, () => field.current?.focus()),
    [],
  );

  const { suggested, self } = props;
  return (
    <div>
      <ChoiceField
        ref={field}
        {...(!props.inList && hint(props.shortcut))}
        label={props.label}
        hint={props.hint}
        value={chosen ?? props.value}
        onChange={({ currentTarget }) =>
          choose({
            value: currentTarget.value,
            word: currentTarget.selectedOptions[0]?.label ?? label,
          })
        }
        problem={
          retry && !problem
            ? `No reply from the server. ${retry.word} may have been saved.`
            : problem
        }
        aria-busy={chosen !== undefined}
      >
        {props.children}
      </ChoiceField>
      {feedback.status}
      {retry && (
        <Button
          onClick={() => {
            field.current?.focus();
            void choose({ ...retry, again: true });
          }}
        >
          Try again
        </Button>
      )}
      <p className="w-hidden-text" role="status">
        {news}
      </p>
      {self && !retry && (
        <Buttons>
          <Button
            {...hint("take")}
            ref={toField}
            aria-disabled={chosen !== undefined}
            onClick={() => takeSuggested(self)}
          >
            Assign to me
          </Button>
        </Buttons>
      )}
      {suggested && !retry && (
        <Buttons>
          <Button
            aria-disabled={chosen !== undefined}
            onClick={() =>
              takeSuggested({ value: suggested.value, word: suggested.word })
            }
          >
            {suggested.words}
          </Button>
        </Buttons>
      )}
    </div>
  );
}

const options = (words: Record<string, string>) =>
  Object.entries(words).map(([value, word]) => (
    <option key={value} value={value}>
      {word}
    </option>
  ));

type ChoicesProps = {
  ticket: Ticket;
  send: Send;
  latest: Latest;
  assignees: Members["list"];
  live: Live;
} & (
  | { inList: true; agentLink: ReactNode }
  | {
      inList?: false;
      accountId: string;
      /** Those that this person may use. */
      agents: Agent[];
      /** The one of them that this person wants suggested first. */
      defaultId: string | undefined;
      /** Whether the workspace has others too. */
      hasOtherAgents: boolean;
      /** What the page asks before it saves one of them. */
      question: ReactNode;
    }
);

/** Status, priority and assignee. */
export function TicketChoices(props: ChoicesProps) {
  const { ticket, send, latest, assignees, live } = props;
  const agents = props.inList ? [] : props.agents;
  const [result, , reload] = useAnswer<MemberList>(assignees, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (
          news.kind === "members" ||
          news.kind === "reload" ||
          news.kind === "channels"
        )
          reload();
      }),
    [live, reload],
  );
  const people = result?.ok ? result.members : [];
  const self = props.inList
    ? undefined
    : people.find((one) => one.id === props.accountId);
  const personNote = personNotes(people);
  const agentNote = agentNotes(agents);
  const { assignee } = ticket;
  const asking = !props.inList && Boolean(props.question);
  const priorityOnly = props.inList && assignee?.kind === "agent";
  const start =
    ticket.status === "backlog" &&
    !ticket.blocked &&
    assignee?.kind === "agent" &&
    !lacksWorker(ticket) &&
    agents.some((agent) => agent.id === assignee.id)
      ? { value: "todo", word: statusWords.todo, words: "Start agent…" }
      : undefined;
  // The field that somebody was in may just have gone. The keyboard stays in this row.
  const fields = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (priorityOnly && document.activeElement === document.body)
      fields.current?.querySelector("select")?.focus();
  }, [priorityOnly]);
  // Only where it would start, and never in place of somebody.
  const defaultId = props.inList ? undefined : props.defaultId;
  const first = agents.find((one) => one.id === defaultId);
  const suggested =
    first && !assignee && canStart(ticket, { agentId: first.id })
      ? {
          value: choiceOf({ kind: "agent", id: first.id }),
          word: first.name,
          words: `Give to ${nameInList(first.name)}`,
        }
      : undefined;
  return (
    <>
      <div className="ticket-choices" ref={fields}>
        {!priorityOnly && (
          <Choice
            inList={props.inList}
            label="Status"
            asking={asking}
            shortcut="status"
            suggested={start}
            hint={start && "Review the run before moving this ticket to Todo."}
            read={(one) => one.status}
            latest={latest}
            value={ticket.status}
            word={statusWords[ticket.status]}
            save={(value) => send({ status: value as Status })}
          >
            {options(statusWords)}
          </Choice>
        )}
        <Choice
          inList={props.inList}
          label="Priority"
          shortcut="priority"
          read={(one) => one.priority}
          latest={latest}
          value={ticket.priority}
          word={priorityWords[ticket.priority]}
          save={(value) => send({ priority: value as Priority })}
        >
          {options(priorityWords)}
        </Choice>
        {!priorityOnly && (
          <Choice
            inList={props.inList}
            label="Assignee"
            asking={asking}
            shortcut="assignee"
            self={
              self && self.id !== assignee?.id
                ? {
                    value: choiceOf({ kind: "person", id: self.id }),
                    word: self.name,
                  }
                : undefined
            }
            read={(one) => (one.assignee ? choiceOf(one.assignee) : "")}
            latest={latest}
            hint={
              props.inList
                ? "Choose an agent on the ticket's page."
                : [
                    assignee?.left &&
                      assignee.kind === "person" &&
                      `${nameInList(assignee.name)} can't see this ticket any more, so choose somebody else.`,
                    assignee?.kind === "agent" &&
                      lacksWorker(ticket) &&
                      `${nameInList(assignee.name)} is archived, so choose somebody else.`,
                    agents.length > 0 &&
                      "An agent starts in Todo. Backlog keeps the ticket for later.",
                    props.hasOtherAgents &&
                      "Missing an agent? Ask its owner to share it. Agents in the menu shows who that is.",
                  ]
                    .filter(Boolean)
                    .join(" ") || undefined
            }
            value={assignee ? choiceOf(assignee) : ""}
            word={assignee ? nameWithLeft(assignee) : "Nobody"}
            suggested={suggested}
            save={(value) => {
              const [kind, id = ""] = value.split(":");
              return send(
                !props.inList && kind === "agent"
                  ? { agentId: id }
                  : { assigneeId: id },
              );
            }}
          >
            <option value="">Nobody</option>
            {/* Someone who left stays assigned until somebody changes it. An agent may be someone else's. */}
            {assignee &&
              ![...people, ...agents].some((one) => one.id === assignee.id) && (
                <option value={choiceOf(assignee)}>
                  {nameWithLeft(assignee)}
                </option>
              )}
            {people.map((one) => (
              <option
                key={one.id}
                value={choiceOf({ kind: "person", id: one.id })}
              >
                {[nameInList(one.name), personNote(one)]
                  .filter(Boolean)
                  .join(", ")}
              </option>
            ))}
            {agents.length > 0 && (
              <optgroup label="Agents">
                {agents.map((one) => (
                  <option
                    key={one.id}
                    value={choiceOf({ kind: "agent", id: one.id })}
                  >
                    {[nameInList(one.name), agentNote(one)]
                      .filter(Boolean)
                      .join(", ")}
                    {one.id === defaultId && " (your default)"}
                  </option>
                ))}
              </optgroup>
            )}
          </Choice>
        )}
      </div>
      {!priorityOnly && !result && <Waiting>Loading people…</Waiting>}
      {!priorityOnly && result && !result.ok && (
        <Note kind="problem">
          The list of people couldn't be loaded. {keepsTrying(result.message)}
        </Note>
      )}
      {props.inList ? priorityOnly && props.agentLink : props.question}
    </>
  );
}

/** Says in the list of assignees who it is, and whether it's a person or an agent. */
const choiceOf = ({ kind, id }: { kind: string; id: string }) =>
  `${kind}:${id}`;

const isProblem = (result: { ok: boolean }) => !result.ok;

type TextsProps = {
  navigation?: ReactNode;
  ticket: Ticket;
  edits: TicketEdits;
  readOnly: boolean;
  onSaved: (ticket: Ticket) => void;
  /** After a refused save, the page may not know the newest ticket yet. */
  onRefused: () => void;
  /** The line above the title. */
  children: ReactNode;
  /** What stands between the title and the description. */
  middle: ReactNode;
};

/** The title and the description, or the form to change them. */
export function TicketTexts(props: TextsProps) {
  const { ticket, edits, readOnly, children, middle } = props;
  // Open from the start if something in there isn't saved.
  const [open, setOpen] = useState(() => isTyped(edits.read(ticket.id)));
  const opener = useRef<HTMLButtonElement>(null);
  const closed = useRef(false);
  const [saved, setSaved] = useState(false);
  const editing = open && !readOnly;
  useEffect(() => {
    if (editing || !closed.current) return;
    closed.current = false;
    opener.current?.focus(); // the button that had the focus is gone
  }, [editing]);
  function close(saved = false) {
    closed.current = true;
    setOpen(false);
    setSaved(saved);
  }
  return (
    <>
      <header>
        {children}
        <h1
          tabIndex={-1}
          ref={startHere}
          aria-describedby={props.navigation ? "ticket-position" : undefined}
        >
          <bdi>{titleOf(ticket)}</bdi>
        </h1>
        {props.navigation}
      </header>
      {middle}
      <span className="w-hidden-text" role="status">
        {saved && !editing && "Title and description saved."}
      </span>
      {editing ? (
        <EditTexts {...props} onClose={close} />
      ) : (
        <section>
          <h2>Description</h2>
          <Description ticket={ticket} />
          {open && readOnly && <ArchivedEdits edits={edits} id={ticket.id} />}
          {!readOnly && (
            <Buttons>
              <Button ref={opener} onClick={() => setOpen(true)}>
                Edit title and description
              </Button>
            </Buttons>
          )}
        </section>
      )}
    </>
  );
}

function ArchivedEdits({ edits, id }: { edits: TicketEdits; id: string }) {
  const read = () => edits.read(id);
  const { title, description } = useSyncExternalStore(
    edits.subscribe,
    read,
    read,
  );
  return (
    <div className="ticket-form">
      <Note kind="problem">
        The home channel is archived, so you can't save changes to this ticket.
        {(title || description) && " You can still copy your text."}
      </Note>
      {title !== undefined && (
        <Field label="Your title" readOnly value={title} />
      )}
      {description !== undefined && (
        <LongField label="Your description" readOnly value={description} />
      )}
    </div>
  );
}

function Description({ ticket }: { ticket: Ticket }) {
  const { description: text, madeBy, descriptionVersion } = ticket;
  if (!text)
    return <p className="ticket-number">This ticket has no description.</p>;
  return (
    <div className="ticket-text">
      {madeBy && descriptionVersion === 1 ? (
        // An agent wrote it and no person has changed it. Nothing in it can be clicked.
        <p className="text">{showHidden(text)}</p>
      ) : (
        <FormattedText text={text} tickets />
      )}
    </div>
  );
}

function EditTexts(props: TextsProps & { onClose: (saved?: boolean) => void }) {
  const { ticket, edits, onSaved, onRefused, onClose } = props;
  const read = () => edits.read(ticket.id);
  const edit = useSyncExternalStore(edits.subscribe, read);
  const { busy, problems } = edit;
  const conflict = inConflict(edit, ticket);
  const otherTitle = hasOtherTitle(edit, ticket);
  const form = useRef<HTMLFormElement>(null);
  const text = useRef<HTMLDivElement>(null);
  const here = useOpen();
  const fromList = !!props.navigation;
  useEffect(() => {
    // Reopening an unfinished edit while stepping through tickets still starts at the title.
    if (fromList && document.activeElement?.matches("h1")) return;
    form.current?.querySelector("input")?.focus();
  }, [fromList]);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy || conflict || otherTitle) return;
    if (!isTyped(edit)) return onClose();
    const saved = await edits.save(ticket.id);
    if (!here.current) return; // someone else may be using the page by now
    if (saved) onSaved(saved);
    else if (read().problems.other) onRefused();
    if (saved && !isTyped(read())) onClose(true);
  }
  function decide(choice: () => void) {
    choice();
    text.current?.querySelector("textarea")?.focus(); // the buttons are gone
  }

  function decideTitle(choice: () => void) {
    choice();
    form.current?.querySelector("input")?.focus();
  }

  return (
    <form ref={form} className="ticket-form" onSubmit={submit}>
      <h2>Edit title and description</h2>
      {otherTitle && (
        <Meanwhile
          says="The title changed while you were writing."
          onMine={() => decideTitle(() => edits.keepMyTitle(ticket))}
          onTheirs={() => decideTitle(() => edits.takeTheirTitle(ticket.id))}
        >
          <p className="text">{ticket.title}</p>
        </Meanwhile>
      )}
      <Field
        label={otherTitle ? "Your title" : "Title"}
        value={edit.title ?? ticket.title}
        onChange={(event) => edits.type(ticket, "title", event.target.value)}
        problem={problems.title}
        autoComplete="off"
        required
      />
      {conflict && (
        <Card>
          <div className="meanwhile">
            <Note kind="problem">
              The description changed while you were writing. Nothing is lost:
              this is the new one, and yours is below. To combine them, copy
              what you need into yours, and keep yours.
            </Note>
            <Description ticket={ticket} />
            <Buttons>
              <Button onClick={() => decide(() => edits.keepMine(ticket))}>
                Keep mine
              </Button>
              <Button onClick={() => decide(() => edits.takeTheirs(ticket.id))}>
                Use the new one
              </Button>
            </Buttons>
          </div>
        </Card>
      )}
      <div ref={text}>
        <LongField
          label={conflict ? "Your description" : "Description"}
          hint="The same formatting works as in messages."
          rows={8}
          value={edit.description ?? ticket.description ?? ""}
          onChange={(event) =>
            edits.type(ticket, "description", event.target.value)
          }
          problem={problems.description}
        />
      </div>
      {problems.other && !conflict && !otherTitle && (
        <Note kind="problem">{problems.other}</Note>
      )}
      <Buttons>
        <Button
          type="submit"
          kind="main"
          aria-disabled={busy || conflict || otherTitle}
        >
          {busy ? "Saving…" : "Save changes"}
        </Button>
        {busy ? (
          <Button aria-disabled>Discard changes</Button>
        ) : (
          <Discard
            label={isTyped(edit) ? "Discard changes" : "Cancel"}
            when={isTyped(edit)}
            question="Discard your changes to this ticket?"
            keep="Keep editing"
            onDiscard={() => {
              edits.discard(ticket.id);
              onClose();
            }}
          />
        )}
      </Buttons>
    </form>
  );
}

/**
 * What opened the ticket is gone, so focus starts at the title. That also brings it into view,
 * because the page is still scrolled to where the ticket was in the list.
 */
function startHere(title: HTMLElement | null) {
  if (document.activeElement === document.body) title?.focus();
}

/** The same facts as in TicketChoices, for a ticket that nobody can change. */
export function TicketFacts({ ticket }: { ticket: Ticket }) {
  return (
    <>
      <Fact name="Priority">{priorityWords[ticket.priority]}</Fact>
      <Fact name="Assignee">
        {ticket.assignee ? nameWithLeft(ticket.assignee) : "Nobody"}
      </Fact>
    </>
  );
}

type Loaded = Extract<TicketHistory, { ok: true }>;
type HistoryProps = { ticket: Ticket; api: Tickets };

/** Who changed what. It's loaded when somebody opens it. */
export function TicketHistorySection(props: HistoryProps) {
  const { history, oldest } = useTicketPlace(props.ticket.id);
  const [open, setOpen] = useState(!!oldest);
  return (
    <Disclosure
      ref={history}
      name="History"
      open={open}
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      {open && <HistoryLines {...props} oldest={oldest} />}
    </Disclosure>
  );
}

function HistoryLines({
  ticket,
  api,
  oldest,
}: HistoryProps & { oldest: number }) {
  const { id, version } = ticket;
  const here = useOpen();
  const target = useRef(oldest);
  const earlierPage = useCallback(
    (before: number) =>
      here.current
        ? api.history(id, before)
        : Promise.resolve({ ok: false as const, message: "Ticket closed." }),
    [api, here, id],
  );
  const ask = useCallback(async () => {
    const page = await api.history(id);
    if (!page.ok || !target.current) return page;
    const back = await loadThrough(page, target.current, earlierPage);
    if (back.ok) target.current = 0;
    return back;
  }, [api, id, earlierPage]);
  const list = useRef<HTMLOListElement>(null);
  const jump = useRef(false);
  const [result, setResult, reload] = useAnswer<TicketHistory>(
    ask,
    isProblem,
    joinHistory,
  );
  const loaded = useRef(version);
  useEffect(() => {
    if (loaded.current === version) return;
    loaded.current = version;
    reload();
  }, [version, reload]);
  const showFirst = useCallback(() => {
    const first = list.current?.querySelector<HTMLElement>("li:last-child");
    first?.focus({ preventScroll: true });
    first?.scrollIntoView({ block: "center" });
  }, []);
  useEffect(() => {
    if (!result?.ok || result.earlier || !jump.current) return;
    jump.current = false;
    showFirst();
  }, [result, showFirst]);
  if (!result) return null;
  if (!result.ok) return <Note kind="problem">{result.message}</Note>;
  const { changes, earlier } = result;
  if (changes.length === 0)
    return <p className="ticket-history">Nobody has changed this ticket.</p>;
  const format = localFormat("history");
  return (
    <div className="ticket-history" data-oldest={changes.at(-1)?.number}>
      {earlier ? (
        <SendButton<Loaded>
          send={() => loadThrough(result, 1, earlierPage)}
          onDone={(more) => {
            jump.current = true;
            setResult((old) => (old ? addEarlier(old, more) : more));
          }}
        >
          Go to the first change
        </SendButton>
      ) : (
        changes.length >= 50 && (
          <Button onClick={showFirst}>Go to the first change</Button>
        )
      )}
      <ol ref={list}>
        {historyEntries(changes).map((one) => (
          <li key={one.number} tabIndex={-1}>
            {one.text}{" "}
            <time dateTime={one.changedAt}>
              {format.format(new Date(one.changedAt))}
            </time>
          </li>
        ))}
      </ol>
      {earlier && (
        <SendButton<Loaded>
          send={() => api.history(id, changes.at(-1)?.number)}
          onDone={(more) =>
            setResult((old) => (old ? addEarlier(old, more) : more))
          }
        >
          Show earlier changes
        </SendButton>
      )}
    </div>
  );
}

/** Adds lines below. The same lines twice change nothing, as useAnswer needs it. */
function addEarlier(old: TicketHistory, more: TicketHistory): TicketHistory {
  if (!old.ok || !more.ok) return old;
  const lowest = old.changes.at(-1)?.number ?? 0;
  const below = more.changes.filter((one) => one.number < lowest);
  if (below[0]?.number !== lowest - 1) return old;
  return {
    ok: true,
    changes: [...old.changes, ...below],
    earlier: more.earlier,
  };
}
