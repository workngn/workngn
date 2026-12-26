import {
  type FormEvent,
  useCallback,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import {
  Button,
  Buttons,
  Fact,
  Field,
  Note,
  Question,
  SendButton,
  Tag,
  TagChoice,
  TagColorChoice,
  Tags,
} from "./design";
import { focusOn } from "./focus";
import { type LabelDraft, labelEdit } from "./labelEdits";
import type { LabelList, TicketLabel } from "./labels";
import type { Live } from "./live";
import { newId } from "./messages";
import type { Ticket, TicketChanges, TicketResult, Tickets } from "./tickets";
import { useAnswer } from "./useAnswer";
import "./labels.css";

const isProblem = (result: LabelList) => !result.ok;
const none: TicketLabel[] = [];

/** The labels of a project, kept up to date. Nothing until the first answer. */
export function useLabels(api: Tickets, live: Live, projectId: string) {
  const ask = useCallback(() => api.labels.list(projectId), [api, projectId]);
  const [result, , reload] = useAnswer<LabelList>(ask, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["projects", "channels", "reload"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  return { labels: result?.ok ? result.labels : undefined, reload };
}

const marksOnCard = 3; // with "Needs attention" and "Blocked", which matter more

type TagsProps = {
  ticket: Ticket;
  labels: TicketLabel[] | undefined;
  /** For a card or a row: only as many as there is room for, and how many more there are. */
  short?: boolean;
};

/** The labels of one ticket. Nothing if it has none. */
export function LabelTags({ ticket, labels = none, short }: TagsProps) {
  const own = labels.filter((one) => ticket.labelIds?.includes(one.id));
  if (own.length === 0) return null;
  const room = short
    ? marksOnCard - Number(!!ticket.needsAttention) - Number(!!ticket.blocked)
    : own.length;
  const more = own.length - room;
  return (
    <Tags>
      {own.slice(0, room).map((one) => (
        <Tag key={one.id} name={one.name} color={one.color} />
      ))}
      {more > 0 && (
        <span className="ticket-more-labels">
          <span aria-hidden="true">+{more}</span>
          <span className="w-hidden-text">
            {more === 1 ? "and 1 more label" : `and ${more} more labels`}
          </span>
        </span>
      )}
    </Tags>
  );
}

type OfTicketProps = {
  ticket: Ticket;
  send: (changes: TicketChanges) => Promise<TicketResult>;
  api: Tickets;
  live: Live;
  readOnly: boolean;
};

/** The labels of a ticket, on its page. */
export function TicketLabels(props: OfTicketProps) {
  const { ticket, send, api, live, readOnly } = props;
  const { projectId } = ticket;
  const { labels, reload } = useLabels(api, live, projectId);
  const { chosen, choose, problem, retry, save } = useChoice(ticket, send);
  const [adding, setAdding] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  if (!labels) return null;
  if (readOnly)
    return (
      <Fact name="Labels">
        {ticket.labelIds ? (
          <LabelTags ticket={ticket} labels={labels} />
        ) : (
          "None"
        )}
      </Fact>
    );
  return (
    <div className="ticket-labels">
      <div className="ticket-labels-choice">
        <TagChoice
          name="Labels"
          all={labels}
          chosen={chosen}
          onChange={choose}
          empty="This project has no labels yet."
        />
        {!adding && (
          <Button kind="quiet" ref={opener} onClick={() => setAdding(true)}>
            New label
          </Button>
        )}
      </div>
      {problem && <Note kind="problem">{problem}</Note>}
      {retry && (
        <>
          <Note kind="problem">
            {retry.map(([id, on]) => {
              const name =
                labels.find((one) => one.id === id)?.name ?? "the label";
              return `${on ? "Adding" : "Removing"} ${name} wasn't saved. `;
            })}
            The server can't be reached.
          </Note>
          <Button onClick={() => save(retry)}>Try again</Button>
        </>
      )}
      {adding && (
        <LabelForm
          api={api}
          projectId={projectId}
          onSaved={(label) => {
            reload();
            choose([...chosen, label.id]);
          }}
          onClose={() => {
            flushSync(() => setAdding(false));
            opener.current?.focus(); // it's back
          }}
        />
      )}
    </div>
  );
}

/**
 * Saves the labels as soon as they are ticked. It sends only what is different, so two people at
 * once don't undo each other. Whatever is ticked during a save goes with the next one.
 */
function useChoice(ticket: Ticket, send: OfTicketProps["send"]) {
  // Whether the ticket should have a label, until the server has confirmed it.
  const [open, setOpen] = useState<ReadonlyMap<string, boolean>>(new Map());
  const waiting = useRef(new Map<string, boolean>());
  const busy = useRef(false);
  const [problem, setProblem] = useState("");
  type Changes = [string, boolean][];
  const [retry, setRetry] = useState<Changes>();
  const saved = ticket.labelIds ?? [];
  const key = [...saved].sort().join(",");
  const known = useRef(key);
  useEffect(() => {
    known.current = key;
    setRetry(undefined);
    setProblem("");
  }, [key]);
  const chosen = [
    ...saved.filter((id) => open.get(id) !== false),
    ...[...open].flatMap(([id, on]) => (on && !saved.includes(id) ? id : [])),
  ];

  function choose(next: string[]) {
    const changes: Changes = [];
    for (const id of new Set([...chosen, ...next])) {
      const on = next.includes(id);
      if (on !== chosen.includes(id)) changes.push([id, on]);
    }
    void save(changes);
  }

  async function save(changes: Changes) {
    for (const [id, on] of changes) waiting.current.set(id, on);
    setOpen((old) => new Map([...old, ...changes]));
    setRetry(undefined);
    setProblem("");
    if (busy.current) return;
    busy.current = true;
    while (waiting.current.size > 0) {
      const before = known.current;
      const now = [...waiting.current];
      waiting.current.clear();
      const ids = (on: boolean) =>
        now.flatMap(([id, wanted]) => (wanted === on ? id : []));
      const result = await send({
        addLabelIds: ids(true),
        removeLabelIds: ids(false),
      });
      if (!result.ok && !waiting.current.size && known.current === before) {
        if (result.unreachable) setRetry(now);
        else setProblem(result.message);
      }
      const sent = now.filter(([id]) => !waiting.current.has(id));
      setOpen((old) => {
        const rest = new Map(old);
        for (const [id] of sent) rest.delete(id);
        return rest;
      });
    }
    busy.current = false;
  }
  return { chosen, choose, problem, retry, save };
}

type FormProps = {
  api: Tickets;
  projectId: string;
  original?: TicketLabel;
  label?: TicketLabel; // the latest saved values
  onSaved: (label: TicketLabel) => void;
  onClose: () => void;
};

/** A new label, or another name and color for one. */
function LabelForm({
  api,
  projectId,
  original,
  label,
  onSaved,
  onClose,
}: FormProps) {
  // The same ID when somebody tries again, so a lost answer never makes two.
  const [id] = useState(() => original?.id ?? newId());
  const [draft, setDraft] = useState<LabelDraft>({});
  const {
    name,
    color,
    changes,
    problem: warning,
  } = labelEdit(original, label, draft);
  const deleted = original && !label;
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const form = useRef<HTMLFormElement>(null);
  useEffect(() => form.current?.querySelector("input")?.focus(), []);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy || !changes) return;
    setBusy(true);
    setProblem("");
    let result = label
      ? await api.labels.change(projectId, id, changes)
      : await api.labels.create(projectId, { id, name, color });
    // It may be the label from an earlier try, before the person typed something else.
    if (!label && result.ok) {
      const retry = labelEdit(undefined, result.label, { name, color });
      if (retry.changes && Object.keys(retry.changes).length)
        result = await api.labels.change(projectId, id, retry.changes);
    }
    if (!form.current) return; // the person has left
    setBusy(false);
    if (!result.ok) return setProblem(result.message);
    onSaved(result.label);
    onClose();
  }

  return (
    <form ref={form} className="label-form" onSubmit={submit}>
      <Field
        label={original ? "Name of the label" : "Name of the new label"}
        value={name}
        onChange={(event) => {
          const text = event.target.value;
          setDraft({ ...draft, name: text === label?.name ? undefined : text });
          setProblem("");
        }}
        problem={warning ?? problem}
        readOnly={!!deleted}
        autoComplete="off"
        required
      />
      {!deleted && (
        <TagColorChoice
          name="Color"
          value={color}
          onChange={(value) =>
            setDraft({
              ...draft,
              color: value === label?.color ? undefined : value,
            })
          }
        />
      )}
      <Buttons>
        {!deleted && (
          <Button type="submit" kind="main" aria-disabled={busy || !changes}>
            {original ? "Save label" : "Add label"}
          </Button>
        )}
        <Button onClick={onClose}>Cancel</Button>
      </Buttons>
    </form>
  );
}

type OfProjectProps = { api: Tickets; live: Live; projectId: string };

/** All labels of a project, to add, change and delete them. */
export function ProjectLabels({ api, live, projectId }: OfProjectProps) {
  const { labels, reload } = useLabels(api, live, projectId);
  const [open, setOpen] = useState<{
    id: string;
    editing?: TicketLabel;
    deleting?: true;
  }>();
  const heading = useRef<HTMLHeadingElement>(null);
  const headingId = useId();
  if (!labels) return null;
  function close() {
    setOpen(undefined);
    focusOn(heading.current); // what had the focus is gone
  }
  // Keep the keyed row mounted even if the last label was deleted.
  const editing = open?.editing;
  const removed = editing && !labels.some((one) => one.id === editing.id);
  const rows = removed ? [...labels, editing] : labels;
  const form = (label?: TicketLabel) => (
    <LabelForm
      api={api}
      projectId={projectId}
      original={editing}
      label={label}
      onSaved={reload}
      onClose={close}
    />
  );
  return (
    <section className="project-labels" aria-labelledby={headingId}>
      <h2 id={headingId} ref={heading}>
        Labels
      </h2>
      {labels.length === 0 && (
        <p>Labels mark tickets that belong together, such as “Bug”.</p>
      )}
      {rows.length > 0 && (
        <ul>
          {rows.map((one) => (
            <li key={one.id}>
              {open?.id !== one.id ? (
                <>
                  <Tag name={one.name} color={one.color} />
                  <Buttons>
                    <Button
                      kind="quiet"
                      onClick={() => setOpen({ id: one.id, editing: one })}
                    >
                      Change
                      <span className="w-hidden-text">
                        {" "}
                        the label {one.name}
                      </span>
                    </Button>
                    <Button
                      kind="quiet"
                      onClick={() => setOpen({ id: one.id, deleting: true })}
                    >
                      Delete
                      <span className="w-hidden-text">
                        {" "}
                        the label {one.name}
                      </span>
                    </Button>
                  </Buttons>
                </>
              ) : open.deleting ? (
                <Question
                  text={`Delete the label “${one.name}”? It goes away from all tickets that have it.`}
                  keep="Keep label"
                  onKeep={close}
                >
                  <SendButton
                    kind="danger"
                    send={() => api.labels.remove(projectId, one.id)}
                    onDone={() => {
                      reload();
                      close();
                    }}
                  >
                    Delete label
                  </SendButton>
                </Question>
              ) : (
                form(removed ? undefined : one)
              )}
            </li>
          ))}
        </ul>
      )}
      {open?.id === "new" ? (
        form()
      ) : (
        <Button onClick={() => setOpen({ id: "new" })}>New label</Button>
      )}
    </section>
  );
}
