import {
  type FormEvent,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import {
  AgentSign,
  Button,
  Buttons,
  Card,
  ChoiceField,
  Field,
  HiddenBlocker,
  LinkedTicket,
  LinkedTickets,
  Note,
  PersonSign,
  SendButton,
} from "./design";
import { limitInput } from "./excess";
import type { Live } from "./live";
import { newId } from "./messages";
import type { Project } from "./projects";
import { RowLink } from "./RowLink";
import { releaseWords } from "./runWords";
import { useSaveChoice } from "./SaveFeedback";
import { mostSigns } from "./search";
import { addressOf, nameOf } from "./TicketPages";
import {
  type LinkKind,
  type LinksResult,
  linkable,
  type TicketLink,
  type TicketLinks,
} from "./ticketLinks";
import type { Ticket, Tickets } from "./tickets";
import { assigneeWords, stages, statusWords, titleOf } from "./ticketWords";
import { useAnswer } from "./useAnswer";
import { useOpen } from "./useOpen";
import "./linkSection.css";

type Loaded = Extract<LinksResult, { ok: true }>;
type Props = {
  base: string;
  ticket: Ticket;
  projects: Project[];
  api: TicketLinks;
  waitingRuns: Tickets["runs"];
  name: string;
  create: Tickets["create"];
  live: Live;
  readOnly: boolean;
};

const headings: Record<LinkKind, string> = {
  parent: "Parent",
  sub_ticket: "Sub-tickets",
  blocked_by: "Blocked by",
  blocks: "Blocks",
  relates_to: "Related",
};
/** The same kinds as the end of a sentence that starts with "This ticket". */
const sentences: Record<LinkKind, string> = {
  blocked_by: "is blocked by",
  blocks: "blocks",
  relates_to: "is related to",
  sub_ticket: "has the sub-ticket",
  parent: "is a sub-ticket of",
};
const isProblem = (result: LinksResult) => !result.ok;

/** The tickets that belong to this one, and a way to add more. */
export function LinkSection(props: Props) {
  const { ticket, api, live, readOnly } = props;
  const { id } = ticket;
  const ask = useCallback(() => api.list(id), [api, id]);
  const [result, setResult, reload] = useAnswer<LinksResult>(ask, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        // A linked ticket can be in any project.
        if (["tickets", "channels", "members", "reload"].includes(news.kind))
          reload();
      }),
    [live, reload],
  );
  const [adding, setAdding] = useState(false);
  const [linked, setLinked] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  if (!result) return null;
  if (!result.ok)
    return <Note kind="problem">Linked tickets: {result.message}</Note>;
  const { links, unseenBlocks } = result;
  const isEmpty = links.length === 0 && !unseenBlocks;
  if (isEmpty && readOnly) return null;
  function saved(next: Loaded) {
    setResult(() => next);
    setAdding(false);
    heading.current?.focus(); // what had the focus is gone
  }
  return (
    <section className="ticket-links">
      <h2 tabIndex={-1} ref={heading}>
        Linked tickets
      </h2>
      {!readOnly &&
        links.map(({ kind, ticket: other }) => {
          if (
            kind !== "blocks" ||
            other.status !== "todo" ||
            !other.blocked ||
            other.assignee?.kind !== "agent"
          )
            return null;
          const project = props.projects.find((p) => p.id === other.projectId);
          return (
            project && (
              <ReleaseNotice
                key={other.id}
                blocker={props.name}
                ticket={other}
                name={nameOf(project, other)}
                runs={props.waitingRuns}
              />
            )
          );
        })}
      {(Object.keys(headings) as LinkKind[]).map((kind) => (
        <Group
          key={kind}
          {...props}
          kind={kind}
          links={links.filter((one) => one.kind === kind)}
          unseen={kind === "blocked_by" && unseenBlocks}
          onSaved={saved}
        />
      ))}
      {adding && !readOnly && (
        <AddLink
          {...props}
          links={links}
          onSaved={(next) => {
            setLinked(true);
            saved(next);
          }}
          onClose={() => {
            setAdding(false);
            heading.current?.focus();
          }}
        />
      )}
      <span role="status" className="w-hidden-text">
        {linked && "Ticket linked."}
      </span>
      {!adding && !readOnly && (
        <Buttons>
          <Button
            onClick={() => {
              setLinked(false);
              setAdding(true);
            }}
          >
            Link a ticket
          </Button>
        </Buttons>
      )}
    </section>
  );
}

function ReleaseNotice({
  blocker,
  ticket,
  name,
  runs,
}: {
  blocker: string;
  ticket: Ticket;
  name: string;
  runs: Tickets["runs"];
}) {
  const [words, setWords] = useState("");
  useEffect(() => {
    let left = false;
    runs(ticket.id).then((reply) => {
      if (!left)
        setWords(reply.ok ? releaseWords(reply.runs[0], blocker, name) : "");
    });
    return () => {
      left = true;
    };
  }, [ticket, blocker, name, runs]);
  return words && <Note>{words}</Note>;
}

function Group(
  props: Props & {
    kind: LinkKind;
    links: TicketLink[];
    unseen: boolean;
    onSaved: (links: Loaded) => void;
  },
) {
  const { base, ticket, kind, links, unseen, api, projects } = props;
  const [problem, setProblem] = useState("");
  const [removing, setRemoving] = useState<string>();
  if (links.length === 0 && !unseen) return null;
  async function remove(otherId: string) {
    if (removing) return;
    setRemoving(otherId);
    setProblem("");
    const result = await api.remove(ticket.id, kind, otherId);
    setRemoving(undefined);
    if (result.ok) props.onSaved(result);
    else setProblem(result.message);
  }
  return (
    <div>
      <LinkedTickets name={headings[kind]}>
        {links.map(({ ticket: other }) => {
          const project = projects.find((one) => one.id === other.projectId);
          return (
            <LinkedTicket
              key={other.id}
              number={project ? nameOf(project, other) : `${other.number}`}
              title={titleOf(other)}
              status={
                removing === other.id ? "Removing…" : statusWords[other.status]
              }
              stage={stages[other.status]}
              assignee={
                other.assignee && {
                  name: assigneeWords(other),
                  agent: other.assignee.kind === "agent",
                  sign:
                    other.assignee.kind === "agent" ? (
                      <AgentSign name={other.assignee.name} small />
                    ) : (
                      <PersonSign name={other.assignee.name} small />
                    ),
                }
              }
              href={addressOf(base, other)}
              link={RowLink}
              onRemove={props.readOnly ? undefined : () => remove(other.id)}
            />
          );
        })}
        {unseen && <HiddenBlocker />}
      </LinkedTickets>
      {unseen && (
        <p className="ticket-number">Ask someone in the project about it.</p>
      )}
      {problem && <Note kind="problem">{problem}</Note>}
    </div>
  );
}

function Name(props: { ticket: Ticket; projects: Project[] }) {
  const { ticket, projects } = props;
  const project = projects.find((one) => one.id === ticket.projectId);
  return (
    <span>
      {project && (
        <span className="ticket-number">{nameOf(project, ticket)}</span>
      )}{" "}
      <bdi>{titleOf(ticket)}</bdi>
    </span>
  );
}

type AddProps = Props & {
  links: TicketLink[];
  onSaved: (links: Loaded) => void;
  onClose: () => void;
};

/** Finds another ticket and links it. A sub-ticket can also be new. */
function AddLink(props: AddProps) {
  const { ticket, projects, api, links, onSaved } = props;
  const [kind, setKind] = useState<LinkKind>("blocked_by");
  const [words, setWords] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const [found, setFound] = useState<{ words: string; tickets: Ticket[] }>();
  const form = useRef<HTMLFormElement>(null);
  const newest = useRef(0);
  useEffect(() => form.current?.querySelector("select")?.focus(), []);

  async function submit(event: FormEvent) {
    event.preventDefault();
    const wanted = words.trim();
    if (!wanted) return;
    const mine = ++newest.current;
    setBusy(true);
    setProblem("");
    const view = await api.find(wanted);
    if (mine !== newest.current) return; // somebody searched again meanwhile
    setBusy(false);
    if (view.ok) setFound({ words: wanted, tickets: view.tickets });
    else setProblem(view.message);
  }

  const choices = found && linkable(ticket, kind, links, found.tickets);
  return (
    <div className="ticket-link-add">
      <form ref={form} className="ticket-form" onSubmit={submit}>
        <h3>Link a ticket</h3>
        <ChoiceField
          label="This ticket"
          value={kind}
          onChange={(event) => setKind(event.target.value as LinkKind)}
        >
          {Object.entries(sentences).map(([value, sentence]) => (
            <option key={value} value={value}>
              {sentence}
            </option>
          ))}
        </ChoiceField>
        <Field
          label="Which ticket"
          hint="Its number, such as APP-12, or words from it."
          type="search"
          enterKeyHint="search"
          autoComplete="off"
          value={words}
          onChange={({ currentTarget }) =>
            setWords(limitInput(currentTarget, mostSigns))
          }
          problem={problem}
        />
        <Buttons>
          <Button type="submit" kind="main" aria-disabled={busy}>
            {busy ? "Searching…" : "Find"}
          </Button>
          <Button onClick={props.onClose}>Close</Button>
        </Buttons>
      </form>
      <div aria-live="polite">
        {choices?.length === 0 && (
          <p className="ticket-number">No tickets found that you can link.</p>
        )}
      </div>
      {choices && choices.length > 0 && (
        <Card>
          <ul aria-label="Tickets to link">
            {choices.map((other) => (
              <li key={other.id} className="ticket-link">
                <Name ticket={other} projects={projects} />
                <SendButton
                  send={() => api.add(ticket.id, kind, other.id)}
                  onDone={onSaved}
                >
                  Link
                  <span className="w-hidden-text"> {titleOf(other)}</span>
                </SendButton>
              </li>
            ))}
          </ul>
        </Card>
      )}
      {found && kind === "sub_ticket" && (
        <NewSubTicket key={found.words} title={found.words} {...props} />
      )}
    </div>
  );
}

/** Creates a ticket and links it. Pressing again after a failure goes on where it stopped, because of the ID. */
function NewSubTicket(props: AddProps & { title: string }) {
  const { ticket, title, api, create, onSaved } = props;
  const [id] = useState(newId);
  const [created, setCreated] = useState<string>();
  const open = useOpen();
  const { pending, choose, status, problem } = useSaveChoice(
    async (title: string) => {
      let child = created;
      if (!child) {
        const result = await create(ticket.projectId, {
          id,
          title,
          description: "",
        });
        if (!result.ok) return result;
        child = result.ticket.id;
      }
      const linked = await api.add(ticket.id, "sub_ticket", child);
      if (!linked.ok) {
        setCreated(child);
        return {
          ok: false,
          message: `“${title}” was created, but the link wasn't confirmed. ${linked.message}`,
        };
      }
      if (open.current) onSaved(linked);
      return linked;
    },
    "once",
  );
  return (
    <div className="w-send">
      <Button aria-disabled={!!pending} onClick={() => choose(title)}>
        {created
          ? "Try linking again"
          : `Create “${title}” as a new sub-ticket`}
      </Button>
      {status}
      {problem && <Note kind="problem">{problem}</Note>}
    </div>
  );
}
