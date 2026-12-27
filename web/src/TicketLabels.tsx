import {
  type FormEvent,
  useCallback,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";
import {
  Button,
  Buttons,
  Fact,
  Field,
  FindRows,
  Note,
  nameInList,
  Question,
  rowsToSearch,
  SendButton,
  Tag,
  TagChoice,
  TagColorChoice,
  Tags,
  tagSearch,
} from "./design";
import { focusOn } from "./focus";
import { type LabelDraft, labelEdit } from "./labelEdits";
import type { LabelList, TicketLabel } from "./labels";
import type { Live } from "./live";
import { newId } from "./messages";
import { loadProblem } from "./NotLoaded";
import { byName } from "./nameOrder";
import type { ProjectChanges, Typed } from "./projectChanges";
import type { Owner } from "./remembered";
import { formSave, useSaveFeedback } from "./SaveFeedback";
import { hint } from "./shortcuts";
import type { Ticket, TicketChanges, TicketResult, Tickets } from "./tickets";
import { useAlone } from "./useAlone";
import { useAnswer } from "./useAnswer";
import { useReturnToRow, useSavedList } from "./useListPlace";
import "./labels.css";

const isProblem = (result: LabelList) => !result.ok;
const none: TicketLabel[] = [];

/** The labels of a project, kept up to date. Nothing until the first answer. */
export function useLabels(api: Tickets, live: Live, projectId: string) {
  const ask = useCallback(() => api.labels.list(projectId), [api, projectId]);
  const [result, change, reload] = useAnswer<LabelList>(ask, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["projects", "channels", "reload"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  return {
    labelProblem: loadProblem("Labels", result, reload),
    labels: result?.ok ? result.labels : undefined,
    reload,
    change,
  };
}

const marksOnCard = 3; // with "Needs attention" and "Blocked", which matter more

type TagsProps = {
  ticket: Ticket;
  labels: TicketLabel[] | undefined;
  /** For a card or a row: only as many as there is room for, and how many more there are. */
  short?: boolean | "marked";
};

/** The labels of one ticket. Nothing if it has none. */
export function LabelTags({ ticket, labels = none, short }: TagsProps) {
  const own = labels.filter((one) => ticket.labelIds?.includes(one.id));
  if (own.length === 0) return null;
  const room = short
    ? marksOnCard - Number(short === "marked") - Number(!!ticket.blocked)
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
  inRow?: boolean;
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
  const { labelProblem, labels, reload } = useLabels(api, live, projectId);
  const { chosen, choose, problem, retry, save, status } = useChoice(
    ticket,
    send,
    props.inRow,
  );
  const [adding, setAdding] = useState<string>();
  const opener = useRef<HTMLButtonElement>(null);
  function close() {
    flushSync(() => setAdding(undefined));
    opener.current?.focus();
  }
  if (!labels) return labelProblem;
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
          buttonProps={hint("labels")}
          all={labels}
          chosen={chosen}
          onChange={choose}
          onCreate={
            !props.inRow && adding === undefined ? setAdding : undefined
          }
          empty="This project has no labels yet."
        />
        {!props.inRow && adding === undefined && (
          <Button kind="quiet" ref={opener} onClick={() => setAdding("")}>
            New label
          </Button>
        )}
      </div>
      {status}
      {problem && !retry && <Note kind="problem">{problem}</Note>}
      {retry && (
        <>
          <Note kind="problem">
            {!problem && "No reply from the server. "}
            {retry.map(([id, on]) => {
              const name =
                labels.find((one) => one.id === id)?.name ?? "the label";
              return `${on ? "Adding" : "Removing"} ${name} ${problem ? "wasn't saved" : "may have worked"}. `;
            })}
            {problem}
          </Note>
          <Button onClick={() => save(retry)}>Try again</Button>
        </>
      )}
      {adding !== undefined && (
        <LabelForm
          initial={{ name: adding }}
          api={api}
          projectId={projectId}
          onSaved={(label) => {
            reload();
            choose([...chosen, label.id]);
            close();
          }}
          onClose={close}
        />
      )}
    </div>
  );
}

/**
 * Saves the labels as soon as they are ticked. It sends only what is different, so two people at
 * once don't undo each other. Whatever is ticked during a save goes with the next one.
 */
function useChoice(
  ticket: Ticket,
  send: OfTicketProps["send"],
  retryRefused = false,
) {
  // Whether the ticket should have a label, until the server has confirmed it.
  const [open, setOpen] = useState<ReadonlyMap<string, boolean>>(new Map());
  const waiting = useRef(new Map<string, boolean>());
  const busy = useRef(false);
  const feedback = useSaveFeedback();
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
    feedback.begin();
    let lastSaved = false;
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
      lastSaved = result.ok;
      if (!result.ok && waiting.current.size) {
        // Without a reply, nobody knows if these were saved. They go along with the newer ones.
        if (result.unreachable) {
          for (const [id, on] of now)
            if (!waiting.current.has(id)) waiting.current.set(id, on);
        } else feedback.refused(result.message);
      }
      if (!result.ok && !waiting.current.size && known.current === before) {
        if (result.unreachable) setRetry(now);
        else {
          setProblem(result.message);
          if (retryRefused) setRetry(now);
        }
      }
      const sent = now.filter(([id]) => !waiting.current.has(id));
      setOpen((old) => {
        const rest = new Map(old);
        for (const [id] of sent) rest.delete(id);
        return rest;
      });
    }
    feedback.finish(lastSaved);
    busy.current = false;
  }
  return { chosen, choose, problem, retry, save, status: feedback.status };
}

type FormProps = {
  api: Tickets;
  projectId: string;
  initial?: LabelDraft;
  onDraft?: (draft: LabelDraft) => void;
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
  initial,
  onDraft,
  label,
  onSaved,
  onClose,
}: FormProps) {
  const alone = useAlone();
  // The same ID when somebody tries again, so a lost answer never makes two.
  const [id] = useState(() => original?.id ?? newId());
  const [draft, update] = useState<LabelDraft>(initial ?? {});
  function setDraft(next: LabelDraft) {
    update(next);
    onDraft?.(next);
  }
  const {
    name,
    color,
    changes,
    problem: warning,
  } = labelEdit(original, label, draft);
  const deleted = original && !label;
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const saving = formSave(busy);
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
  }

  return (
    <form ref={form} className="label-form" onSubmit={submit}>
      {original && !deleted && (
        <p className="quiet">
          The change shows on every ticket with this label
          {!alone && ", for everyone"}.
        </p>
      )}
      <div aria-live="polite">
        {original &&
          label &&
          (label.name !== original.name || label.color !== original.color) && (
            <Note>
              Someone else changed this label while it was open here. It's now{" "}
              {label.name} ({label.color}).
            </Note>
          )}
      </div>
      <Field
        label={original ? "Name of the label" : "Name of the new label"}
        value={name}
        onChange={(event) => {
          const text = event.target.value;
          setDraft({ ...draft, name: text === label?.name ? undefined : text });
          setProblem("");
        }}
        problem={warning ?? problem}
        readOnly={saving.readOnly || !!deleted}
        autoComplete="off"
        required
      />
      {!deleted && (
        <TagColorChoice
          disabled={busy}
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
        <Button aria-disabled={busy} onClick={() => !busy && onClose()}>
          Cancel
        </Button>
        {saving.status}
      </Buttons>
    </form>
  );
}

type OfProjectProps = {
  api: Tickets;
  live: Live;
  projectId: string;
  owner: Owner;
  address: string;
  readOnly: boolean;
  changes: ProjectChanges;
  saved: Typed["label"];
};

/** All labels of a project, to add, change and delete them. */
export function ProjectLabels(props: OfProjectProps) {
  const { api, live, projectId, address, readOnly, changes, saved } = props;
  const { labelProblem, labels, reload, change } = useLabels(
    api,
    live,
    projectId,
  );
  const [place, keep] = useSavedList(props.owner);
  useReturnToRow(place, !!labels);
  const [search, setSearch] = useState(place?.labelSearch ?? "");
  const [open, setOpen] = useState<
    | {
        id: string;
        editing?: TicketLabel;
        deleting?: true;
      }
    | undefined
  >(saved && { id: saved.original?.id ?? "new", editing: saved.original });
  const heading = useRef<HTMLHeadingElement>(null);
  const headingId = useId();
  if (!labels) return labelProblem;
  const { matches, offer } = tagSearch(labels, search);
  const editing = readOnly ? undefined : open?.editing;
  const latest = labels.find((one) => one.id === editing?.id);
  // Keep the form even if a rename takes the row out of the results.
  const rows =
    editing && !matches.includes(latest ?? editing)
      ? [...matches, latest ?? editing]
      : matches;
  function close(id?: string, savedLabel?: TicketLabel) {
    flushSync(() => {
      const target = savedLabel ?? labels?.find((one) => one.id === id);
      if (target && !tagSearch([target], search).matches.length) setSearch("");
      if (savedLabel) {
        change((old) =>
          old?.ok
            ? {
                ...old,
                labels: [
                  ...old.labels.filter((one) => one.id !== id),
                  savedLabel,
                ].sort(byName),
              }
            : old,
        );
        reload();
      }
      changes.edit(projectId, { label: undefined });
      setOpen(undefined);
    });
    const target = id && document.getElementById(headingId + id);
    if (target) target.focus();
    else {
      focusOn(heading.current);
      heading.current?.scrollIntoView({ block: "nearest" });
    }
  }
  function draft(value: LabelDraft) {
    changes.edit(projectId, {
      label:
        value.name !== undefined || value.color !== undefined
          ? { original: editing, draft: value }
          : undefined,
    });
  }
  const form = (label?: TicketLabel) => (
    <LabelForm
      api={api}
      projectId={projectId}
      original={editing}
      initial={saved?.draft}
      onDraft={draft}
      label={label}
      onSaved={(one) => close(one.id, one)}
      onClose={() => close(editing?.id)}
    />
  );
  const tickets = (one: TicketLabel) => (
    <Link
      id={headingId + one.id}
      to={`${address}?label=${encodeURIComponent(one.id)}`}
    >
      See tickets<span className="w-hidden-text"> with {one.name}</span>
    </Link>
  );
  return (
    <section
      className="project-labels"
      aria-labelledby={headingId}
      onClickCapture={keep({ labelSearch: search })}
    >
      <h2 id={headingId} ref={heading}>
        Labels
      </h2>
      {(labels.length >= rowsToSearch || !!search) && (
        <FindRows
          label="Find a label"
          value={search}
          onType={setSearch}
          count={matches.length}
          all={labels.length}
          words={["label", "labels"]}
          onClear={search ? () => setSearch("") : undefined}
        />
      )}
      {labels.length === 0 && !search && (
        <p>Labels mark tickets that belong together, such as “Bug”.</p>
      )}
      {rows.length > 0 && (
        <ul>
          {rows.map((one, index) => (
            <li key={one.id} data-list-row={one.id}>
              {readOnly || open?.id !== one.id ? (
                <>
                  <Tag name={one.name} color={one.color} />
                  <Buttons>
                    {tickets(one)}
                    {!readOnly && !saved && (
                      <>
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
                          onClick={() =>
                            setOpen({ id: one.id, deleting: true })
                          }
                        >
                          Delete
                          <span className="w-hidden-text">
                            {" "}
                            the label {one.name}
                          </span>
                        </Button>
                      </>
                    )}
                  </Buttons>
                </>
              ) : open.deleting ? (
                <Question
                  text={`Delete the label “${nameInList(one.name)}”? Everyone loses this label on all tickets in the project. Its name stays in the history. You can't undo this.`}
                  afterDetail={tickets(one)}
                  keep="Keep label"
                  onKeep={() => close(one.id)}
                >
                  <SendButton
                    kind="danger"
                    send={() => api.labels.remove(projectId, one.id)}
                    onDone={() => {
                      reload();
                      close(rows[index + 1]?.id);
                    }}
                  >
                    Delete label
                  </SendButton>
                </Question>
              ) : (
                form(latest)
              )}
            </li>
          ))}
        </ul>
      )}
      {!readOnly &&
        (open?.id === "new"
          ? form()
          : !saved && (
              <Button
                onClick={() => {
                  if (!matches.length && offer)
                    changes.edit(projectId, {
                      label: { draft: { name: offer } },
                    });
                  setOpen({ id: "new" });
                }}
              >
                {!matches.length && offer ? `Create “${offer}”` : "New label"}
              </Button>
            ))}
    </section>
  );
}
